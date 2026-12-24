package views

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Khaym03/padc/internal/service"
)

// StepKind groups steps in the order they must be applied in PAD Designer.
type StepKind int

const (
	StepVariable StepKind = iota
	StepSubflow
	StepMain
)

// Label returns the section title for k.
func (k StepKind) Label() string {
	switch k {
	case StepVariable:
		return "VARIABLES"
	case StepSubflow:
		return "SUBFLOWS"
	default:
		return "MAIN"
	}
}

// StepField is one copyable value of a step.
type StepField struct {
	Label string
	Value string
	Code  bool // Copies the packed Robin unit instead of Value.
	Ref   bool // Reference only: can be selected and copied, but is skipped when advancing.
}

// Step is one thing to apply in PAD Designer: a Main variable, a subflow, or Main itself.
type Step struct {
	Kind        StepKind
	FlowName    string
	Name        string
	Direction   string // "Input" or "Output" for variables.
	State       service.UnitState
	Description string
	Default     string
	Fields      []StepField
	Start       int // First field worth copying for this state.
	Unit        FlowRow
	HasCode     bool
	stamp       string // Changes whenever the content to copy changes.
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

// buildSteps merges a flow's exported units with its I/O contract, ordered as
// variables, subflows, and Main, since Main can only call subflows that already exist.
func buildSteps(flowName string, units []FlowRow, contract service.FlowIOContract) []Step {
	var steps []Step
	for _, v := range contract.Inputs {
		steps = append(steps, variableStep(flowName, "Input", v))
	}
	for _, v := range contract.Outputs {
		steps = append(steps, variableStep(flowName, "Output", v))
	}

	var mains []Step
	subflowUnits := make([]FlowRow, 0, len(units))
	for _, u := range units {
		if strings.EqualFold(u.UnitName, "Main") {
			mains = append(mains, unitStep(StepMain, u, service.IOSubflow{Name: u.UnitName, State: service.StateSynced}))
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
		steps = append(steps, unitStep(StepSubflow, unit, sf))
	}
	for _, u := range subflowUnits {
		if !used[u.RelPath] {
			steps = append(steps, unitStep(StepSubflow, u, service.IOSubflow{Name: u.UnitName, State: service.StateSynced}))
		}
	}

	steps = append(steps, mains...)
	for i := range steps {
		steps[i].stamp = steps[i].contentStamp()
	}
	return steps
}

func findSubflowUnit(units []FlowRow, sf service.IOSubflow) (FlowRow, bool) {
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
	return FlowRow{}, false
}

func variableStep(flowName, direction string, v service.IOVariable) Step {
	required := "Required"
	if v.Optional {
		required = "Optional"
	}
	s := Step{
		Kind:        StepVariable,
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
		s.Start = s.nextField(0) // The variable already exists, so its name is not needed.
	}
	return s
}

func newSubflowStep(flowName string, sf service.IOSubflow) Step {
	s := Step{
		Kind:        StepSubflow,
		FlowName:    flowName,
		Name:        sf.Name,
		State:       sf.State,
		Description: sf.Description,
	}
	s.addField("Name", sf.Name, false)
	for _, p := range sf.InputParams {
		s.addField("Input", p, false)
	}
	for _, p := range sf.OutputParams {
		s.addField("Output", p, false)
	}
	s.addField("Description", sf.Description, true)
	s.addField("File", sf.File, true)
	s.addField("Signature", sf.Signature, true)
	return s
}

func unitStep(kind StepKind, unit FlowRow, sf service.IOSubflow) Step {
	s := newSubflowStep(unit.FlowName, sf)
	s.Kind = kind
	s.Unit = unit
	s.HasCode = true
	s.State = unit.State
	paramsChanged := sf.State == service.StateModified
	if s.State == service.StateSynced && paramsChanged {
		s.State = service.StateModified
	}
	if kind == StepMain {
		s.Fields = nil // Main always exists; only its code is pasted.
	}
	s.Fields = append(s.Fields, StepField{Label: "Code", Code: true})

	switch {
	case s.State == service.StateNew:
		s.Start = 0
	case paramsChanged:
		s.Start = s.nextField(0)
	default:
		s.Start = len(s.Fields) - 1
	}
	return s
}

func (s *Step) addField(label, value string, ref bool) {
	if strings.TrimSpace(value) != "" {
		s.Fields = append(s.Fields, StepField{Label: label, Value: value, Ref: ref})
	}
}

// nextField returns the next non-reference field after i, or i when there is none.
func (s Step) nextField(i int) int {
	for n := i + 1; n < len(s.Fields); n++ {
		if !s.Fields[n].Ref {
			return n
		}
	}
	return i
}

func (s Step) contentStamp() string {
	var b strings.Builder
	for _, f := range s.Fields {
		fmt.Fprintf(&b, "%s=%s\n", f.Label, f.Value)
	}
	if s.HasCode {
		if info, err := os.Stat(filepath.Join(s.Unit.FlowDir, filepath.FromSlash(s.Unit.RelPath))); err == nil {
			fmt.Fprintf(&b, "%d/%d", info.Size(), info.ModTime().UnixNano())
		}
	}
	return b.String()
}
