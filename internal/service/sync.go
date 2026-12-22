package service

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Khaym03/padc/internal/clippack"
	"github.com/Khaym03/padc/internal/controls"
	"github.com/Khaym03/padc/internal/exporter"
	"github.com/Khaym03/padc/internal/robin"
	"github.com/Khaym03/padc/internal/workspace"
)

// ClipValidationError is returned when packing fails syntax or missing-reference validation.
type ClipValidationError struct {
	Flow   string              `json:"flow"`
	Unit   string              `json:"unit"`
	Result clippack.PackResult `json:"result"`
}

func (e *ClipValidationError) Error() string {
	return fmt.Sprintf("validation failed for %s / %s: %d lint issue(s), %d missing control(s), %d missing image(s), %d missing connection(s)",
		e.Flow, e.Unit,
		len(e.Result.LintIssues),
		len(e.Result.MissingControls),
		len(e.Result.MissingImages),
		len(e.Result.MissingConnections))
}

// ClipRequest configures unit validation and clipboard packaging.
type ClipRequest struct {
	Flow             string
	Unit             string
	OutDir           string
	NoRepo           bool
	StripScreenshots bool
	Force            bool
	Bootstrap        bool
	All              bool
	DryRun           bool
	ToStdout         bool
}

// BootstrapChecklist lists arguments and subflows to create in PAD Designer on Day 0.
type BootstrapChecklist struct {
	Arguments []exporter.ArgumentMeta `json:"arguments,omitempty"`
	Subflows  []string                `json:"subflows,omitempty"`
}

// ClippedUnit holds the packing result for a single unit.
type ClippedUnit struct {
	Name    string              `json:"name"`
	RelPath string              `json:"rel_path"`
	Result  clippack.PackResult `json:"result"`
}

// ClipReport summarizes a Clip operation.
type ClipReport struct {
	FlowName  string              `json:"flow_name"`
	FlowDir   string              `json:"flow_dir"`
	Copied    bool                `json:"copied"`
	Units     []ClippedUnit       `json:"units"`
	Checklist *BootstrapChecklist `json:"checklist,omitempty"`
	Note      string              `json:"note,omitempty"`
}

// Clip validates and packs one or more Robin units with # [ControlRepository] metadata.
// When exactly one unit is selected and neither DryRun nor ToStdout is true, the payload is copied to the clipboard.
func (s *Service) Clip(req ClipRequest) (ClipReport, error) {
	if strings.TrimSpace(req.Flow) == "" {
		return ClipReport{}, fmt.Errorf("flow name or GUID is required")
	}

	outDir := s.effectiveFlowsDir(req.OutDir)
	flowDirs, err := resolveExportedFlowDirs(outDir, req.Flow)
	if err != nil {
		return ClipReport{}, fmt.Errorf("read flows directory %q: %w", outDir, err)
	}
	if len(flowDirs) == 0 {
		return ClipReport{}, fmt.Errorf("exported flow %q not found in %q (run 'padc export' first)", req.Flow, outDir)
	}
	if len(flowDirs) > 1 {
		names := make([]string, len(flowDirs))
		for i, d := range flowDirs {
			names[i] = filepath.Base(d)
		}
		return ClipReport{}, fmt.Errorf("flow filter %q matched multiple flows: %s", req.Flow, strings.Join(names, ", "))
	}

	flowDir := flowDirs[0]
	flowName := filepath.Base(flowDir)
	wsDirs, _ := s.searchDirs()
	assets := s.loadAssetsWithLiveFallback(flowDir, wsDirs)

	packOpts := clippack.Options{
		NoRepo:                 req.NoRepo,
		StripScreenshots:       req.StripScreenshots,
		AllowMissingRefs:       req.Force,
		AutoResolveConnections: true,
		BootstrapStubs:         req.Bootstrap,
	}

	report := ClipReport{
		FlowName: flowName,
		FlowDir:  flowDir,
		Units:    []ClippedUnit{},
	}
	if req.Bootstrap {
		report.Checklist = buildBootstrapChecklist(flowDir)
	}

	var selected []ExportedUnit
	if strings.TrimSpace(req.Unit) != "" {
		unit, err := resolveSingleUnit(flowDir, req.Unit)
		if err != nil {
			return ClipReport{}, err
		}
		selected = []ExportedUnit{unit}
	} else {
		units := listExportedUnits(flowDir)
		if len(units) == 0 {
			return ClipReport{}, fmt.Errorf("no .robin files found in %q", flowDir)
		}
		selected = units
		if !req.All {
			changed, compared := detectChangedUnits(flowDir, units, wsDirs)
			if compared {
				if len(changed) == 0 {
					report.Note = fmt.Sprintf("no local edits detected in %q relative to PAD", flowName)
					return report, nil
				}
				selected = changed
			}
		}
	}

	packed := make([]ClippedUnit, 0, len(selected))
	for _, u := range selected {
		raw, err := os.ReadFile(u.Path)
		if err != nil {
			return ClipReport{}, err
		}
		res, err := clippack.PackUnit(string(raw), assets, packOpts)
		if err != nil {
			return ClipReport{}, err
		}
		if res.HasBlockingErrors(packOpts.AllowMissingRefs) {
			return ClipReport{}, &ClipValidationError{
				Flow:   flowName,
				Unit:   u.Name,
				Result: res,
			}
		}
		packed = append(packed, ClippedUnit{
			Name:    u.Name,
			RelPath: u.RelPath,
			Result:  res,
		})
	}
	report.Units = packed

	if req.DryRun || req.ToStdout {
		return report, nil
	}

	if len(packed) > 1 {
		names := make([]string, len(packed))
		for i, u := range packed {
			names[i] = u.Name
		}
		return ClipReport{}, fmt.Errorf("multiple units matched (%s); specify a single subflow or pass --stdout", strings.Join(names, ", "))
	}

	if len(packed) == 1 {
		if err := s.opts.Clipboard.WriteText(packed[0].Result.Payload); err != nil {
			return ClipReport{}, err
		}
		report.Copied = true
	}

	return report, nil
}

// LearnRequest configures absorbing a PAD Designer clipboard payload.
type LearnRequest struct {
	Flow         string
	OutDir       string
	Local        bool
	RawClipboard string // When non-empty, used instead of reading from Clipboard
}

// LearnReport summarizes repositories and connections updated by Learn.
type LearnReport struct {
	ConnectionsFile    string                   `json:"connections_file,omitempty"`
	ConnectionsLearned int                      `json:"connections_learned"`
	Connections        []clippack.ConnectionRef `json:"connections,omitempty"`
	FlowDir            string                   `json:"flow_dir,omitempty"`
	ScreensAdded       int                      `json:"screens_added"`
	ControlsAdded      int                      `json:"controls_added"`
	ImagesAdded        int                      `json:"images_added"`
	SummaryUpdated     bool                     `json:"summary_updated"`
}

// Learn parses a # [ControlRepository] clipboard snippet, merges learned ConnectionReferences
// into the global or local store, and optionally merges UI/image repos into an exported flow.
func (s *Service) Learn(req LearnRequest) (LearnReport, error) {
	rawClip := req.RawClipboard
	if rawClip == "" {
		var err error
		rawClip, err = s.opts.Clipboard.ReadText()
		if err != nil {
			return LearnReport{}, err
		}
	}

	parsed, err := clippack.ParseClipboardFooter(rawClip)
	if err != nil {
		return LearnReport{}, err
	}

	report := LearnReport{
		ConnectionsLearned: len(parsed.ConnectionReferences),
		Connections:        parsed.ConnectionReferences,
	}

	targetConnFile := s.targetConnectionsPath(req.Local)
	if len(parsed.ConnectionReferences) > 0 && targetConnFile != "" {
		existing, err := clippack.LoadGlobalConnections(targetConnFile)
		if err != nil {
			return LearnReport{}, err
		}
		merged := clippack.MergeConnectionRefs(existing, parsed.ConnectionReferences)
		if err := clippack.SaveGlobalConnections(targetConnFile, merged); err != nil {
			return LearnReport{}, err
		}
		report.ConnectionsFile = targetConnFile
	}

	if strings.TrimSpace(req.Flow) == "" {
		return report, nil
	}

	outDir := s.effectiveFlowsDir(req.OutDir)
	flowDirs, err := resolveExportedFlowDirs(outDir, req.Flow)
	if err != nil {
		return LearnReport{}, fmt.Errorf("read flows directory %q: %w", outDir, err)
	}
	if len(flowDirs) == 0 {
		return LearnReport{}, fmt.Errorf("exported flow %q not found in %q", req.Flow, outDir)
	}
	if len(flowDirs) > 1 {
		return LearnReport{}, fmt.Errorf("flow filter %q matched multiple flows; be more specific", req.Flow)
	}

	flowDir := flowDirs[0]
	padDir := filepath.Join(flowDir, ".pad")
	report.FlowDir = flowDir

	cm := clippack.LoadClipboardMeta(flowDir)
	if parsed.ImportMeta.Type != "" {
		cm.ImportMetadata = parsed.ImportMeta
	}
	cm.ConnectionReferences = clippack.MergeConnectionRefs(cm.ConnectionReferences, parsed.ConnectionReferences)
	if err := clippack.SaveClipboardMeta(flowDir, cm); err != nil {
		return LearnReport{}, err
	}

	var uiSummary *controls.Summary
	ctrlPath := filepath.Join(padDir, "controlRepo.appmask")
	existingCtrlBytes, _ := os.ReadFile(ctrlPath)
	mergedCtrl := string(existingCtrlBytes)
	if strings.TrimSpace(parsed.ControlRepoJSON) != "" {
		mergedCtrl, report.ScreensAdded, report.ControlsAdded, err = clippack.MergeControlRepoJSON(mergedCtrl, parsed.ControlRepoJSON)
		if err != nil {
			return LearnReport{}, fmt.Errorf("merge controlRepo.appmask: %w", err)
		}
		if err := workspace.WriteFileAtomic(ctrlPath, []byte(mergedCtrl), 0o644); err != nil {
			return LearnReport{}, err
		}
	}
	if strings.TrimSpace(mergedCtrl) != "" {
		if sum, err := controls.Summarize(mergedCtrl); err == nil && sum != nil {
			uiSummary = sum
			if uiBytes, err := marshalPrettyJSON(sum); err == nil {
				if err := workspace.WriteFileAtomic(filepath.Join(flowDir, "ui_controls.summary.json"), uiBytes, 0o644); err != nil {
					return LearnReport{}, err
				}
			}
		}
	}

	if strings.TrimSpace(parsed.ImageRepoJSON) != "" {
		imgPath := filepath.Join(padDir, "imageRepo.imgrepo")
		existingImgBytes, _ := os.ReadFile(imgPath)
		mergedImg, imgsAdded, err := clippack.MergeImageRepoJSON(string(existingImgBytes), parsed.ImageRepoJSON)
		if err != nil {
			return LearnReport{}, fmt.Errorf("merge imageRepo.imgrepo: %w", err)
		}
		if err := workspace.WriteFileAtomic(imgPath, []byte(mergedImg), 0o644); err != nil {
			return LearnReport{}, err
		}
		report.ImagesAdded = imgsAdded
	}

	if meta, err := readFlowMetaFile(flowDir); err == nil {
		if uiSummary != nil {
			meta.UIScreenCount = uiSummary.ScreenCount
			meta.UIControlCount = uiSummary.ControlCount
		}
		md := exporter.RenderSummaryMarkdown(*meta, uiSummary, cm.ConnectionReferences)
		if err := workspace.WriteFileAtomic(filepath.Join(flowDir, "flow.summary.md"), []byte(md), 0o644); err != nil {
			return LearnReport{}, err
		}
		report.SummaryUpdated = true
	}

	return report, nil
}

func (s *Service) targetConnectionsPath(local bool) string {
	if local || s.opts.GlobalConnectionsPath == "" {
		return s.opts.LocalConnectionsPath
	}
	return s.opts.GlobalConnectionsPath
}

func buildBootstrapChecklist(flowDir string) *BootstrapChecklist {
	cl := &BootstrapChecklist{}
	if meta, err := readFlowMetaFile(flowDir); err == nil {
		cl.Arguments = meta.Arguments
	}
	for _, u := range listExportedUnits(flowDir) {
		if !strings.EqualFold(u.Name, "Main") {
			cl.Subflows = append(cl.Subflows, u.Name)
		}
	}
	return cl
}

func resolveSingleUnit(flowDir, query string) (ExportedUnit, error) {
	if info, err := os.Stat(query); err == nil && !info.IsDir() {
		base := strings.TrimSuffix(filepath.Base(query), filepath.Ext(query))
		return ExportedUnit{
			Name:    base,
			RelPath: filepath.ToSlash(query),
			Path:    query,
		}, nil
	}

	units := listExportedUnits(flowDir)
	qClean := strings.TrimSuffix(strings.TrimSpace(query), ".robin")
	var partials []ExportedUnit
	for _, u := range units {
		if strings.EqualFold(u.Name, qClean) {
			return u, nil
		}
		if strings.Contains(strings.ToLower(u.Name), strings.ToLower(qClean)) {
			partials = append(partials, u)
		}
	}
	if len(partials) == 1 {
		return partials[0], nil
	}
	if len(partials) > 1 {
		names := make([]string, len(partials))
		for i, p := range partials {
			names[i] = p.Name
		}
		return ExportedUnit{}, fmt.Errorf("subflow %q is ambiguous: %s", query, strings.Join(names, ", "))
	}

	avail := make([]string, len(units))
	for i, u := range units {
		avail[i] = u.Name
	}
	return ExportedUnit{}, fmt.Errorf("subflow %q not found (available: %s)", query, strings.Join(avail, ", "))
}

func detectChangedUnits(flowDir string, units []ExportedUnit, wsDirs []string) ([]ExportedUnit, bool) {
	var baselineScript string
	if meta, err := readFlowMetaFile(flowDir); err == nil && meta.FlowID != "" && len(wsDirs) > 0 {
		if snaps, err := workspace.DiscoverMulti(wsDirs, nil); err == nil {
			for _, snap := range snaps {
				if strings.EqualFold(snap.FlowID, meta.FlowID) {
					baselineScript = snap.Script
					break
				}
			}
		}
	}
	if baselineScript == "" {
		if raw, err := os.ReadFile(filepath.Join(flowDir, "full.robin")); err == nil && len(raw) > 0 {
			baselineScript = string(raw)
		}
	}
	if baselineScript == "" {
		return nil, false
	}

	parsed := robin.Parse(baselineScript)
	baselineByUnit := map[string]string{
		"main": normalizeCompare(parsed.Main),
	}
	for _, sf := range parsed.Subflows {
		san := exporter.SanitizeFileName(sf.Name, sf.Name)
		baselineByUnit[strings.ToLower(san)] = normalizeCompare(sf.Body)
		baselineByUnit[strings.ToLower(sf.Name)] = normalizeCompare(sf.Body)
	}

	var changed []ExportedUnit
	for _, u := range units {
		raw, err := os.ReadFile(u.Path)
		if err != nil {
			continue
		}
		cur := normalizeCompare(string(raw))
		base, existed := baselineByUnit[strings.ToLower(u.Name)]
		if !existed || cur != base {
			changed = append(changed, u)
		}
	}
	return changed, true
}

func normalizeCompare(s string) string {
	s = strings.TrimPrefix(s, "\uFEFF")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	return strings.TrimSpace(s)
}
