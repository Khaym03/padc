package service

import (
	"testing"

	"github.com/Khaym03/padc/internal/config"
)

const scopeScript = "CALL Save\nCALL Load\nFUNCTION Save GLOBAL\n    SET A TO 1\nEND FUNCTION\nFUNCTION Load Path, OUTPUT Rows\n    SET Rows TO Path\nEND FUNCTION\n"

func (f *syncFixture) subflow(name string) IOSubflow {
	f.t.Helper()
	rep, err := f.svc.FlowIO(FlowIORequest{})
	if err != nil {
		f.t.Fatal(err)
	}
	for _, sf := range rep.Flows[0].Subflows {
		if sf.Name == name {
			return sf
		}
	}
	f.t.Fatalf("subflow %q not found", name)
	return IOSubflow{}
}

func (f *syncFixture) scopeWarnings() []string {
	f.t.Helper()
	rep, err := f.svc.Check(CheckRequest{})
	if err != nil {
		f.t.Fatal(err)
	}
	var units []string
	for _, d := range rep.Flows[0].FlowDiagnostics {
		if d.Rule == "local-subflow" {
			units = append(units, d.Unit)
		}
	}
	return units
}

func TestSubflowScopeResolution(t *testing.T) {
	f := newSyncFixture(t, scopeScript)
	f.edit(FlowIOFileName, `{"subflows": [
		{"name": "Save"},
		{"name": "Fresh"},
		{"name": "FreshParams", "inputs": ["Row"]},
		{"name": "FreshLocal", "scope": "local"},
		{"name": "Load", "scope": "global"}
	]}`)

	for _, tc := range []struct {
		name, scope string
		state       UnitState
	}{
		{"Save", config.ScopeGlobal, StateSynced},
		{"Fresh", config.ScopeGlobal, StateNew},
		{"FreshParams", config.ScopeLocal, StateNew},
		{"FreshLocal", config.ScopeLocal, StateNew},
		{"Load", config.ScopeGlobal, StateModified}, // Local in PAD, but global was asked for.
	} {
		if sf := f.subflow(tc.name); sf.Scope != tc.scope || sf.State != tc.state {
			t.Errorf("%s: scope=%s state=%s, want %s %s", tc.name, sf.Scope, sf.State, tc.scope, tc.state)
		}
	}

	f.svc.opts.SubflowScope = config.ScopeLocal
	if sf := f.subflow("Fresh"); sf.Scope != config.ScopeLocal {
		t.Errorf("with a local preference, Fresh is %s", sf.Scope)
	}
}

func TestLocalSubflowIsSuggestedNotForced(t *testing.T) {
	f := newSyncFixture(t, scopeScript)
	if got := f.scopeWarnings(); len(got) != 1 || got[0] != "Load" {
		t.Fatalf("warnings = %v, want [Load]", got)
	}

	f.edit(FlowIOFileName, `{"subflows": [{"name": "Load", "scope": "local"}]}`)
	if got := f.scopeWarnings(); len(got) != 0 {
		t.Errorf("an explicit choice still warns: %v", got)
	}

	f.edit(FlowIOFileName, `{}`)
	f.svc.opts.SubflowScope = config.ScopeLocal
	if got := f.scopeWarnings(); len(got) != 0 {
		t.Errorf("a local preference still warns: %v", got)
	}
}
