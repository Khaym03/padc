// Package steps orders what has to be applied in PAD Designer for an exported flow.
// The TUI and the desktop app share it so both always agree on what is pending.
package steps

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Khaym03/padc/internal/config"
	"github.com/Khaym03/padc/internal/exporter"
	"github.com/Khaym03/padc/internal/robin"
	"github.com/Khaym03/padc/internal/service"
)

// Kind groups steps in the order they must be applied in PAD Designer.
type Kind int

const (
	KindVariable Kind = iota
	KindSubflow
	KindMain
)

// Label returns the section title for k.
func (k Kind) Label() string {
	switch k {
	case KindVariable:
		return "VARIABLES"
	case KindSubflow:
		return "SUBFLOWS"
	default:
		return "MAIN"
	}
}

// FieldStatus reports how one copyable field compares against what PAD currently has.
type FieldStatus string

const (
	FieldPending FieldStatus = ""
	FieldSynced  FieldStatus = "synced"
	FieldMissing FieldStatus = "missing"
	FieldSwapped FieldStatus = "swapped"
	FieldTypo    FieldStatus = "typo"
)

// Field is one copyable value of a step.
type Field struct {
	Label   string
	Value   string
	Code    bool // Copies the packed Robin unit instead of Value.
	Ref     bool // Reference only: can be selected and copied, but is skipped when advancing.
	Status  FieldStatus
	PADName string
	PADDir  string
}

// Unit joins one exported Robin unit with its sync state and check results.
type Unit struct {
	FlowName     string
	FlowID       string
	FlowDir      string
	UnitName     string
	RelPath      string
	State        service.UnitState
	Hint         string
	Mistake      *service.PasteMistake
	ErrorCount   int
	WarningCount int
	Diagnostics  []robin.Diagnostic
}

// Flow groups the ordered steps of one exported flow with its totals.
type Flow struct {
	FlowName     string
	FlowID       string
	FlowDir      string
	Description  string
	UnitCount    int
	PendingCnt   int
	State        service.UnitState
	ErrorCount   int
	WarningCount int
	Steps        []Step
}

// Step is one thing to apply in PAD Designer: a Main variable, a subflow, or Main itself.
type Step struct {
	Kind         Kind
	FlowName     string
	Name         string
	Direction    string // "Input" or "Output" for variables.
	State        service.UnitState
	Description  string
	Default      string
	Scope        string // config.ScopeGlobal or config.ScopeLocal for subflows.
	PADScope     string
	ScopeChanged bool
	CodeChanged  bool
	ParamIssues  []service.ParamIssue
	Mistake      *service.PasteMistake
	Fields       []Field
	Start        int // First field worth copying for this state.
	Unit         Unit
	HasCode      bool
	Stamp        string // Changes whenever the content to copy changes.
}

// Key uniquely identifies a step across refreshes.
func (s Step) Key() string {
	return strings.ToLower(fmt.Sprintf("%s/%d/%s/%s", s.FlowName, s.Kind, s.Direction, s.Name))
}

// Pending reports whether the step still has to be applied in PAD Designer.
// OUTDATED is excluded: PAD is newer, so pasting would undo work done there.
func (s Step) Pending() bool {
	switch s.State {
	case service.StateNew, service.StateModified, service.StateConflict:
		return true
	default:
		return false
	}
}

// Build joins the status, check, and I/O reports into flows with ordered steps. check and ioRep may be nil.
func Build(status *service.StatusReport, check *service.CheckReport, ioRep *service.FlowIOReport) []Flow {
	if status == nil {
		return nil
	}
	checkByKey := make(map[string]service.CheckUnitReport)
	flowWarns := make(map[string]int)
	if check != nil {
		for _, f := range check.Flows {
			// Match by folder: FlowName may hold the PAD name while status uses the folder name.
			folder := strings.ToLower(f.FlowName)
			if f.Dir != "" {
				folder = strings.ToLower(filepath.Base(f.Dir))
			}
			flowWarns[folder] = len(f.FlowDiagnostics)
			for _, u := range f.Units {
				checkByKey[folder+"/"+strings.ToLower(u.RelPath)] = u
			}
		}
	}

	flows := make([]Flow, 0, len(status.Flows))
	for _, f := range status.Flows {
		contract := findContract(ioRep, f)
		folder := strings.ToLower(f.FlowName)
		flow := Flow{
			FlowName:     f.FlowName,
			FlowID:       f.FlowID,
			FlowDir:      f.Dir,
			Description:  contract.Description,
			UnitCount:    len(f.Units),
			State:        service.StateSynced,
			WarningCount: flowWarns[folder],
		}
		units := make([]Unit, 0, len(f.Units))
		for _, u := range f.Units {
			unit := Unit{
				FlowName: f.FlowName,
				FlowID:   f.FlowID,
				FlowDir:  f.Dir,
				UnitName: u.Name,
				RelPath:  u.RelPath,
				State:    u.State,
				Hint:     u.Hint,
				Mistake:  u.Mistake,
			}
			if cu, ok := checkByKey[folder+"/"+strings.ToLower(u.RelPath)]; ok {
				unit.ErrorCount = cu.ErrorCount
				unit.WarningCount = cu.WarningCount
				unit.Diagnostics = cu.Diagnostics
			}
			flow.ErrorCount += unit.ErrorCount
			flow.WarningCount += unit.WarningCount
			units = append(units, unit)
		}
		flow.Steps = buildSteps(f.FlowName, units, contract)
		for _, s := range flow.Steps {
			if statePriority(s.State) > statePriority(flow.State) {
				flow.State = s.State
			}
			if s.Pending() {
				flow.PendingCnt++
			}
		}
		flows = append(flows, flow)
	}
	return flows
}

func statePriority(s service.UnitState) int {
	switch s {
	case service.StateConflict:
		return 4
	case service.StateModified:
		return 3
	case service.StateOutdated:
		return 2
	case service.StateNew:
		return 1
	default:
		return 0
	}
}

func findContract(rep *service.FlowIOReport, flow service.FlowStatus) service.FlowIOContract {
	if rep != nil {
		for _, c := range rep.Flows {
			if strings.EqualFold(c.FlowName, flow.FlowName) {
				return c
			}
		}
	}
	return service.FlowIOContract{FlowName: flow.FlowName}
}

// buildSteps merges a flow's exported units with its I/O contract, ordered as
// variables, subflows, and Main, since Main can only call subflows that already exist.
func buildSteps(flowName string, units []Unit, contract service.FlowIOContract) []Step {
	var steps []Step
	for _, v := range contract.Inputs {
		steps = append(steps, variableStep(flowName, "Input", v))
	}
	for _, v := range contract.Outputs {
		steps = append(steps, variableStep(flowName, "Output", v))
	}

	var mains []Step
	subflowUnits := make([]Unit, 0, len(units))
	for _, u := range units {
		if strings.EqualFold(u.UnitName, "Main") {
			mains = append(mains, unitStep(KindMain, u, service.IOSubflow{Name: u.UnitName, State: service.StateSynced}))
		} else {
			subflowUnits = append(subflowUnits, u)
		}
	}

	used := make(map[string]bool, len(subflowUnits))
	for _, sf := range contract.Subflows {
		if strings.EqualFold(sf.Name, "Main") {
			continue
		}
		unit, found := findSubflowUnit(subflowUnits, sf)
		if !found {
			steps = append(steps, newSubflowStep(flowName, sf))
			continue
		}
		if used[unit.RelPath] {
			continue
		}
		used[unit.RelPath] = true
		steps = append(steps, unitStep(KindSubflow, unit, sf))
	}
	for _, u := range subflowUnits {
		if !used[u.RelPath] {
			steps = append(steps, unitStep(KindSubflow, u, service.IOSubflow{Name: u.UnitName, State: service.StateSynced}))
		}
	}

	steps = append(steps, mains...)
	for i := range steps {
		steps[i].Stamp = steps[i].contentStamp()
	}
	return steps
}

func findSubflowUnit(units []Unit, sf service.IOSubflow) (Unit, bool) {
	for _, u := range units {
		if sf.File != "" && strings.EqualFold(u.RelPath, sf.File) {
			return u, true
		}
	}
	for _, u := range units {
		if strings.EqualFold(u.UnitName, sf.Name) {
			return u, true
		}
	}
	return Unit{}, false
}

func variableStep(flowName, direction string, v service.IOVariable) Step {
	required := "Required"
	if v.Optional {
		required = "Optional"
	}
	s := Step{
		Kind:        KindVariable,
		FlowName:    flowName,
		Name:        v.Name,
		Direction:   direction,
		State:       v.State,
		Description: v.Description,
		Default:     v.DefaultValue,
	}
	s.addField("Name", v.Name, false)
	s.addField("External Name", v.ExternalName, false)
	// Type and optionality are picked from controls in PAD, not pasted.
	s.addField("Data Type", v.DataType, true)
	s.addField("Optional", required, true)
	s.addField("Default Value", v.DefaultValue, false)
	s.addField("Description", v.Description, false)
	if v.State == service.StateModified {
		s.Start = s.NextField(0) // The variable already exists, so its name is not needed.
	}
	return s
}

func newSubflowStep(flowName string, sf service.IOSubflow) Step {
	s := Step{
		Kind:        KindSubflow,
		FlowName:    flowName,
		Name:        sf.Name,
		State:       sf.State,
		Scope:       sf.Scope,
		PADScope:    sf.PADScope,
		ParamIssues: sf.ParamIssues,
		Description: sf.Description,
	}
	s.ScopeChanged = sf.PADScope != "" && s.Scope != "" && !strings.EqualFold(sf.PADScope, s.Scope)

	s.addField("Name", sf.Name, false)
	switch sf.Scope {
	case config.ScopeGlobal:
		s.addField("Scope", "Global", true)
	case config.ScopeLocal:
		s.addField("Scope", "Local", true)
	}
	if sf.Scope != config.ScopeGlobal { // Global subflows have no parameters of their own.
		for _, p := range sf.InputParams {
			s.addField("Input", p, false)
		}
		for _, p := range sf.OutputParams {
			s.addField("Output", p, false)
		}
	}
	s.addField("Description", sf.Description, true)
	s.addField("File", sf.File, true)
	s.addField("Signature", sf.Signature, true)

	if sf.PADScope != "" {
		compareParams := s.Scope == config.ScopeLocal && sf.PADScope == config.ScopeLocal
		for i := range s.Fields {
			f := &s.Fields[i]
			switch f.Label {
			case "Name":
				f.Status = FieldSynced
			case "Scope":
				if !s.ScopeChanged {
					f.Status = FieldSynced
				}
			case "Input", "Output":
				if !compareParams {
					continue
				}
				dir := strings.ToLower(f.Label)
				if iss, ok := findParamIssue(sf.ParamIssues, dir, f.Value); ok {
					switch iss.Kind {
					case "swapped":
						f.Status = FieldSwapped
						f.PADName = iss.PADName
						f.PADDir = iss.PADDir
					case "typo":
						f.Status = FieldTypo
						f.PADName = iss.PADName
					case "missing":
						f.Status = FieldMissing
					}
					continue
				}
				padList := sf.PADInputParams
				if dir == "output" {
					padList = sf.PADOutputParams
				}
				if containsFold(padList, f.Value) {
					f.Status = FieldSynced
				}
			}
		}
	}
	return s
}

func findParamIssue(issues []service.ParamIssue, dir, name string) (service.ParamIssue, bool) {
	want := strings.ToLower(strings.TrimSpace(name))
	for _, iss := range issues {
		if iss.Kind == "extra" {
			continue
		}
		if strings.EqualFold(iss.Direction, dir) && strings.ToLower(strings.TrimSpace(iss.Name)) == want {
			return iss, true
		}
	}
	return service.ParamIssue{}, false
}

func containsFold(list []string, target string) bool {
	want := strings.ToLower(strings.TrimSpace(target))
	for _, item := range list {
		if strings.ToLower(strings.TrimSpace(item)) == want {
			return true
		}
	}
	return false
}

func unitStep(kind Kind, unit Unit, sf service.IOSubflow) Step {
	s := newSubflowStep(unit.FlowName, sf)
	s.Kind = kind
	s.Unit = unit
	s.HasCode = true
	s.State = unit.State
	s.Mistake = unit.Mistake
	s.CodeChanged = unit.State != service.StateSynced
	paramsChanged := sf.State == service.StateModified
	if s.State == service.StateSynced && paramsChanged {
		s.State = service.StateModified
	}
	if kind == KindMain {
		s.Scope = ""
		s.PADScope = ""
		s.ScopeChanged = false
		s.ParamIssues = nil
		s.Fields = nil // Main always exists; only its code is pasted.
	}
	codeField := Field{Label: "Code", Code: true}
	if kind == KindSubflow && sf.PADScope != "" && !s.CodeChanged {
		codeField.Status = FieldSynced
	}
	s.Fields = append(s.Fields, codeField)

	switch {
	case s.State == service.StateNew:
		s.Start = 0
	case paramsChanged:
		if next := s.NextField(0); next != 0 {
			s.Start = next
		} else {
			s.Start = len(s.Fields) - 1
		}
	default:
		s.Start = len(s.Fields) - 1
	}
	return s
}

func (s *Step) addField(label, value string, ref bool) {
	if strings.TrimSpace(value) != "" {
		s.Fields = append(s.Fields, Field{Label: label, Value: value, Ref: ref})
	}
}

// NextField returns the next non-reference, non-synced field after i, or i when there is none.
func (s Step) NextField(i int) int {
	for n := i + 1; n < len(s.Fields); n++ {
		if !s.Fields[n].Ref && s.Fields[n].Status != FieldSynced {
			return n
		}
	}
	return i
}

// contentStamp hashes everything the step copies, so regenerating the code changes the stamp
// while saving the same content again does not.
func (s Step) contentStamp() string {
	var b strings.Builder
	for _, f := range s.Fields {
		fmt.Fprintf(&b, "%s=%s\n", f.Label, f.Value)
	}
	if s.HasCode {
		if raw, err := os.ReadFile(filepath.Join(s.Unit.FlowDir, filepath.FromSlash(s.Unit.RelPath))); err == nil {
			b.WriteString(exporter.HashContent(raw))
		}
	}
	return exporter.HashContent([]byte(b.String()))
}
