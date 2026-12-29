package exporter

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Khaym03/padc/internal/clippack"
	"github.com/Khaym03/padc/internal/controls"
	"github.com/Khaym03/padc/internal/robin"
	"github.com/Khaym03/padc/internal/workspace"
)

// Options controls how flows are exported to disk.
type Options struct {
	OutDir string
	Clean  bool // Remove stale subflow .robin files that no longer exist in the flow
	Force  bool // Rewrite files even if content is identical

	// ForceUnits lists units (relative paths such as "subflows/Save.robin") whose local edits are
	// replaced by PAD's version, leaving every other locally edited unit protected.
	ForceUnits []string
}

// FlowResult summarizes the export outcome for a single flow.
type FlowResult struct {
	FlowID       string   `json:"flow_id"`
	FlowName     string   `json:"flow_name"`
	Dir          string   `json:"dir"`
	ETag         string   `json:"etag,omitempty"`
	ScriptSHA256 string   `json:"script_sha256"`
	SubflowCount int      `json:"subflow_count"`
	FilesWritten int      `json:"files_written"`
	FilesSkipped int      `json:"files_skipped"`
	FilesRemoved int      `json:"files_removed"`
	Conflicts    []string `json:"conflicts,omitempty"` // Relative paths of locally edited .robin files preserved instead of overwritten
	Changed      bool     `json:"changed"`
}

// SyncState tracks the last exported SHA-256 per unit inside .pad/sync-state.json
// so re-exporting from PAD never silently overwrites local AI edits.
type SyncState struct {
	UnitHashes map[string]string `json:"unit_hashes"`
}

// LoadSyncState reads <flowDir>/.pad/sync-state.json if present.
func LoadSyncState(flowDir string) SyncState {
	st := SyncState{UnitHashes: make(map[string]string)}
	b, err := os.ReadFile(filepath.Join(flowDir, ".pad", "sync-state.json"))
	if err != nil {
		return st
	}
	_ = json.Unmarshal(b, &st)
	if st.UnitHashes == nil {
		st.UnitHashes = make(map[string]string)
	}
	return st
}

// HashContent computes the canonical SHA-256 hex digest of a Robin unit, ignoring line-ending style
// and blank lines at either edge: editors disagree on the final newline and PAD drops those lines.
// Exported units are already canonical, so hashes stored in existing sync-state.json files stay valid.
func HashContent(data []byte) string {
	norm := strings.ReplaceAll(string(data), "\r\n", "\n")
	norm = strings.ReplaceAll(norm, "\r", "\n")
	sum := sha256.Sum256([]byte(robin.TrimBlankEdges(norm)))
	return hex.EncodeToString(sum[:])
}

// FlowMeta is written to flow.meta.json for structured machine/AI consumption.
type FlowMeta struct {
	FlowID             string         `json:"flow_id"`
	FlowName           string         `json:"flow_name"`
	ETag               string         `json:"etag,omitempty"`
	ChangesetVersionID string         `json:"changeset_version_id,omitempty"`
	ScriptSource       string         `json:"script_source"`
	ScriptSHA256       string         `json:"script_sha256"`
	SourceModTime      string         `json:"source_mod_time"`
	PowerFxEnabled     bool           `json:"power_fx_enabled"`
	EngineVersion      string         `json:"engine_version,omitempty"`
	MainLineCount      int            `json:"main_line_count"`
	TotalLineCount     int            `json:"total_line_count"`
	UIScreenCount      int            `json:"ui_screen_count"`
	UIControlCount     int            `json:"ui_control_count"`
	Arguments          []ArgumentMeta `json:"arguments"`
	Subflows           []SubflowMeta  `json:"subflows"`
}

// ArgumentMeta represents an input/output argument in flow.meta.json.
type ArgumentMeta struct {
	Name            string `json:"name"`
	FriendlyName    string `json:"friendly_name,omitempty"`
	Description     string `json:"description,omitempty"`
	Direction       string `json:"direction"`
	DataType        string `json:"data_type"`
	RawType         int    `json:"raw_type"`
	RawValueType    *int   `json:"raw_value_type,omitempty"`
	IsOptional      bool   `json:"is_optional"`
	HasDefaultValue bool   `json:"has_default_value"`
	DefaultValue    string `json:"default_value,omitempty"`
}

// SubflowMeta maps each subflow to its exported relative file and parameter contract.
type SubflowMeta struct {
	Name         string   `json:"name"`
	File         string   `json:"file"`
	Signature    string   `json:"signature"`
	IsGlobal     bool     `json:"is_global"`
	InputParams  []string `json:"input_params,omitempty"`
	OutputParams []string `json:"output_params,omitempty"`
	LineCount    int      `json:"line_count"`
}

// ExportAll exports a slice of FlowSnapshots into opts.OutDir, disambiguating duplicate flow folder names.
func ExportAll(snaps []workspace.FlowSnapshot, opts Options) ([]FlowResult, error) {
	if opts.OutDir == "" {
		opts.OutDir = "flows"
	}
	if err := os.MkdirAll(opts.OutDir, 0o755); err != nil {
		return nil, fmt.Errorf("create output dir %q: %w", opts.OutDir, err)
	}

	// Precompute sanitized folder names and detect case-insensitive collisions (important on Windows).
	baseNames := make([]string, len(snaps))
	nameCounts := make(map[string]int, len(snaps))
	for i, s := range snaps {
		bn := SanitizeFileName(s.FlowName, s.FlowID)
		baseNames[i] = bn
		nameCounts[strings.ToLower(bn)]++
	}

	results := make([]FlowResult, 0, len(snaps))
	for i, s := range snaps {
		folderName := baseNames[i]
		if nameCounts[strings.ToLower(folderName)] > 1 {
			shortID := s.FlowID
			if len(shortID) > 8 {
				shortID = shortID[:8]
			}
			folderName = fmt.Sprintf("%s (%s)", folderName, shortID)
		}

		res, err := exportOne(s, filepath.Join(opts.OutDir, folderName), opts)
		if err != nil {
			return results, fmt.Errorf("export flow %q (%s): %w", s.FlowName, s.FlowID, err)
		}
		results = append(results, res)
	}

	return results, nil
}

func exportOne(snap workspace.FlowSnapshot, flowDir string, opts Options) (FlowResult, error) {
	if err := os.MkdirAll(flowDir, 0o755); err != nil {
		return FlowResult{}, err
	}

	parsed := robin.Parse(snap.Script)
	sum := sha256.Sum256([]byte(parsed.Raw))
	scriptHash := hex.EncodeToString(sum[:])

	var uiSummary *controls.Summary
	if snap.ControlRepo != "" {
		var err error
		uiSummary, err = controls.Summarize(snap.ControlRepo)
		if err != nil {
			// Do not fail entire flow export if controlRepo has an unexpected shape.
			uiSummary = nil
		}
	}

	// Build subflow filenames with case-insensitive collision safety.
	subBaseNames := make([]string, len(parsed.Subflows))
	subNameCounts := make(map[string]int, len(parsed.Subflows))
	for i, sf := range parsed.Subflows {
		bn := SanitizeFileName(sf.Name, fmt.Sprintf("subflow_%d", i+1))
		subBaseNames[i] = bn
		subNameCounts[strings.ToLower(bn)]++
	}

	subflowFiles := make([]string, len(parsed.Subflows))
	subflowMetas := make([]SubflowMeta, 0, len(parsed.Subflows))
	expectedSubfiles := make(map[string]struct{}, len(parsed.Subflows))
	seenLower := make(map[string]int, len(parsed.Subflows))

	for i, sf := range parsed.Subflows {
		bn := subBaseNames[i]
		lower := strings.ToLower(bn)
		if subNameCounts[lower] > 1 {
			seenLower[lower]++
			bn = fmt.Sprintf("%s_%d", bn, seenLower[lower])
		}
		fileName := bn + ".robin"
		subflowFiles[i] = fileName
		expectedSubfiles[strings.ToLower(fileName)] = struct{}{}

		subflowMetas = append(subflowMetas, SubflowMeta{
			Name:         sf.Name,
			File:         filepath.ToSlash(filepath.Join("subflows", fileName)),
			Signature:    sf.Signature,
			IsGlobal:     sf.IsGlobal,
			InputParams:  sf.InputParams,
			OutputParams: sf.OutputParams,
			LineCount:    sf.LineCount,
		})
	}

	meta := buildFlowMeta(snap, parsed, scriptHash, subflowMetas, uiSummary)

	res := FlowResult{
		FlowID:       snap.FlowID,
		FlowName:     snap.FlowName,
		Dir:          flowDir,
		ETag:         meta.ETag,
		ScriptSHA256: scriptHash,
		SubflowCount: len(parsed.Subflows),
	}

	syncState := LoadSyncState(flowDir)

	writeTracked := func(path string, data []byte) error {
		written, err := writeIfChanged(path, data, opts.Force)
		if err != nil {
			return err
		}
		if written {
			res.FilesWritten++
			res.Changed = true
		} else {
			res.FilesSkipped++
		}
		return nil
	}

	// writeProtectedUnit writes Main.robin or subflows/*.robin while refusing to silently clobber
	// local edits (unless opts.Force or opts.ForceUnits asks for it).
	writeProtectedUnit := func(relKey, path string, data []byte) error {
		newHash := HashContent(data)
		forced := opts.Force || slices.ContainsFunc(opts.ForceUnits, func(u string) bool { return strings.EqualFold(u, relKey) })
		if !forced {
			if existing, err := os.ReadFile(path); err == nil {
				diskHash := HashContent(existing)
				if diskHash == newHash {
					syncState.UnitHashes[relKey] = newHash
					res.FilesSkipped++
					return nil
				}
				if lastSynced, tracked := syncState.UnitHashes[relKey]; tracked && diskHash != lastSynced {
					// File has local edits (e.g. from AI) that haven't been pasted into PAD yet.
					res.Conflicts = append(res.Conflicts, relKey)
					res.FilesSkipped++
					return nil
				}
			}
		}
		if err := workspace.WriteFileAtomic(path, data, 0o644); err != nil {
			return err
		}
		syncState.UnitHashes[relKey] = newHash
		res.FilesWritten++
		res.Changed = true
		return nil
	}

	// 1. full.robin (lossless full script)
	fullContent := parsed.Raw
	if fullContent != "" && !strings.HasSuffix(fullContent, "\n") {
		fullContent += "\n"
	}
	if err := writeTracked(filepath.Join(flowDir, "full.robin"), []byte(fullContent)); err != nil {
		return res, err
	}

	// 2. Main.robin (paste-ready main flow body, protected against silent overwrite)
	if err := writeProtectedUnit("Main.robin", filepath.Join(flowDir, "Main.robin"), []byte(parsed.Main)); err != nil {
		return res, err
	}

	// 3. subflows/*.robin (paste-ready dedented subflow bodies, protected against silent overwrite)
	subDir := filepath.Join(flowDir, "subflows")
	if len(parsed.Subflows) > 0 {
		if err := os.MkdirAll(subDir, 0o755); err != nil {
			return res, err
		}
		for i, sf := range parsed.Subflows {
			relKey := filepath.ToSlash(filepath.Join("subflows", subflowFiles[i]))
			if err := writeProtectedUnit(relKey, filepath.Join(subDir, subflowFiles[i]), []byte(sf.Body)); err != nil {
				return res, err
			}
		}
	}

	// Always prune previously exported subflows that were deleted in PAD and have no local edits.
	// Untracked local-only subflows are preserved (and reported as conflicts only when opts.Clean is set).
	lookupSyncHash := func(relKey string) (actualKey, hash string, tracked bool) {
		if h, ok := syncState.UnitHashes[relKey]; ok {
			return relKey, h, true
		}
		for k, h := range syncState.UnitHashes {
			if strings.EqualFold(k, relKey) {
				return k, h, true
			}
		}
		return "", "", false
	}

	if entries, err := os.ReadDir(subDir); err == nil {
		for _, e := range entries {
			if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".robin") {
				continue
			}
			if _, ok := expectedSubfiles[strings.ToLower(e.Name())]; ok {
				continue
			}
			relKey := filepath.ToSlash(filepath.Join("subflows", e.Name()))
			fullPath := filepath.Join(subDir, e.Name())
			trackedKey, lastSynced, tracked := lookupSyncHash(relKey)
			if tracked {
				if !opts.Force {
					if existing, err := os.ReadFile(fullPath); err == nil && HashContent(existing) != lastSynced {
						res.Conflicts = append(res.Conflicts, relKey+" (deleted in PAD, modified locally)")
						continue
					}
				}
				if err := os.Remove(fullPath); err == nil {
					delete(syncState.UnitHashes, trackedKey)
					res.FilesRemoved++
					res.Changed = true
				}
				continue
			}

			// Untracked local-only subflow (never exported from PAD).
			if opts.Clean && opts.Force {
				if err := os.Remove(fullPath); err == nil {
					res.FilesRemoved++
					res.Changed = true
				}
			} else if opts.Clean {
				res.Conflicts = append(res.Conflicts, relKey+" (local-only)")
			}
		}
	}

	// Drop stale subflows/ entries from sync-state.json that are neither expected nor present on disk.
	for k := range syncState.UnitHashes {
		kSlash := filepath.ToSlash(k)
		if !strings.HasPrefix(strings.ToLower(kSlash), "subflows/") {
			continue
		}
		base := strings.ToLower(filepath.Base(kSlash))
		if _, ok := expectedSubfiles[base]; ok {
			continue
		}
		if _, err := os.Stat(filepath.Join(flowDir, filepath.FromSlash(kSlash))); os.IsNotExist(err) {
			delete(syncState.UnitHashes, k)
		}
	}

	// 4. Lossless PAD clipboard sidecar inside .pad/ (always safely updated from PAD).
	padDir := filepath.Join(flowDir, ".pad")
	if err := os.MkdirAll(padDir, 0o755); err != nil {
		return res, err
	}
	if strings.TrimSpace(snap.ControlRepo) != "" {
		if err := writeTracked(filepath.Join(padDir, "controlRepo.appmask"), []byte(snap.ControlRepo)); err != nil {
			return res, err
		}
	}
	if strings.TrimSpace(snap.ImageRepo) != "" {
		if err := writeTracked(filepath.Join(padDir, "imageRepo.imgrepo"), []byte(snap.ImageRepo)); err != nil {
			return res, err
		}
	}

	// Merge ConnectionReferences from existing .pad/clipboard.meta.json (e.g. learned via learn-clip)
	// with any ConnectionReferences present in pData so re-exporting never wipes learned connections.
	existingClipMeta := clippack.LoadClipboardMeta(flowDir)
	var fromPData []clippack.ConnectionRef
	if snap.PData != nil {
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
	}
	clipMeta := clippack.ClipboardMeta{
		ImportMetadata:       robin.ParseImportMetadata(parsed.Raw),
		ConnectionReferences: clippack.MergeConnectionRefs(existingClipMeta.ConnectionReferences, fromPData),
	}
	clipMetaBytes, err := marshalPrettyJSON(clipMeta)
	if err != nil {
		return res, err
	}
	if err := writeTracked(filepath.Join(padDir, "clipboard.meta.json"), clipMetaBytes); err != nil {
		return res, err
	}

	// Persist .pad/sync-state.json
	syncBytes, err := marshalPrettyJSON(syncState)
	if err != nil {
		return res, err
	}
	if err := writeTracked(filepath.Join(padDir, "sync-state.json"), syncBytes); err != nil {
		return res, err
	}

	// 5. ui_controls.summary.json (only if controlRepo was available)
	if uiSummary != nil {
		uiBytes, err := marshalPrettyJSON(uiSummary)
		if err != nil {
			return res, err
		}
		if err := writeTracked(filepath.Join(flowDir, "ui_controls.summary.json"), uiBytes); err != nil {
			return res, err
		}
	}

	// 6. flow.meta.json
	metaBytes, err := marshalPrettyJSON(meta)
	if err != nil {
		return res, err
	}
	if err := writeTracked(filepath.Join(flowDir, "flow.meta.json"), metaBytes); err != nil {
		return res, err
	}

	// 7. flow.summary.md (concise AI-friendly table of contents including exact appmask literals & connections)
	summaryMD := RenderSummaryMarkdown(meta, uiSummary, clipMeta.ConnectionReferences)
	if err := writeTracked(filepath.Join(flowDir, "flow.summary.md"), []byte(summaryMD)); err != nil {
		return res, err
	}

	return res, nil
}

func buildFlowMeta(
	snap workspace.FlowSnapshot,
	parsed robin.ParsedScript,
	scriptHash string,
	subflows []SubflowMeta,
	uiSummary *controls.Summary,
) FlowMeta {
	meta := FlowMeta{
		FlowID:         snap.FlowID,
		FlowName:       snap.FlowName,
		ScriptSource:   snap.ScriptSource,
		ScriptSHA256:   scriptHash,
		SourceModTime:  snap.ModTime.UTC().Format(time.RFC3339),
		MainLineCount:  countNonEmptyLines(parsed.Main),
		TotalLineCount: countNonEmptyLines(parsed.Raw),
		Arguments:      []ArgumentMeta{},
		Subflows:       subflows,
	}

	if uiSummary != nil {
		meta.UIScreenCount = uiSummary.ScreenCount
		meta.UIControlCount = uiSummary.ControlCount
	}

	if snap.Manifest != nil {
		meta.PowerFxEnabled = snap.Manifest.PowerFxEnabled
		meta.EngineVersion = snap.Manifest.EngineVersion.String()
	}

	if snap.PData != nil {
		meta.ETag = snap.PData.ETag
		meta.ChangesetVersionID = snap.PData.ComponentChangesetVersionID

		if meta.EngineVersion == "" {
			if m := snap.PData.ParseManifest(); m != nil {
				meta.PowerFxEnabled = m.PowerFxEnabled
				meta.EngineVersion = m.EngineVersion.String()
			}
		}

		for _, a := range snap.PData.Arguments {
			meta.Arguments = append(meta.Arguments, ArgumentMeta{
				Name:            a.Name,
				FriendlyName:    a.FriendlyName,
				Description:     a.Description,
				Direction:       a.Direction(),
				DataType:        a.DataType(),
				RawType:         a.Type,
				RawValueType:    a.ValueType,
				IsOptional:      a.IsOptional,
				HasDefaultValue: a.HasDefaultValue(),
				DefaultValue:    a.DefaultValueString(),
			})
		}
	}

	// Fallback: when pData is absent (e.g. PADDebuggerTemp), populate Arguments from @INPUT/@OUTPUT in script.robin.
	if len(meta.Arguments) == 0 && len(parsed.Arguments) > 0 {
		for _, a := range parsed.Arguments {
			meta.Arguments = append(meta.Arguments, ArgumentMeta{
				Name:            a.Name,
				FriendlyName:    a.FriendlyName,
				Description:     a.Description,
				Direction:       a.Direction,
				DataType:        a.DataType,
				IsOptional:      a.IsOptional,
				HasDefaultValue: a.HasDefaultValue,
				DefaultValue:    a.DefaultValue,
			})
		}
	}

	return meta
}

// RenderSummaryMarkdown builds a compact, AI-friendly flow overview including exact appmask literals and connections.
func RenderSummaryMarkdown(meta FlowMeta, ui *controls.Summary, conns []clippack.ConnectionRef) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# %s\n\n", meta.FlowName)
	fmt.Fprintf(&b, "- **Flow ID:** `%s`\n", meta.FlowID)
	if meta.ETag != "" {
		fmt.Fprintf(&b, "- **ETag:** `%s`\n", meta.ETag)
	}
	if meta.EngineVersion != "" {
		fmt.Fprintf(&b, "- **Engine:** `%s` (Power Fx: `%t`)\n", meta.EngineVersion, meta.PowerFxEnabled)
	}
	fmt.Fprintf(&b, "- **Script SHA-256:** `%s` (`%s`)\n", meta.ScriptSHA256[:min(12, len(meta.ScriptSHA256))], meta.ScriptSource)
	fmt.Fprintf(&b, "- **Lines:** %d total (%d in `Main.robin`, %d subflows)\n\n", meta.TotalLineCount, meta.MainLineCount, len(meta.Subflows))

	b.WriteString("## Arguments (Input / Output Contract)\n\n")
	if len(meta.Arguments) == 0 {
		b.WriteString("_No flow input/output arguments declared._\n\n")
	} else {
		b.WriteString("| Name | Friendly Name | Direction | Type | Optional |\n")
		b.WriteString("| :--- | :--- | :--- | :--- | :--- |\n")
		for _, a := range meta.Arguments {
			fmt.Fprintf(&b, "| `%s` | %s | %s | %s | %t |\n",
				a.Name, escapeMD(a.FriendlyName), a.Direction, a.DataType, a.IsOptional)
		}
		b.WriteString("\n")
	}

	b.WriteString("## Flow Files\n\n")
	b.WriteString("| Unit | File | Lines | Parameters / Scope |\n")
	b.WriteString("| :--- | :--- | ---: | :--- |\n")
	fmt.Fprintf(&b, "| **Main** | `Main.robin` | %d | Entry point |\n", meta.MainLineCount)
	for _, sf := range meta.Subflows {
		scope := "GLOBAL"
		if !sf.IsGlobal {
			var parts []string
			if len(sf.InputParams) > 0 {
				parts = append(parts, "IN: "+strings.Join(sf.InputParams, ", "))
			}
			if len(sf.OutputParams) > 0 {
				parts = append(parts, "OUT: "+strings.Join(sf.OutputParams, ", "))
			}
			if len(parts) > 0 {
				scope = strings.Join(parts, " ; ")
			} else {
				scope = "Local"
			}
		}
		fmt.Fprintf(&b, "| %s | `%s` | %d | %s |\n", escapeMD(sf.Name), sf.File, sf.LineCount, escapeMD(scope))
	}
	b.WriteString("\n")

	if len(conns) > 0 {
		b.WriteString("## Cloud Connections (`ConnectionReferences`)\n\n")
		b.WriteString("| ConnectorId | InternalId (`Connection:`) | DisplayName |\n")
		b.WriteString("| :--- | :--- | :--- |\n")
		for _, c := range conns {
			fmt.Fprintf(&b, "| `%s` | `%s` | %s |\n", escapeMD(c.ConnectorID), escapeMD(c.InternalID), escapeMD(c.DisplayName))
		}
		b.WriteString("\n")
	}

	if ui != nil && ui.ScreenCount > 0 {
		fmt.Fprintf(&b, "## UI Elements (`appmask`)\n\n")
		fmt.Fprintf(&b, "- **Screens:** %d | **Controls:** %d _(full selectors in `ui_controls.summary.json`)_\n\n", ui.ScreenCount, ui.ControlCount)
		b.WriteString("```robin\n")
		for _, sc := range ui.Screens {
			sEsc := escapeRobinKey(sc.Name)
			if len(sc.Controls) == 0 {
				fmt.Fprintf(&b, "appmask['%s']\n", sEsc)
				continue
			}
			for _, ctrl := range sc.Controls {
				fmt.Fprintf(&b, "appmask['%s']['%s']\n", sEsc, escapeRobinKey(ctrl.Name))
			}
		}
		b.WriteString("```\n")
	}

	return b.String()
}

func escapeRobinKey(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `'`, `\'`)
	return s
}

func escapeMD(s string) string {
	s = strings.ReplaceAll(s, "|", `\|`)
	s = strings.ReplaceAll(s, "\r\n", " ")
	s = strings.ReplaceAll(s, "\n", " ")
	return s
}

func marshalPrettyJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func writeIfChanged(path string, data []byte, force bool) (bool, error) {
	if !force {
		if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, data) {
			return false, nil
		}
	}
	if err := workspace.WriteFileAtomic(path, data, 0o644); err != nil {
		return false, err
	}
	return true, nil
}

func countNonEmptyLines(s string) int {
	count := 0
	for line := range strings.SplitSeq(s, "\n") {
		if strings.TrimSpace(line) != "" {
			count++
		}
	}
	return count
}

var windowsReservedNames = []string{
	"CON", "PRN", "AUX", "NUL",
	"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
	"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9",
}

// SanitizeFileName converts a flow or subflow name into a safe Windows/cross-platform filename.
func SanitizeFileName(name, fallback string) string {
	cleaned := strings.TrimSpace(name)
	if cleaned == "" {
		cleaned = fallback
	}

	var b strings.Builder
	b.Grow(len(cleaned))
	prevSpace := false
	for _, r := range cleaned {
		switch {
		case r < 0x20 || strings.ContainsRune(`<>:"/\|?*`, r):
			b.WriteByte('_')
			prevSpace = false
		case unicode.IsSpace(r):
			if !prevSpace {
				b.WriteByte(' ')
				prevSpace = true
			}
		default:
			b.WriteRune(r)
			prevSpace = false
		}
	}

	out := strings.TrimRight(strings.TrimSpace(b.String()), ". ")
	if out == "" {
		out = fallback
	}
	if slices.Contains(windowsReservedNames, strings.ToUpper(out)) {
		out = "_" + out
	}
	return out
}
