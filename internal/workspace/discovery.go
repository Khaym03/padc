package workspace

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Khaym03/padc/internal/robin"
)

// FlowSnapshot represents the latest locally cached state of a single Power Automate Desktop flow.
type FlowSnapshot struct {
	FlowID       string
	FlowName     string
	WorkspaceDir string // Full path to the active directory containing pData and/or script.robin
	HashDir      string // Name of the active leaf directory
	Script       string
	ScriptSource string // "pData", "script.robin", or "PADDebuggerTemp"
	ModTime      time.Time
	PData        *PData
	Manifest     *FlowManifest // Parsed from pData or standalone flow.manifest
	ControlRepo  string        // Raw JSON of controlRepo.appmask if available
	ImageRepo    string        // Raw JSON of imageRepo.imgrepo if available

	Kind           string   // "flow" or "test_case"
	TargetFlowID   string   // Primary target FlowId for test_case
	TargetFlowName string   // Optional @@flowname extracted from test_case script
	TargetSubflows []string // Unique sorted subflow names invoked via External.RunTestSubflow
}

// DefaultWorkspaceDir returns the default local PAD Console\Workspace path on Windows.
func DefaultWorkspaceDir() (string, error) {
	localAppData := os.Getenv("LOCALAPPDATA")
	if localAppData == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("cannot determine LOCALAPPDATA or home directory: %w", err)
		}
		localAppData = filepath.Join(home, "AppData", "Local")
	}
	return filepath.Join(localAppData, "Microsoft", "Power Automate Desktop", "Console", "Workspace"), nil
}

// DefaultScriptsDir returns the default local PAD Console\Scripts path on Windows
// where PAD writes per-run folders (Console\Scripts\<FlowGUID>\Runs\<RunGUID>).
func DefaultScriptsDir() (string, error) {
	localAppData := os.Getenv("LOCALAPPDATA")
	if localAppData == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("cannot determine LOCALAPPDATA or home directory: %w", err)
		}
		localAppData = filepath.Join(home, "AppData", "Local")
	}
	return filepath.Join(localAppData, "Microsoft", "Power Automate Desktop", "Console", "Scripts"), nil
}

// DefaultDebuggerTempDir returns the default PAD Designer temp directory (%TEMP%\PADDebuggerTemp)
// where PAD 2.7x writes active flows opened/debugged in PAD Designer.
func DefaultDebuggerTempDir() string {
	return filepath.Join(os.TempDir(), "PADDebuggerTemp")
}

// DefaultSearchDirs returns all standard local PAD directories that store plaintext flow code:
// Console\Workspace and %TEMP%\PADDebuggerTemp.
func DefaultSearchDirs() ([]string, error) {
	ws, err := DefaultWorkspaceDir()
	if err != nil {
		return nil, err
	}
	return []string{ws, DefaultDebuggerTempDir()}, nil
}

// Discover scans a single PAD workspace directory and returns the newest snapshot for each flow.
func Discover(workspaceRoot string) ([]FlowSnapshot, error) {
	return DiscoverMulti([]string{workspaceRoot}, nil)
}

// DiscoverMulti scans multiple PAD root directories (e.g. Console\Workspace and %TEMP%\PADDebuggerTemp),
// merges snapshots by FlowID picking the most recently modified version, and applies optional
// human-readable name aliases (map[FlowGUID]FriendlyName) when a flow lacks a pData FlowName.
func DiscoverMulti(roots []string, nameAliases map[string]string) ([]FlowSnapshot, error) {
	byID := make(map[string]FlowSnapshot)
	existingDirs := 0
	var lastErr error

	for _, root := range roots {
		if strings.TrimSpace(root) == "" {
			continue
		}
		entries, err := os.ReadDir(root)
		if err != nil {
			if os.IsNotExist(err) {
				continue
			}
			lastErr = fmt.Errorf("read workspace dir %q: %w", root, err)
			continue
		}
		existingDirs++

		isDebuggerTemp := strings.EqualFold(filepath.Base(root), "PADDebuggerTemp")

		for _, entry := range entries {
			if !entry.IsDir() {
				continue
			}
			flowGUID := entry.Name()
			flowRoot := filepath.Join(root, flowGUID)

			snap, ok, err := discoverFlowDir(flowGUID, flowRoot, isDebuggerTemp)
			if err != nil || !ok {
				continue
			}

			key := strings.ToLower(snap.FlowID)
			if prev, exists := byID[key]; exists {
				// Preserve human-readable FlowName / PData metadata if the newer snapshot came from PADDebuggerTemp without pData.
				if snap.ModTime.After(prev.ModTime) {
					if isGUIDLikeName(snap.FlowName, snap.FlowID) && !isGUIDLikeName(prev.FlowName, prev.FlowID) {
						snap.FlowName = prev.FlowName
					}
					if snap.PData == nil && prev.PData != nil {
						snap.PData = prev.PData
					}
					if snap.Kind == KindFlow && prev.Kind == KindTestCase {
						snap.Kind = prev.Kind
						if snap.TargetFlowID == "" {
							snap.TargetFlowID = prev.TargetFlowID
						}
						if snap.TargetFlowName == "" {
							snap.TargetFlowName = prev.TargetFlowName
						}
						if len(snap.TargetSubflows) == 0 {
							snap.TargetSubflows = prev.TargetSubflows
						}
					}
					byID[key] = snap
				} else {
					if isGUIDLikeName(prev.FlowName, prev.FlowID) && !isGUIDLikeName(snap.FlowName, snap.FlowID) {
						prev.FlowName = snap.FlowName
						byID[key] = prev
					}
				}
			} else {
				byID[key] = snap
			}
		}
	}

	if existingDirs == 0 && lastErr != nil {
		return nil, lastErr
	}

	// Apply user-defined aliases (e.g. from padc.names.json) by case-insensitive FlowID.
	normAliases := make(map[string]string, len(nameAliases))
	for k, v := range nameAliases {
		if strings.TrimSpace(v) != "" {
			normAliases[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
	}

	snapshots := make([]FlowSnapshot, 0, len(byID))
	for _, snap := range byID {
		if alias, ok := normAliases[strings.ToLower(snap.FlowID)]; ok {
			snap.FlowName = alias
		} else if isGUIDLikeName(snap.FlowName, snap.FlowID) {
			if inlineName := robin.ExtractFlowNameDirective(snap.Script); inlineName != "" {
				snap.FlowName = inlineName
			}
		}
		snapshots = append(snapshots, snap)
	}

	slices.SortFunc(snapshots, func(a, b FlowSnapshot) int {
		if c := strings.Compare(strings.ToLower(a.FlowName), strings.ToLower(b.FlowName)); c != 0 {
			return c
		}
		return strings.Compare(a.FlowID, b.FlowID)
	})

	return snapshots, nil
}

func isGUIDLikeName(name, flowID string) bool {
	return strings.TrimSpace(name) == "" || strings.EqualFold(strings.TrimSpace(name), strings.TrimSpace(flowID))
}

// LoadNameAliases reads an optional JSON object mapping FlowGUID -> Human-readable FlowName.
// Returns an empty map and nil error when the file does not exist.
func LoadNameAliases(path string) (map[string]string, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return map[string]string{}, nil
		}
		return nil, fmt.Errorf("read name map %q: %w", path, err)
	}
	raw = []byte(strings.TrimPrefix(string(raw), "\uFEFF"))
	aliases := make(map[string]string)
	if err := json.Unmarshal(raw, &aliases); err != nil {
		return nil, fmt.Errorf("parse name map %q: %w", path, err)
	}
	return aliases, nil
}

// SaveNameAliases writes the FlowGUID -> FlowName JSON alias file atomically, creating parent dirs if needed.
func SaveNameAliases(path string, aliases map[string]string) error {
	b, err := json.MarshalIndent(aliases, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	return WriteFileAtomic(path, b, 0o644)
}

// LoadExportedMetaAliases scans <outDir>/*/flow.meta.json as a secondary lookup cache so flows
// previously named/exported retain their readable names even if padc.names.json is missing.
func LoadExportedMetaAliases(outDir string) map[string]string {
	out := make(map[string]string)
	if strings.TrimSpace(outDir) == "" {
		return out
	}
	entries, err := os.ReadDir(outDir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		metaPath := filepath.Join(outDir, e.Name(), "flow.meta.json")
		raw, err := os.ReadFile(metaPath)
		if err != nil {
			continue
		}
		var m struct {
			FlowID   string `json:"flow_id"`
			FlowName string `json:"flow_name"`
		}
		if err := json.Unmarshal(raw, &m); err != nil {
			continue
		}
		if m.FlowID != "" && !isGUIDLikeName(m.FlowName, m.FlowID) {
			out[strings.ToLower(strings.TrimSpace(m.FlowID))] = strings.TrimSpace(m.FlowName)
		}
	}
	return out
}

// discoverFlowDir inspects direct files and hash subdirectories under <root>/<flowGUID> and picks the freshest valid snapshot.
func discoverFlowDir(flowGUID, flowRoot string, isDebuggerTemp bool) (FlowSnapshot, bool, error) {
	candidates := []string{flowRoot}
	subEntries, err := os.ReadDir(flowRoot)
	if err != nil {
		return FlowSnapshot{}, false, err
	}
	for _, sub := range subEntries {
		if sub.IsDir() {
			candidates = append(candidates, filepath.Join(flowRoot, sub.Name()))
		}
	}

	var best FlowSnapshot
	found := false

	for _, dir := range candidates {
		snap, ok := loadSnapshotDir(flowGUID, dir, isDebuggerTemp)
		if !ok {
			continue
		}
		if !found || snap.ModTime.After(best.ModTime) {
			best = snap
			found = true
		}
	}

	return best, found, nil
}

func loadSnapshotDir(flowGUID, dir string, isDebuggerTemp bool) (FlowSnapshot, bool) {
	pDataPath := filepath.Join(dir, "pData")
	robinPath := filepath.Join(dir, "script.robin")

	pDataStat, pErr := os.Stat(pDataPath)
	robinStat, rErr := os.Stat(robinPath)

	if pErr != nil && rErr != nil {
		return FlowSnapshot{}, false
	}

	var snap FlowSnapshot
	snap.FlowID = flowGUID
	snap.FlowName = flowGUID
	snap.WorkspaceDir = dir
	snap.HashDir = filepath.Base(dir)

	if pErr == nil && !pDataStat.IsDir() {
		raw, err := os.ReadFile(pDataPath)
		if err == nil {
			pd, err := DecodePData(raw)
			if err == nil {
				snap.PData = pd
				if strings.TrimSpace(pd.FlowID) != "" {
					snap.FlowID = pd.FlowID
				}
				if strings.TrimSpace(pd.FlowName) != "" {
					snap.FlowName = pd.FlowName
				}
				snap.Script = pd.SerializedProject.Script
				snap.ScriptSource = "pData"
				snap.ModTime = pDataStat.ModTime()
				snap.Manifest = pd.ParseManifest()
				if cr, ok := pd.SerializedProject.ControlRepos["controlRepo.appmask"]; ok && strings.TrimSpace(cr) != "" {
					snap.ControlRepo = cr
				}
				if ir, ok := pd.SerializedProject.ImageRepos["imageRepo.imgrepo"]; ok && strings.TrimSpace(ir) != "" {
					snap.ImageRepo = ir
				}
			}
		}
	}

	// If script.robin exists and either pData wasn't loaded/had no script, or script.robin is strictly newer, use it.
	if rErr == nil && !robinStat.IsDir() {
		useRobin := snap.Script == "" || robinStat.ModTime().After(snap.ModTime.Add(2*time.Second))
		if useRobin {
			if raw, err := os.ReadFile(robinPath); err == nil {
				text := strings.TrimPrefix(string(raw), "\uFEFF")
				if strings.TrimSpace(text) != "" || snap.Script == "" {
					snap.Script = text
					if isDebuggerTemp {
						snap.ScriptSource = "PADDebuggerTemp"
					} else {
						snap.ScriptSource = "script.robin"
					}
					if robinStat.ModTime().After(snap.ModTime) {
						snap.ModTime = robinStat.ModTime()
					}
				}
			}
		}
	}

	// Fallback: load standalone flow.manifest when pData is absent (e.g. PADDebuggerTemp).
	if snap.Manifest == nil {
		manifestPath := filepath.Join(dir, "flow.manifest")
		if raw, err := os.ReadFile(manifestPath); err == nil && len(raw) > 0 {
			var m FlowManifest
			clean := strings.TrimPrefix(string(raw), "\uFEFF")
			if err := json.Unmarshal([]byte(clean), &m); err == nil {
				snap.Manifest = &m
			}
		}
	}

	// Fallback: load standalone controlRepo.appmask if pData didn't supply one.
	if snap.ControlRepo == "" {
		crPath := filepath.Join(dir, "controlRepo.appmask")
		if raw, err := os.ReadFile(crPath); err == nil && len(raw) > 0 {
			snap.ControlRepo = strings.TrimPrefix(string(raw), "\uFEFF")
		}
	}

	// Fallback: load standalone imageRepo.imgrepo if pData didn't supply one.
	if snap.ImageRepo == "" {
		irPath := filepath.Join(dir, "imageRepo.imgrepo")
		if raw, err := os.ReadFile(irPath); err == nil && len(raw) > 0 {
			snap.ImageRepo = strings.TrimPrefix(string(raw), "\uFEFF")
		}
	}

	if snap.PData == nil && snap.Script == "" {
		return FlowSnapshot{}, false
	}

	classifySnapshot(&snap)
	return snap, true
}

// MatchFilter returns true when filter is empty or matches the flow name or FlowID (case-insensitive substring).
func (s FlowSnapshot) MatchFilter(filter string) bool {
	f := strings.TrimSpace(strings.ToLower(filter))
	if f == "" {
		return true
	}
	return strings.Contains(strings.ToLower(s.FlowName), f) ||
		strings.Contains(strings.ToLower(s.FlowID), f)
}
