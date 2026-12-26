package service

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Khaym03/padc/internal/config"
	"github.com/Khaym03/padc/internal/exporter"
	"github.com/Khaym03/padc/internal/robin"
)

// CheckRequest configures 3-layer validation across one or more exported flows.
type CheckRequest struct {
	Flow     string
	Unit     string
	OutDir   string
	Strict   bool
	NoStatic bool
}

// CheckUnitReport holds Layer 1/2/3a diagnostics for a single Robin unit.
type CheckUnitReport struct {
	Name         string             `json:"name"`
	RelPath      string             `json:"rel_path"`
	ErrorCount   int                `json:"error_count"`
	WarningCount int                `json:"warning_count"`
	Diagnostics  []robin.Diagnostic `json:"diagnostics"`
}

// CheckFlowReport aggregates unit and flow-level static diagnostics for one exported flow.
type CheckFlowReport struct {
	FlowName        string             `json:"flow_name"`
	FlowID          string             `json:"flow_id,omitempty"`
	Dir             string             `json:"dir"`
	ErrorCount      int                `json:"error_count"`
	WarningCount    int                `json:"warning_count"`
	Units           []CheckUnitReport  `json:"units"`
	FlowDiagnostics []robin.Diagnostic `json:"flow_diagnostics,omitempty"`
}

// CheckReport summarizes a 3-layer validation run.
type CheckReport struct {
	OutDir       string            `json:"out_dir"`
	KBVersion    string            `json:"kb_version"`
	Strict       bool              `json:"strict"`
	Passed       bool              `json:"passed"`
	ErrorCount   int               `json:"error_count"`
	WarningCount int               `json:"warning_count"`
	Flows        []CheckFlowReport `json:"flows"`
}

// Check runs Layer 1 (SYNTAX), Layer 2 (KB), Layer 3a (REFS), and Layer 3b (STATIC) validation.
func (s *Service) Check(req CheckRequest) (CheckReport, error) {
	idx, err := s.loadKB()
	if err != nil {
		return CheckReport{}, err
	}

	outDir := s.effectiveFlowsDir(req.OutDir)
	flowDirs, err := resolveExportedFlowDirs(outDir, req.Flow)
	if err != nil {
		return CheckReport{}, fmt.Errorf("read flows directory %q: %w", outDir, err)
	}
	if len(flowDirs) == 0 {
		return CheckReport{}, fmt.Errorf("no exported flows found in %q matching %q", outDir, req.Flow)
	}

	wsDirs, _ := s.searchDirs()
	report := CheckReport{
		OutDir:    outDir,
		KBVersion: idx.Info().Version,
		Strict:    req.Strict,
		Flows:     make([]CheckFlowReport, 0, len(flowDirs)),
	}

	for _, fd := range flowDirs {
		flowRep, err := s.checkFlow(fd, wsDirs, idx, req)
		if err != nil {
			return CheckReport{}, err
		}
		report.ErrorCount += flowRep.ErrorCount
		report.WarningCount += flowRep.WarningCount
		report.Flows = append(report.Flows, flowRep)
	}

	report.Passed = report.ErrorCount == 0 && (!req.Strict || report.WarningCount == 0)
	return report, nil
}

func (s *Service) checkFlow(
	flowDir string,
	wsDirs []string,
	catalog robin.ActionCatalog,
	req CheckRequest,
) (CheckFlowReport, error) {
	flowName := filepath.Base(flowDir)
	flowRep := CheckFlowReport{
		FlowName: flowName,
		Dir:      flowDir,
		Units:    []CheckUnitReport{},
	}

	assets := s.loadAssetsWithLiveFallback(flowDir, wsDirs)
	knownConns := make([]robin.KnownConnection, len(assets.ConnectionReferences))
	for i, c := range assets.ConnectionReferences {
		knownConns[i] = robin.KnownConnection{
			InternalID:  c.InternalID,
			ConnectorID: c.ConnectorID,
			DisplayName: c.DisplayName,
		}
	}
	refCatalog := robin.RefCatalog{
		ControlRepoJSON: assets.ControlRepoJSON,
		ImageRepoJSON:   assets.ImageRepoJSON,
		Connections:     knownConns,
	}

	var flowArgs []robin.FlowArgInfo
	var sensitiveVars []string
	knownVarsSet := make(map[string]struct{})
	addKnown := func(name string) {
		name = strings.ToLower(strings.TrimSpace(name))
		if name != "" {
			knownVarsSet[name] = struct{}{}
		}
	}

	if fullBytes, err := os.ReadFile(filepath.Join(flowDir, "full.robin")); err == nil && len(fullBytes) > 0 {
		fullStr := string(fullBytes)
		sensitiveVars = robin.ExtractSensitiveVars(fullStr)
		parsedFull := robin.Parse(fullStr)
		for _, pa := range parsedFull.Arguments {
			addKnown(pa.Name)
			flowArgs = append(flowArgs, robin.FlowArgInfo{
				Name:            pa.Name,
				Direction:       pa.Direction,
				HasDefaultValue: pa.HasDefaultValue,
			})
		}
	}

	subParamsByName := make(map[string]exporter.SubflowMeta)
	if meta, err := readFlowMetaFile(flowDir); err == nil {
		flowRep.FlowID = meta.FlowID
		if meta.FlowName != "" {
			flowRep.FlowName = meta.FlowName
		}
		for _, sf := range meta.Subflows {
			subParamsByName[strings.ToLower(sf.Name)] = sf
			san := exporter.SanitizeFileName(sf.Name, sf.Name)
			subParamsByName[strings.ToLower(san)] = sf
			for _, p := range sf.InputParams {
				addKnown(p)
			}
			for _, p := range sf.OutputParams {
				addKnown(p)
			}
		}
		if len(flowArgs) == 0 {
			for _, a := range meta.Arguments {
				addKnown(a.Name)
				flowArgs = append(flowArgs, robin.FlowArgInfo{
					Name:            a.Name,
					Direction:       a.Direction,
					HasDefaultValue: a.HasDefaultValue,
				})
			}
		}
	}

	units := listExportedUnits(flowDir)
	unitCodes := make(map[string]string, len(units))
	analysisUnits := make([]robin.AnalysisUnit, 0, len(units))
	fileByUnit := make(map[string]string, len(units))

	// Pre-collect flow-wide variables across all units so cross-subflow variables never false-positive.
	for _, u := range units {
		raw, err := os.ReadFile(u.Path)
		if err != nil {
			return CheckFlowReport{}, err
		}
		code := string(raw)
		unitCodes[u.RelPath] = code
		fileByUnit[strings.ToLower(u.Name)] = u.RelPath
		for _, v := range robin.ExtractFlowVars(code, catalog) {
			addKnown(v)
		}
		au := robin.AnalysisUnit{
			Name:   u.Name,
			IsMain: strings.EqualFold(u.Name, "Main"),
			Code:   code,
		}
		if sf, ok := subParamsByName[strings.ToLower(u.Name)]; ok {
			au.InputParams = sf.InputParams
			au.OutputParams = sf.OutputParams
		}
		analysisUnits = append(analysisUnits, au)
	}

	knownVars := make([]string, 0, len(knownVarsSet))
	for v := range knownVarsSet {
		knownVars = append(knownVars, v)
	}

	unitFilter := strings.TrimSuffix(strings.ToLower(strings.TrimSpace(req.Unit)), ".robin")
	for _, u := range units {
		if unitFilter != "" && !strings.EqualFold(u.Name, unitFilter) && !strings.Contains(strings.ToLower(u.Name), unitFilter) {
			continue
		}
		code := unitCodes[u.RelPath]
		res := robin.CheckUnit(code, catalog, robin.CheckOptions{
			File:                 u.RelPath,
			Unit:                 u.Name,
			KnownVars:            knownVars,
			IsSubflow:            !strings.EqualFold(u.Name, "Main"),
			AllowCloudConnectors: true,
		})
		refDiags := robin.CheckRefs(code, refCatalog, u.RelPath, u.Name)

		diags := make([]robin.Diagnostic, 0, len(res.Diagnostics)+len(refDiags))
		diags = append(diags, res.Diagnostics...)
		diags = append(diags, refDiags...)

		uReport := CheckUnitReport{
			Name:        u.Name,
			RelPath:     u.RelPath,
			Diagnostics: diags,
		}
		for _, d := range diags {
			if d.Severity == robin.SeverityError {
				uReport.ErrorCount++
			} else {
				uReport.WarningCount++
			}
		}
		flowRep.ErrorCount += uReport.ErrorCount
		flowRep.WarningCount += uReport.WarningCount
		flowRep.Units = append(flowRep.Units, uReport)
	}

	// Layer 3b: Microsoft PAD Static Analysis warnings across the full flow.
	if !req.NoStatic {
		staticDiags := robin.AnalyzeFlowDiagnostics(robin.FlowAnalysisInput{
			Arguments:     flowArgs,
			SensitiveVars: sensitiveVars,
			Units:         analysisUnits,
		}, fileByUnit)
		for _, d := range staticDiags {
			if unitFilter != "" && !strings.EqualFold(d.Unit, unitFilter) && !strings.Contains(strings.ToLower(d.Unit), unitFilter) {
				continue
			}
			flowRep.WarningCount++
			if d.Unit == "(flow)" {
				flowRep.FlowDiagnostics = append(flowRep.FlowDiagnostics, d)
				continue
			}
			attached := false
			for i := range flowRep.Units {
				if strings.EqualFold(flowRep.Units[i].Name, d.Unit) {
					flowRep.Units[i].Diagnostics = append(flowRep.Units[i].Diagnostics, d)
					flowRep.Units[i].WarningCount++
					attached = true
					break
				}
			}
			if !attached {
				flowRep.FlowDiagnostics = append(flowRep.FlowDiagnostics, d)
			}
		}
	}

	for _, d := range s.scopeDiagnostics(flowDir) {
		if unitFilter != "" && !strings.Contains(strings.ToLower(d.Unit), unitFilter) {
			continue
		}
		flowRep.WarningCount++
		flowRep.FlowDiagnostics = append(flowRep.FlowDiagnostics, d)
	}

	return flowRep, nil
}

// scopeDiagnostics suggests global scope for local subflows. It stays quiet when the user prefers
// local ones or flow.io.json asks for that scope explicitly: the choice is theirs.
func (s *Service) scopeDiagnostics(flowDir string) []robin.Diagnostic {
	if s.opts.SubflowScope != config.ScopeGlobal {
		return nil
	}
	contract, err := loadFlowIOContract(flowDir, s.opts.SubflowScope)
	if err != nil {
		return nil // Reported by FlowIO.
	}
	chosen := make(map[string]bool)
	if m, _, err := readFlowIOManifest(flowDir); err == nil && m != nil {
		for _, sf := range m.Subflows {
			if strings.EqualFold(strings.TrimSpace(sf.Scope), config.ScopeLocal) {
				chosen[strings.ToLower(strings.TrimSpace(sf.Name))] = true
			}
		}
	}
	var diags []robin.Diagnostic
	for _, sf := range contract.Subflows {
		if sf.Scope != config.ScopeLocal || chosen[strings.ToLower(sf.Name)] {
			continue
		}
		diags = append(diags, robin.Diagnostic{
			Layer:      robin.LayerStatic,
			Severity:   robin.SeverityWarning,
			File:       sf.File,
			Unit:       sf.Name,
			Rule:       "local-subflow",
			Message:    fmt.Sprintf("el subflow %q es local: sus entradas y salidas se crean a mano en PAD", sf.Name),
			Suggestion: `usa alcance global, o declara "scope": "local" en flow.io.json si lo prefieres así`,
		})
	}
	return diags
}
