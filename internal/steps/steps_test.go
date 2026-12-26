package steps

import (
	"slices"
	"testing"

	"github.com/Khaym03/padc/internal/service"
)

func stepNames(steps []Step) []string {
	names := make([]string, len(steps))
	for i, s := range steps {
		names[i] = s.Name
	}
	return names
}

func TestBuildStepsOrdersAndMergesSources(t *testing.T) {
	units := []Unit{
		{FlowName: "Orders", UnitName: "Main", RelPath: "Main.robin", State: service.StateModified},
		{FlowName: "Orders", UnitName: "Load_Cfg", RelPath: "subflows/Load_Cfg.robin", State: service.StateSynced},
		{FlowName: "Orders", UnitName: "Save", RelPath: "subflows/Save.robin", State: service.StateNew},
		{FlowName: "Orders", UnitName: "Loose", RelPath: "subflows/Loose.robin", State: service.StateOutdated},
	}
	contract := service.FlowIOContract{
		Inputs:  []service.IOVariable{{Name: "InPath", ExternalName: "InPath", DataType: "Text", State: service.StateNew}},
		Outputs: []service.IOVariable{{Name: "OutOk", ExternalName: "OutOk", Description: "Result", State: service.StateModified}},
		Subflows: []service.IOSubflow{
			// Matched by file even though the folder name was sanitized.
			{Name: "Load Cfg", File: "subflows/Load_Cfg.robin", InputParams: []string{"Path"}, State: service.StateModified},
			{Name: "Save", InputParams: []string{"Row"}, State: service.StateNew},
			{Name: "Planned", State: service.StateNew},
			{Name: "Load_Cfg", File: "subflows/Load_Cfg.robin", State: service.StateNew},
		},
	}
	steps := buildSteps("Orders", units, contract)

	want := []string{"InPath", "OutOk", "Load Cfg", "Save", "Planned", "Loose", "Main"}
	if got := stepNames(steps); !slices.Equal(got, want) {
		t.Fatalf("step order = %v, want %v", got, want)
	}

	for _, tc := range []struct {
		name      string
		state     service.UnitState
		start     string
		pending   bool
		hasCode   bool
		lastLabel string
	}{
		{"InPath", service.StateNew, "Name", true, false, "Optional"},
		{"OutOk", service.StateModified, "External Name", true, false, "Description"},
		{"Load Cfg", service.StateModified, "Input", true, true, "Code"}, // Only its parameters changed.
		{"Save", service.StateNew, "Name", true, true, "Code"},
		{"Planned", service.StateNew, "Name", true, false, "Name"},
		{"Loose", service.StateOutdated, "Code", false, true, "Code"},
		{"Main", service.StateModified, "Code", true, true, "Code"},
	} {
		s := steps[slices.Index(want, tc.name)]
		if s.State != tc.state || s.Pending() != tc.pending || s.HasCode != tc.hasCode {
			t.Errorf("%s: state=%s pending=%v hasCode=%v", tc.name, s.State, s.Pending(), s.HasCode)
		}
		if got := s.Fields[s.Start].Label; got != tc.start {
			t.Errorf("%s: starts at %q, want %q", tc.name, got, tc.start)
		}
		if got := s.Fields[len(s.Fields)-1].Label; got != tc.lastLabel {
			t.Errorf("%s: last field %q, want %q", tc.name, got, tc.lastLabel)
		}
	}
}

func TestStepAdvanceSkipsReferenceFields(t *testing.T) {
	s := variableStep("Orders", "Input", service.IOVariable{
		Name: "InPath", ExternalName: "Path", DataType: "Text", DefaultValue: "c:/x", State: service.StateNew,
	})
	var visited []string
	for i := s.Start; ; {
		visited = append(visited, s.Fields[i].Label)
		next := s.NextField(i)
		if next == i {
			break
		}
		i = next
	}
	if want := []string{"Name", "External Name", "Default Value"}; !slices.Equal(visited, want) {
		t.Fatalf("visited %v, want %v", visited, want)
	}
}

func TestSubflowScopeDecidesParameterFields(t *testing.T) {
	labels := func(scope string) []string {
		s := newSubflowStep("Orders", service.IOSubflow{Name: "Save", Scope: scope, InputParams: []string{"Row"}, State: service.StateNew})
		var out []string
		for _, f := range s.Fields {
			out = append(out, f.Label)
		}
		return out
	}
	if got, want := labels("global"), []string{"Name", "Scope"}; !slices.Equal(got, want) {
		t.Errorf("global fields = %v, want %v", got, want)
	}
	if got, want := labels("local"), []string{"Name", "Scope", "Input"}; !slices.Equal(got, want) {
		t.Errorf("local fields = %v, want %v", got, want)
	}
}
