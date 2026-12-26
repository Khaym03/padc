package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Khaym03/padc/internal/config"
	"github.com/Khaym03/padc/internal/exporter"
	"github.com/Khaym03/padc/internal/robin"
)

// FlowIOFileName is the AI-authored contract manifest stored alongside Main.robin.
const FlowIOFileName = "flow.io.json"

// FlowIOManifest defines the optional AI-authored I/O and subflow description contract
// stored in flows/<Flow>/flow.io.json (protected from padc export overwrites).
type FlowIOManifest struct {
	Description string               `json:"description,omitempty"`
	Inputs      []IOVariableManifest `json:"inputs,omitempty"`
	Outputs     []IOVariableManifest `json:"outputs,omitempty"`
	Subflows    []IOSubflowManifest  `json:"subflows,omitempty"`
}

// IOVariableManifest describes one Main Input or Output variable in flow.io.json.
type IOVariableManifest struct {
	Name         string `json:"name"`
	ExternalName string `json:"external_name,omitempty"`
	DataType     string `json:"data_type,omitempty"`
	Optional     bool   `json:"optional"`
	DefaultValue string `json:"default_value,omitempty"`
	Description  string `json:"description,omitempty"`
}

// IOSubflowManifest describes one subflow entry in flow.io.json.
// DataType and Optional are intentionally omitted because PAD only requires them on Main I/O.
// Scope is "global" or "local"; when empty, the scope preference applies.
type IOSubflowManifest struct {
	Name        string   `json:"name"`
	Scope       string   `json:"scope,omitempty"`
	Description string   `json:"description,omitempty"`
	Inputs      []string `json:"inputs,omitempty"`
	Outputs     []string `json:"outputs,omitempty"`
}

// FlowIORequest filters exported flows for I/O contract inspection.
type FlowIORequest struct {
	Flow   string
	OutDir string
}

// FlowIOReport aggregates merged I/O and subflow contracts across exported flows.
type FlowIOReport struct {
	OutDir       string           `json:"out_dir"`
	SubflowScope string           `json:"subflow_scope"` // Scope the user prefers for new subflows
	Flows        []FlowIOContract `json:"flows"`
}

// FlowIOContract holds the merged Main inputs/outputs and subflow list for a single flow.
type FlowIOContract struct {
	FlowName    string       `json:"flow_name"`
	FlowID      string       `json:"flow_id,omitempty"`
	Dir         string       `json:"dir"`
	Description string       `json:"description,omitempty"`
	HasManifest bool         `json:"has_manifest"`
	Inputs      []IOVariable `json:"inputs"`
	Outputs     []IOVariable `json:"outputs"`
	Subflows    []IOSubflow  `json:"subflows"`
}

// IOVariable is a merged Main Input or Output variable ready for inspection and clipboard copy.
type IOVariable struct {
	Name         string    `json:"name"`
	ExternalName string    `json:"external_name,omitempty"`
	Direction    string    `json:"direction"`
	DataType     string    `json:"data_type,omitempty"`
	Optional     bool      `json:"optional"`
	DefaultValue string    `json:"default_value,omitempty"`
	Description  string    `json:"description,omitempty"`
	State        UnitState `json:"state"`
	Source       string    `json:"source"`
}

// IOSubflow is a merged subflow entry combining flow.io.json, flow.meta.json, and subflows/*.robin.
type IOSubflow struct {
	Name         string    `json:"name"`
	Scope        string    `json:"scope,omitempty"` // "global" or "local"
	File         string    `json:"file,omitempty"`
	Description  string    `json:"description,omitempty"`
	Signature    string    `json:"signature,omitempty"`
	InputParams  []string  `json:"input_params,omitempty"`
	OutputParams []string  `json:"output_params,omitempty"`
	State        UnitState `json:"state"`
	Source       string    `json:"source"`
}

// FlowIO merges flow.io.json (AI-authored), flow.meta.json (PAD-exported), and disk subflows/*.robin.
func (s *Service) FlowIO(req FlowIORequest) (FlowIOReport, error) {
	outDir := s.effectiveFlowsDir(req.OutDir)
	flowDirs, err := resolveExportedFlowDirs(outDir, req.Flow)
	if err != nil {
		return FlowIOReport{}, fmt.Errorf("read flows directory %q: %w", outDir, err)
	}

	report := FlowIOReport{
		OutDir:       outDir,
		SubflowScope: s.opts.SubflowScope,
		Flows:        make([]FlowIOContract, 0, len(flowDirs)),
	}

	for _, fd := range flowDirs {
		contract, err := loadFlowIOContract(fd, s.opts.SubflowScope)
		if err != nil {
			return FlowIOReport{}, err
		}
		report.Flows = append(report.Flows, contract)
	}

	return report, nil
}

func loadFlowIOContract(flowDir, defaultScope string) (FlowIOContract, error) {
	contract := FlowIOContract{
		FlowName: filepath.Base(flowDir),
		Dir:      flowDir,
		Inputs:   []IOVariable{},
		Outputs:  []IOVariable{},
		Subflows: []IOSubflow{},
	}

	var meta *exporter.FlowMeta
	if m, err := readFlowMetaFile(flowDir); err == nil {
		meta = m
		contract.FlowID = m.FlowID
	}

	manifest, hasManifest, err := readFlowIOManifest(flowDir)
	if err != nil {
		return FlowIOContract{}, err
	}
	contract.HasManifest = hasManifest
	if manifest != nil {
		contract.Description = strings.TrimSpace(manifest.Description)
	}

	var metaInputs, metaOutputs []exporter.ArgumentMeta
	var metaSubflows []exporter.SubflowMeta
	if meta != nil {
		needsDefaultBackfill := false
		for _, arg := range meta.Arguments {
			if arg.HasDefaultValue && arg.DefaultValue == "" {
				needsDefaultBackfill = true
				break
			}
		}
		if needsDefaultBackfill {
			if rawFull, err := os.ReadFile(filepath.Join(flowDir, "full.robin")); err == nil {
				parsed := robin.Parse(string(rawFull))
				defaultsByName := make(map[string]string, len(parsed.Arguments))
				for _, pa := range parsed.Arguments {
					if pa.HasDefaultValue && pa.DefaultValue != "" {
						defaultsByName[strings.ToLower(strings.TrimSpace(pa.Name))] = pa.DefaultValue
					}
				}
				for i := range meta.Arguments {
					if meta.Arguments[i].DefaultValue == "" {
						key := strings.ToLower(strings.TrimSpace(meta.Arguments[i].Name))
						if dv, ok := defaultsByName[key]; ok {
							meta.Arguments[i].DefaultValue = dv
						}
					}
				}
			}
		}
		for _, arg := range meta.Arguments {
			switch {
			case strings.EqualFold(arg.Direction, "Input"):
				metaInputs = append(metaInputs, arg)
			case strings.EqualFold(arg.Direction, "Output"):
				metaOutputs = append(metaOutputs, arg)
			}
		}
		metaSubflows = meta.Subflows
	}

	var manifestInputs, manifestOutputs []IOVariableManifest
	var manifestSubflows []IOSubflowManifest
	if manifest != nil {
		manifestInputs = manifest.Inputs
		manifestOutputs = manifest.Outputs
		manifestSubflows = manifest.Subflows
	}

	contract.Inputs = mergeIOVariables("Input", manifestInputs, metaInputs)
	contract.Outputs = mergeIOVariables("Output", manifestOutputs, metaOutputs)

	var diskSubflows []ExportedUnit
	for _, u := range listExportedUnits(flowDir) {
		if !strings.EqualFold(u.Name, "Main") {
			diskSubflows = append(diskSubflows, u)
		}
	}
	contract.Subflows = mergeIOSubflows(manifestSubflows, metaSubflows, diskSubflows, defaultScope)

	return contract, nil
}

func readFlowIOManifest(flowDir string) (*FlowIOManifest, bool, error) {
	path := filepath.Join(flowDir, FlowIOFileName)
	raw, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, fmt.Errorf("read %s: %w", path, err)
	}
	var m FlowIOManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, true, fmt.Errorf("parse %s: %w", path, err)
	}
	return &m, true, nil
}

func mergeIOVariables(direction string, manifest []IOVariableManifest, meta []exporter.ArgumentMeta) []IOVariable {
	metaByName := make(map[string]exporter.ArgumentMeta, len(meta))
	for _, arg := range meta {
		key := strings.ToLower(strings.TrimSpace(arg.Name))
		if key != "" {
			metaByName[key] = arg
		}
	}

	seen := make(map[string]bool, len(manifest)+len(meta))
	out := make([]IOVariable, 0, len(manifest)+len(meta))

	for _, mv := range manifest {
		name := strings.TrimSpace(mv.Name)
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		if seen[key] {
			continue
		}
		seen[key] = true

		extName := strings.TrimSpace(mv.ExternalName)
		dataType := strings.TrimSpace(mv.DataType)
		desc := strings.TrimSpace(mv.Description)
		defVal := mv.DefaultValue

		arg, inMeta := metaByName[key]
		if !inMeta {
			if extName == "" {
				extName = name
			}
			out = append(out, IOVariable{
				Name:         name,
				ExternalName: extName,
				Direction:    direction,
				DataType:     dataType,
				Optional:     mv.Optional,
				DefaultValue: defVal,
				Description:  desc,
				State:        StateNew,
				Source:       FlowIOFileName,
			})
			continue
		}

		// Merged: flow.io.json takes precedence, falling back to flow.meta.json for empty fields.
		finalExtName := extName
		if finalExtName == "" {
			finalExtName = strings.TrimSpace(arg.FriendlyName)
		}
		if finalExtName == "" {
			finalExtName = arg.Name
		}
		finalDataType := dataType
		if finalDataType == "" {
			finalDataType = strings.TrimSpace(arg.DataType)
		}
		finalDesc := desc
		if finalDesc == "" {
			finalDesc = strings.TrimSpace(arg.Description)
		}
		finalDefVal := defVal
		if finalDefVal == "" {
			finalDefVal = arg.DefaultValue
		}

		state := StateSynced
		metaDesc := strings.TrimSpace(arg.Description)
		metaType := strings.TrimSpace(arg.DataType)
		metaFriendly := strings.TrimSpace(arg.FriendlyName)
		if desc != "" && desc != metaDesc {
			state = StateModified
		} else if dataType != "" && !strings.EqualFold(dataType, metaType) {
			state = StateModified
		} else if mv.Optional != arg.IsOptional {
			state = StateModified
		} else if extName != "" && extName != metaFriendly {
			state = StateModified
		} else if defVal != "" && defVal != arg.DefaultValue {
			state = StateModified
		}

		out = append(out, IOVariable{
			Name:         name,
			ExternalName: finalExtName,
			Direction:    direction,
			DataType:     finalDataType,
			Optional:     mv.Optional,
			DefaultValue: finalDefVal,
			Description:  finalDesc,
			State:        state,
			Source:       "merged",
		})
	}

	for _, arg := range meta {
		name := strings.TrimSpace(arg.Name)
		if name == "" {
			continue
		}
		key := strings.ToLower(name)
		if seen[key] {
			continue
		}
		seen[key] = true

		extName := strings.TrimSpace(arg.FriendlyName)
		if extName == "" {
			extName = name
		}
		out = append(out, IOVariable{
			Name:         name,
			ExternalName: extName,
			Direction:    direction,
			DataType:     strings.TrimSpace(arg.DataType),
			Optional:     arg.IsOptional,
			DefaultValue: arg.DefaultValue,
			Description:  strings.TrimSpace(arg.Description),
			State:        StateSynced,
			Source:       "flow.meta.json",
		})
	}

	return out
}

func mergeIOSubflows(manifest []IOSubflowManifest, meta []exporter.SubflowMeta, disk []ExportedUnit, defaultScope string) []IOSubflow {
	metaByName := make(map[string]exporter.SubflowMeta, len(meta))
	for _, sf := range meta {
		key := strings.ToLower(strings.TrimSpace(sf.Name))
		if key != "" {
			metaByName[key] = sf
		}
	}
	diskByName := make(map[string]ExportedUnit, len(disk))
	for _, u := range disk {
		key := strings.ToLower(strings.TrimSpace(u.Name))
		if key != "" {
			diskByName[key] = u
		}
	}

	seen := make(map[string]bool, len(manifest)+len(meta)+len(disk))
	out := make([]IOSubflow, 0, len(manifest)+len(meta)+len(disk))

	appendSubflow := func(ms IOSubflowManifest) {
		desc, manifestInputs, manifestOutputs := ms.Description, ms.Inputs, ms.Outputs
		wantScope := strings.ToLower(strings.TrimSpace(ms.Scope))
		name := strings.TrimSpace(ms.Name)
		if name == "" {
			return
		}
		key := strings.ToLower(name)
		if seen[key] {
			return
		}
		seen[key] = true

		msf, inMeta := metaByName[key]
		hasParams := len(manifestInputs)+len(manifestOutputs) > 0
		du, onDisk := diskByName[key]

		sf := IOSubflow{
			Name:         name,
			Description:  strings.TrimSpace(desc),
			InputParams:  manifestInputs,
			OutputParams: manifestOutputs,
			State:        StateNew,
			Scope:        subflowScope(wantScope, hasParams, defaultScope),
		}
		if inMeta {
			sf.State = StateSynced
			padScope := config.ScopeLocal
			if msf.IsGlobal {
				padScope = config.ScopeGlobal
			}
			if (wantScope != "" || hasParams) && sf.Scope != padScope {
				sf.State = StateModified
			} else {
				sf.Scope = padScope
			}
			sf.File = msf.File
			sf.Signature = msf.Signature
			if len(manifestInputs) == 0 {
				sf.InputParams = msf.InputParams
			} else if sf.Scope == config.ScopeLocal && !equalStringSlicesFold(manifestInputs, msf.InputParams) {
				sf.State = StateModified
			}
			if len(manifestOutputs) == 0 {
				sf.OutputParams = msf.OutputParams
			} else if sf.Scope == config.ScopeLocal && !equalStringSlicesFold(manifestOutputs, msf.OutputParams) {
				sf.State = StateModified
			}
		}
		if onDisk && sf.File == "" {
			sf.File = du.RelPath
		}

		switch {
		case (desc != "" || len(manifestInputs) > 0 || len(manifestOutputs) > 0) && inMeta:
			sf.Source = "merged"
		case desc != "" || len(manifestInputs) > 0 || len(manifestOutputs) > 0:
			sf.Source = FlowIOFileName
		case inMeta:
			sf.Source = "flow.meta.json"
		default:
			sf.Source = "subflows"
		}

		out = append(out, sf)
	}

	for _, ms := range manifest {
		appendSubflow(ms)
	}
	for _, msf := range meta {
		appendSubflow(IOSubflowManifest{Name: msf.Name})
	}
	for _, du := range disk {
		appendSubflow(IOSubflowManifest{Name: du.Name})
	}

	return out
}

// subflowScope resolves the scope of a subflow PAD does not have yet: what flow.io.json says,
// local when it declares parameters (only local subflows have them), or else the preference.
func subflowScope(declared string, hasParams bool, preferred string) string {
	switch {
	case declared == config.ScopeGlobal || declared == config.ScopeLocal:
		return declared
	case hasParams:
		return config.ScopeLocal
	default:
		return preferred
	}
}

func equalStringSlicesFold(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !strings.EqualFold(strings.TrimSpace(a[i]), strings.TrimSpace(b[i])) {
			return false
		}
	}
	return true
}
