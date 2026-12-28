// Package service provides pure, headless orchestration for padc operations.
// It has zero dependencies on os.Stdout, os.Stdin, Cobra, or Bubble Tea so it can
// back the CLI (--json), the interactive TUI, and a future MCP adapter directly.
package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"sync"

	"github.com/Khaym03/padc/internal/clipboard"
	"github.com/Khaym03/padc/internal/clippack"
	"github.com/Khaym03/padc/internal/config"
	"github.com/Khaym03/padc/internal/exporter"
	"github.com/Khaym03/padc/internal/kb"
	"github.com/Khaym03/padc/internal/robin"
	"github.com/Khaym03/padc/internal/workspace"
)

// Default local project store filenames.
const (
	DefaultFlowsDir             = "flows"
	DefaultLocalNamesFile       = "padc.names.json"
	DefaultLocalConnectionsFile = "padc.connections.json"
)

// Clipboard abstracts clipboard reads and writes for testability and non-Windows environments.
type Clipboard interface {
	ReadText() (string, error)
	WriteText(text string) error
}

type nativeClipboard struct{}

func (nativeClipboard) ReadText() (string, error) {
	return clipboard.ReadText()
}

func (nativeClipboard) WriteText(text string) error {
	return clipboard.WriteText(text)
}

// Options configures paths and dependencies for a Service instance.
type Options struct {
	FlowsDir              string
	WorkspaceDirs         []string // Optional override; when empty, uses PAD defaults
	IncludeDebuggerTemp   bool
	GlobalNamesPath       string
	LocalNamesPath        string
	GlobalConnectionsPath string
	LocalConnectionsPath  string
	KBCacheDir            string
	KBBaseURL             string
	Clipboard             Clipboard
	SubflowScope          string                        // Scope suggested for new subflows; defaults to config.ScopeGlobal
	ScriptsDir            string                        // Optional override for PAD Console\Scripts
	TestResultsDir        string                        // Optional override for ~/.padc/test-results
	TestLauncher          func(workflowID string) error // Optional override for launching ms-powerautomate://
}

// DefaultOptions returns standard Options pointing at the local PAD directories and %USERPROFILE%\.padc.
func DefaultOptions() Options {
	return Options{
		FlowsDir:              config.DefaultFlowsDirPath(),
		IncludeDebuggerTemp:   true,
		GlobalNamesPath:       workspace.DefaultGlobalNamesPath(),
		LocalNamesPath:        DefaultLocalNamesFile,
		GlobalConnectionsPath: workspace.DefaultGlobalConnectionsPath(),
		LocalConnectionsPath:  DefaultLocalConnectionsFile,
		KBCacheDir:            kb.DefaultCacheDir(),
		Clipboard:             nativeClipboard{},
		TestResultsDir:        workspace.DefaultTestResultsDir(),
	}
}

// Service exposes padc's headless domain operations.
type Service struct {
	opts   Options
	kbOnce sync.Once
	kbIdx  *kb.Index
	kbErr  error
}

func (s *Service) loadKB() (*kb.Index, error) {
	s.kbOnce.Do(func() {
		s.kbIdx, s.kbErr = kb.Load(s.opts.KBCacheDir)
	})
	return s.kbIdx, s.kbErr
}

// New constructs a Service with sensible defaults filled for omitted fields.
func New(opts Options) *Service {
	if strings.TrimSpace(opts.FlowsDir) == "" {
		opts.FlowsDir = config.DefaultFlowsDirPath()
	}
	if opts.LocalNamesPath == "" {
		opts.LocalNamesPath = DefaultLocalNamesFile
	}
	if opts.LocalConnectionsPath == "" {
		opts.LocalConnectionsPath = DefaultLocalConnectionsFile
	}
	if opts.Clipboard == nil {
		opts.Clipboard = nativeClipboard{}
	}
	if opts.SubflowScope == "" {
		opts.SubflowScope = config.ScopeGlobal
	}
	return &Service{opts: opts}
}

// ExportedUnit represents Main.robin or a subflows/<Name>.robin file inside an exported flow folder.
type ExportedUnit struct {
	Name    string `json:"name"`
	RelPath string `json:"rel_path"`
	Path    string `json:"path"`
}

func (s *Service) effectiveFlowsDir(override string) string {
	if strings.TrimSpace(override) != "" {
		return override
	}
	return s.opts.FlowsDir
}

func (s *Service) effectiveScriptsDir(override string) string {
	if strings.TrimSpace(override) != "" {
		return override
	}
	if strings.TrimSpace(s.opts.ScriptsDir) != "" {
		return s.opts.ScriptsDir
	}
	if d, err := workspace.DefaultScriptsDir(); err == nil {
		return d
	}
	return ""
}

func (s *Service) effectiveTestResultsDir(override string) string {
	if strings.TrimSpace(override) != "" {
		return override
	}
	if strings.TrimSpace(s.opts.TestResultsDir) != "" {
		return s.opts.TestResultsDir
	}
	return workspace.DefaultTestResultsDir()
}

// TestResultsDir returns the local directory where padc-instrumented PAD test cases write JSON results.
func (s *Service) TestResultsDir() string {
	return s.effectiveTestResultsDir("")
}

func (s *Service) launchWorkflow(workflowID string) error {
	if s.opts.TestLauncher != nil {
		return s.opts.TestLauncher(workflowID)
	}
	return launchPADWorkflow(workflowID)
}

func (s *Service) searchDirs() ([]string, error) {
	if len(s.opts.WorkspaceDirs) > 0 {
		return s.opts.WorkspaceDirs, nil
	}
	wsDir, err := workspace.DefaultWorkspaceDir()
	if err != nil {
		return nil, err
	}
	dirs := []string{wsDir}
	if s.opts.IncludeDebuggerTemp {
		dirs = append(dirs, workspace.DefaultDebuggerTempDir())
	}
	return dirs, nil
}

// PADDirs returns the local PAD directories this service reads flows from.
func (s *Service) PADDirs() ([]string, error) {
	return s.searchDirs()
}

func (s *Service) discoverFiltered(outDirHint, filter string) ([]workspace.FlowSnapshot, error) {
	dirs, err := s.searchDirs()
	if err != nil {
		return nil, err
	}

	// Precedence (lowest to highest): exported flow.meta.json -> global .padc/names.json -> local padc.names.json.
	aliases := workspace.LoadExportedMetaAliases(outDirHint)
	if s.opts.GlobalNamesPath != "" {
		if globalAliases, err := workspace.LoadNameAliases(s.opts.GlobalNamesPath); err == nil {
			for k, v := range globalAliases {
				aliases[strings.ToLower(strings.TrimSpace(k))] = v
			}
		}
	}
	if s.opts.LocalNamesPath != "" {
		localAliases, err := workspace.LoadNameAliases(s.opts.LocalNamesPath)
		if err != nil {
			return nil, err
		}
		for k, v := range localAliases {
			aliases[strings.ToLower(strings.TrimSpace(k))] = v
		}
	}

	snaps, err := workspace.DiscoverMulti(dirs, aliases)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(filter) == "" {
		return snaps, nil
	}
	var filtered []workspace.FlowSnapshot
	for _, snap := range snaps {
		if snap.MatchFilter(filter) {
			filtered = append(filtered, snap)
		}
	}
	return filtered, nil
}

func (s *Service) mergedGlobalConnections() []clippack.ConnectionRef {
	var merged []clippack.ConnectionRef
	if s.opts.GlobalConnectionsPath != "" {
		if g, err := clippack.LoadGlobalConnections(s.opts.GlobalConnectionsPath); err == nil {
			merged = clippack.MergeConnectionRefs(merged, g)
		}
	}
	if s.opts.LocalConnectionsPath != "" {
		if l, err := clippack.LoadGlobalConnections(s.opts.LocalConnectionsPath); err == nil {
			merged = clippack.MergeConnectionRefs(merged, l)
		}
	}
	return merged
}

func (s *Service) loadAssetsWithLiveFallback(flowDir string, wsDirs []string) clippack.FlowAssets {
	assets := clippack.LoadFlowAssets(flowDir)
	if globalConns := s.mergedGlobalConnections(); len(globalConns) > 0 {
		// Flow-local ConnectionReferences take precedence over global cache.
		assets.ConnectionReferences = clippack.MergeConnectionRefs(globalConns, assets.ConnectionReferences)
	}

	needLive := assets.ControlRepoJSON == "" || assets.ImageRepoJSON == "" || len(assets.ConnectionReferences) == 0
	if !needLive || len(wsDirs) == 0 {
		return assets
	}

	meta, err := readFlowMetaFile(flowDir)
	if err != nil || meta.FlowID == "" {
		return assets
	}
	snaps, err := workspace.DiscoverMulti(wsDirs, nil)
	if err != nil {
		return assets
	}
	for _, snap := range snaps {
		if !strings.EqualFold(snap.FlowID, meta.FlowID) {
			continue
		}
		if assets.ControlRepoJSON == "" && snap.ControlRepo != "" {
			assets.ControlRepoJSON = snap.ControlRepo
		}
		if assets.ImageRepoJSON == "" && snap.ImageRepo != "" {
			assets.ImageRepoJSON = snap.ImageRepo
		}
		if assets.ImportMeta.Type == "" {
			assets.ImportMeta = robin.ParseImportMetadata(snap.Script)
		}
		if snap.PData != nil && len(snap.PData.ConnectionReferences) > 0 {
			fromPData := make([]clippack.ConnectionRef, 0, len(snap.PData.ConnectionReferences))
			for _, cr := range snap.PData.ConnectionReferences {
				fromPData = append(fromPData, clippack.ConnectionRef{
					ConnectorID:           cr.API.Name,
					DisplayName:           cr.DisplayName,
					InternalID:            cr.PadInternalID,
					IsDisabled:            cr.IsDisabled,
					LogicalName:           cr.LogicalName,
					IsEmbedded:            cr.IsEmbedded,
					ConnectionName:        cr.Name,
					ConnectionDisplayName: cr.ConnectionDisplayName,
				})
			}
			assets.ConnectionReferences = clippack.MergeConnectionRefs(assets.ConnectionReferences, fromPData)
		}
		break
	}
	return assets
}

func resolveExportedFlowDirs(outDir, flowQuery string) ([]string, error) {
	entries, err := os.ReadDir(outDir)
	if err != nil {
		return nil, err
	}
	var dirs []string
	q := strings.ToLower(strings.TrimSpace(flowQuery))
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		full := filepath.Join(outDir, e.Name())
		if _, err := os.Stat(filepath.Join(full, "Main.robin")); err != nil {
			continue
		}
		if q == "" {
			dirs = append(dirs, full)
			continue
		}
		if strings.EqualFold(e.Name(), flowQuery) {
			return []string{full}, nil
		}
		if strings.Contains(strings.ToLower(e.Name()), q) {
			dirs = append(dirs, full)
			continue
		}
		if meta, err := readFlowMetaFile(full); err == nil {
			if strings.EqualFold(meta.FlowID, flowQuery) || strings.EqualFold(meta.FlowName, flowQuery) {
				return []string{full}, nil
			}
			if strings.Contains(strings.ToLower(meta.FlowID), q) || strings.Contains(strings.ToLower(meta.FlowName), q) {
				dirs = append(dirs, full)
			}
		}
	}
	slices.Sort(dirs)
	return dirs, nil
}

func readFlowMetaFile(flowDir string) (*exporter.FlowMeta, error) {
	raw, err := os.ReadFile(filepath.Join(flowDir, "flow.meta.json"))
	if err != nil {
		return nil, err
	}
	var m exporter.FlowMeta
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, err
	}
	return &m, nil
}

func listExportedUnits(flowDir string) []ExportedUnit {
	var units []ExportedUnit
	mainPath := filepath.Join(flowDir, "Main.robin")
	if _, err := os.Stat(mainPath); err == nil {
		units = append(units, ExportedUnit{
			Name:    "Main",
			RelPath: "Main.robin",
			Path:    mainPath,
		})
	}
	subDir := filepath.Join(flowDir, "subflows")
	if entries, err := os.ReadDir(subDir); err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".robin") {
				continue
			}
			base := strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))
			units = append(units, ExportedUnit{
				Name:    base,
				RelPath: filepath.ToSlash(filepath.Join("subflows", e.Name())),
				Path:    filepath.Join(subDir, e.Name()),
			})
		}
	}
	return units
}

func countLines(s string) int {
	if strings.TrimSpace(s) == "" {
		return 0
	}
	n := 0
	for line := range strings.SplitSeq(s, "\n") {
		if strings.TrimSpace(line) != "" {
			n++
		}
	}
	return n
}

func marshalPrettyJSON(v any) ([]byte, error) {
	var buf strings.Builder
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return []byte(buf.String()), nil
}
