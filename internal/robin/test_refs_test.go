package robin

import (
	"testing"
)

func TestExtractTestSubflowCalls(t *testing.T) {
	script := `@@ConnectionString: ''
@@flowname: 'D365 - Pedidos - v3.1.0'
@@subflowname: 'SF_02b_ParseBoolOverride'
External.RunTestSubflow FlowId: '9f7d2a91-b7b6-47f8-a832-e27673ec19eb' SubFlowName: 'SF_02b_ParseBoolOverride' ResultScope=> ResultScope @RawVal: $'''TRUE''' @BoolVal=> BoolVal @ParseErr=> ParseErr
Testing.Assert ValueToAssert: BoolVal = True ErrorMessage: $'''expected True'''
@@flowname: 'D365 - Pedidos - v3.1.0'
External.RunTestFlow FlowId: '9f7d2a91-b7b6-47f8-a832-e27673ec19eb' ResultScope=> Scope2 @InConfigPath: $'''C:\cfg.json'''
`
	calls := ExtractTestSubflowCalls(script)
	if len(calls) != 2 {
		t.Fatalf("got %d calls, want 2: %+v", len(calls), calls)
	}
	if calls[0].ActionID != "External.RunTestSubflow" ||
		calls[0].FlowID != "9f7d2a91-b7b6-47f8-a832-e27673ec19eb" ||
		calls[0].FlowName != "D365 - Pedidos - v3.1.0" ||
		calls[0].SubFlowName != "SF_02b_ParseBoolOverride" {
		t.Fatalf("unexpected call[0]: %+v", calls[0])
	}
	if calls[1].ActionID != "External.RunTestFlow" ||
		calls[1].FlowID != "9f7d2a91-b7b6-47f8-a832-e27673ec19eb" ||
		calls[1].FlowName != "D365 - Pedidos - v3.1.0" {
		t.Fatalf("unexpected call[1]: %+v", calls[1])
	}
	if !IsTestScript(script) {
		t.Fatalf("expected IsTestScript(script) == true")
	}
	if IsTestScript("SET X TO 1\nCALL Foo") {
		t.Fatalf("expected normal script to return false for IsTestScript")
	}
	if !IsTestScript("Testing.Assert ValueToAssert: True ErrorMessage: $'''ok'''") {
		t.Fatalf("expected Testing.Assert script to return true for IsTestScript")
	}
}

type stubCatalog map[string]ActionSpec

func (c stubCatalog) LookupAction(id string) (ActionSpec, bool) {
	for _, v := range c {
		if v.ActionID == id {
			return v, true
		}
	}
	return ActionSpec{}, false
}

func (c stubCatalog) HasModule(module string) bool {
	for _, v := range c {
		if v.Module == module {
			return true
		}
	}
	return false
}

func (c stubCatalog) SuggestActionIDs(string, int) []string { return nil }

func TestCheckUnitAllowsTestSubflowAndAnnotations(t *testing.T) {
	code := `@@flowname: 'D365 - Pedidos - v3.1.0'
@@subflowname: 'SF_02b_ParseBoolOverride'
External.RunTestSubflow FlowId: '9f7d2a91-b7b6-47f8-a832-e27673ec19eb' SubFlowName: 'SF_02b_ParseBoolOverride' ResultScope=> ResultScope @RawVal: $'''TRUE''' @FlagName: $'''InUploadBCOverride''' @DefaultBool: False @BoolVal=> BoolVal @ParseErr=> ParseErr
Testing.Assert ValueToAssert: BoolVal = True ErrorMessage: $'''Se esperaba BoolVal=True (obtenido: %BoolVal%)'''
Testing.Assert ValueToAssert: IsEmpty(ParseErr) ErrorMessage: $'''No se esperaba error (obtenido: %ParseErr%)'''
`
	cat := stubCatalog{
		"testing.assert": {
			ActionID: "Testing.Assert",
			Module:   "Testing",
			InputParams: []InputParamSpec{
				{Name: "ValueToAssert", Type: "Boolean"},
				{Name: "ErrorMessage", Type: "String"},
			},
		},
	}

	for _, allowCloud := range []bool{false, true} {
		res := CheckUnit(code, cat, CheckOptions{
			File:                 "TC_ParseBoolOverride.robin",
			Unit:                 "TC_ParseBoolOverride",
			AllowCloudConnectors: allowCloud,
		})
		if res.ErrorCount != 0 {
			t.Fatalf("allowCloud=%v: expected 0 errors, got %d: %+v", allowCloud, res.ErrorCount, res.Diagnostics)
		}
	}

	// Verify ParseAction captures both @-prefixed inputs and outputs.
	pa := ParseAction("External.RunTestSubflow FlowId: 'abc' SubFlowName: 'Sub' ResultScope=> ResultScope @RawVal: $'''TRUE''' @BoolVal=> BoolVal @ParseErr=> ParseErr")
	if len(pa.Outputs) != 3 {
		t.Fatalf("got %d outputs, want 3: %+v", len(pa.Outputs), pa.Outputs)
	}
	if pa.Outputs[1].Name != "BoolVal" || pa.Outputs[1].Var != "BoolVal" {
		t.Fatalf("unexpected output[1]: %+v", pa.Outputs[1])
	}
	if len(pa.Args) != 3 {
		t.Fatalf("got %d args, want 3: %+v", len(pa.Args), pa.Args)
	}
	if pa.Args[2].Name != "RawVal" {
		t.Fatalf("unexpected arg[2]: %+v", pa.Args[2])
	}
}
