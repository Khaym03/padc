package service

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestFlowIOMetaOnlyAndUnexportedSubflow(t *testing.T) {
	flowsDir := t.TempDir()
	fd := filepath.Join(flowsDir, "MetaOnly")
	if err := os.MkdirAll(filepath.Join(fd, "subflows"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fd, "Main.robin"), []byte("SET X TO 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fd, "subflows", "SF_Existing.robin"), []byte("SET Y TO 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fd, "subflows", "SF_NewLocal.robin"), []byte("SET Z TO 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	meta := `{
  "flow_id": "id-1",
  "flow_name": "MetaOnly",
  "arguments": [
    {"name": "InPath", "friendly_name": "InPath", "description": "Config path", "direction": "Input", "data_type": "Text", "is_optional": false},
    {"name": "OutCount", "friendly_name": "OutCount", "description": "Total", "direction": "Output", "data_type": "Number", "is_optional": false}
  ],
  "subflows": [
    {"name": "SF_Existing", "file": "subflows/SF_Existing.robin", "signature": "FUNCTION SF_Existing", "line_count": 1}
  ]
}`
	if err := os.WriteFile(filepath.Join(fd, "flow.meta.json"), []byte(meta), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := New(Options{FlowsDir: flowsDir})
	rep, err := svc.FlowIO(FlowIORequest{Flow: "MetaOnly", OutDir: flowsDir})
	if err != nil {
		t.Fatalf("FlowIO error: %v", err)
	}
	if len(rep.Flows) != 1 {
		t.Fatalf("expected 1 flow, got %d", len(rep.Flows))
	}
	f := rep.Flows[0]
	if f.HasManifest {
		t.Fatal("expected HasManifest=false")
	}
	if len(f.Inputs) != 1 || f.Inputs[0].State != StateSynced || f.Inputs[0].Source != "flow.meta.json" {
		t.Fatalf("unexpected inputs: %+v", f.Inputs)
	}
	if len(f.Outputs) != 1 || f.Outputs[0].DataType != "Number" {
		t.Fatalf("unexpected outputs: %+v", f.Outputs)
	}
	if len(f.Subflows) != 2 {
		t.Fatalf("expected 2 subflows, got %+v", f.Subflows)
	}
	if f.Subflows[0].Name != "SF_Existing" || f.Subflows[0].State != StateSynced {
		t.Fatalf("expected SF_Existing SYNCED, got %+v", f.Subflows[0])
	}
	if f.Subflows[1].Name != "SF_NewLocal" || f.Subflows[1].State != StateNew {
		t.Fatalf("expected SF_NewLocal NEW, got %+v", f.Subflows[1])
	}
}

func TestFlowIOManifestOnlyDay0(t *testing.T) {
	flowsDir := t.TempDir()
	fd := filepath.Join(flowsDir, "DayZero")
	if err := os.MkdirAll(fd, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fd, "Main.robin"), []byte("SET X TO 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ioJSON := `{
  "description": "Flow nuevo generado por IA",
  "inputs": [
    {"name": "InEnv", "data_type": "Text", "optional": true, "default_value": "TEST", "description": "Ambiente destino"}
  ],
  "outputs": [
    {"name": "OutOk", "data_type": "Boolean", "optional": false, "description": "Indica exito"}
  ],
  "subflows": [
    {"name": "SF_Init", "description": "Inicializa estado"}
  ]
}`
	if err := os.WriteFile(filepath.Join(fd, FlowIOFileName), []byte(ioJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := New(Options{FlowsDir: flowsDir})
	rep, err := svc.FlowIO(FlowIORequest{OutDir: flowsDir})
	if err != nil {
		t.Fatalf("FlowIO error: %v", err)
	}
	f := rep.Flows[0]
	if !f.HasManifest || f.Description != "Flow nuevo generado por IA" {
		t.Fatalf("unexpected manifest meta: %+v", f)
	}
	if len(f.Inputs) != 1 || f.Inputs[0].State != StateNew || f.Inputs[0].DefaultValue != "TEST" || !f.Inputs[0].Optional {
		t.Fatalf("unexpected input: %+v", f.Inputs)
	}
	if len(f.Outputs) != 1 || f.Outputs[0].State != StateNew {
		t.Fatalf("unexpected output: %+v", f.Outputs)
	}
	if len(f.Subflows) != 1 || f.Subflows[0].State != StateNew || f.Subflows[0].Description != "Inicializa estado" {
		t.Fatalf("unexpected subflow: %+v", f.Subflows)
	}
}

func TestFlowIOHybridMergeStates(t *testing.T) {
	flowsDir := t.TempDir()
	fd := filepath.Join(flowsDir, "Hybrid")
	if err := os.MkdirAll(fd, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fd, "Main.robin"), []byte("SET X TO 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	meta := `{
  "flow_id": "id-h",
  "flow_name": "Hybrid",
  "arguments": [
    {"name": "InSynced", "friendly_name": "InSynced", "description": "Same desc", "direction": "Input", "data_type": "Text", "is_optional": false},
    {"name": "InChanged", "friendly_name": "InChanged", "description": "Old desc", "direction": "Input", "data_type": "Text", "is_optional": false},
    {"name": "InMetaOnly", "friendly_name": "InMetaOnly", "description": "Only in PAD", "direction": "Input", "data_type": "Text", "is_optional": true}
  ],
  "subflows": [
    {"name": "SF_Run", "file": "subflows/SF_Run.robin", "signature": "FUNCTION SF_Run"}
  ]
}`
	if err := os.WriteFile(filepath.Join(fd, "flow.meta.json"), []byte(meta), 0o644); err != nil {
		t.Fatal(err)
	}
	ioJSON := `{
  "inputs": [
    {"name": "InSynced", "data_type": "text", "optional": false, "description": "Same desc"},
    {"name": "InChanged", "data_type": "Text", "optional": true, "description": "New desc"},
    {"name": "InBrandNew", "data_type": "Number", "optional": false, "description": "Added by AI"}
  ],
  "subflows": [
    {"name": "SF_Run", "description": "Ejecuta proceso principal"},
    {"name": "SF_Notify", "description": "Envia correo"}
  ]
}`
	if err := os.WriteFile(filepath.Join(fd, FlowIOFileName), []byte(ioJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := New(Options{FlowsDir: flowsDir})
	rep, err := svc.FlowIO(FlowIORequest{Flow: "Hybrid", OutDir: flowsDir})
	if err != nil {
		t.Fatalf("FlowIO error: %v", err)
	}
	f := rep.Flows[0]
	if len(f.Inputs) != 4 {
		t.Fatalf("expected 4 inputs, got %+v", f.Inputs)
	}
	if f.Inputs[0].State != StateSynced {
		t.Fatalf("InSynced should be SYNCED, got %+v", f.Inputs[0])
	}
	if f.Inputs[1].State != StateModified || f.Inputs[1].Description != "New desc" || !f.Inputs[1].Optional {
		t.Fatalf("InChanged should be MODIFIED with AI overrides, got %+v", f.Inputs[1])
	}
	if f.Inputs[2].State != StateNew || f.Inputs[2].Source != FlowIOFileName {
		t.Fatalf("InBrandNew should be NEW, got %+v", f.Inputs[2])
	}
	if f.Inputs[3].Name != "InMetaOnly" || f.Inputs[3].State != StateSynced {
		t.Fatalf("InMetaOnly should remain SYNCED, got %+v", f.Inputs[3])
	}
	if len(f.Subflows) != 2 {
		t.Fatalf("expected 2 subflows, got %+v", f.Subflows)
	}
	if f.Subflows[0].State != StateSynced || f.Subflows[0].Description != "Ejecuta proceso principal" || f.Subflows[0].Signature != "FUNCTION SF_Run" {
		t.Fatalf("SF_Run merge mismatch: %+v", f.Subflows[0])
	}
	if f.Subflows[1].State != StateNew || f.Subflows[1].Name != "SF_Notify" {
		t.Fatalf("SF_Notify should be NEW: %+v", f.Subflows[1])
	}
}

func TestFlowIOBackfillDefaultsFromFullRobinAndSubflowParams(t *testing.T) {
	flowsDir := t.TempDir()
	fd := filepath.Join(flowsDir, "Legacy")
	if err := os.MkdirAll(fd, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fd, "Main.robin"), []byte("SET X TO 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fullRobin := `@INPUT InTargetItemIds : { 'Description': 'IDs', 'FriendlyName': 'InTargetItemIds', 'Type': 'String', 'IsOptional': True, 'DefaultValue': '[]' }
@INPUT InPreclaimed : { 'Description': 'Flag', 'FriendlyName': 'InPreclaimed', 'Type': 'String', 'IsOptional': True, 'DefaultValue': 'false' }
SET X TO 1
`
	if err := os.WriteFile(filepath.Join(fd, "full.robin"), []byte(fullRobin), 0o644); err != nil {
		t.Fatal(err)
	}
	meta := `{
  "flow_id": "id-l",
  "flow_name": "Legacy",
  "arguments": [
    {"name": "InTargetItemIds", "friendly_name": "InTargetItemIds", "description": "IDs", "direction": "Input", "data_type": "Text", "is_optional": true, "has_default_value": true},
    {"name": "InPreclaimed", "friendly_name": "InPreclaimed", "description": "Flag", "direction": "Input", "data_type": "Text", "is_optional": true, "has_default_value": true}
  ],
  "subflows": [
    {"name": "SF_A", "file": "subflows/SF_A.robin", "signature": "FUNCTION SF_A Arg1, OUTPUT Out1", "input_params": ["Arg1"], "output_params": ["Out1"]}
  ]
}`
	if err := os.WriteFile(filepath.Join(fd, "flow.meta.json"), []byte(meta), 0o644); err != nil {
		t.Fatal(err)
	}
	ioJSON := `{
  "subflows": [
    {"name": "SF_A", "description": "Subflow modificado", "inputs": ["Arg1", "Arg2"], "outputs": ["Out1"]}
  ]
}`
	if err := os.WriteFile(filepath.Join(fd, FlowIOFileName), []byte(ioJSON), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := New(Options{FlowsDir: flowsDir})
	rep, err := svc.FlowIO(FlowIORequest{Flow: "Legacy", OutDir: flowsDir})
	if err != nil {
		t.Fatalf("FlowIO error: %v", err)
	}
	f := rep.Flows[0]
	if f.Inputs[0].DefaultValue != "[]" || f.Inputs[1].DefaultValue != "false" {
		t.Fatalf("expected backfilled defaults '[]' and 'false', got %+v", f.Inputs)
	}
	if len(f.Subflows) != 1 || f.Subflows[0].State != StateModified || len(f.Subflows[0].InputParams) != 2 || len(f.Subflows[0].OutputParams) != 1 {
		t.Fatalf("expected SF_A MODIFIED with merged params, got %+v", f.Subflows)
	}
}

func TestDiffSubflowParamsAndFlowIO(t *testing.T) {
	t.Run("swapped output put in inputs", func(t *testing.T) {
		issues := diffSubflowParams([]string{"ConfigPath"}, []string{"Cfg"}, []string{"ConfigPath", "Cfg"}, nil)
		want := []ParamIssue{{Kind: "swapped", Direction: "output", Name: "Cfg", PADName: "Cfg", PADDir: "input"}}
		if !slices.Equal(issues, want) {
			t.Fatalf("got %+v, want %+v", issues, want)
		}
	})

	t.Run("typo missing and extra", func(t *testing.T) {
		issues := diffSubflowParams(
			[]string{"ConfigPath", "Env"},
			[]string{"OutErr"},
			[]string{"ConfgPath", "Legacy"},
			[]string{"OutErr"},
		)
		want := []ParamIssue{
			{Kind: "typo", Direction: "input", Name: "ConfigPath", PADName: "ConfgPath"},
			{Kind: "missing", Direction: "input", Name: "Env"},
			{Kind: "extra", Direction: "input", Name: "Legacy", PADName: "Legacy", PADDir: "input"},
		}
		if !slices.Equal(issues, want) {
			t.Fatalf("got %+v, want %+v", issues, want)
		}
	})

	t.Run("swapped with typo", func(t *testing.T) {
		issues := diffSubflowParams(nil, []string{"ResultObj"}, []string{"ResltObj"}, nil)
		want := []ParamIssue{{Kind: "swapped", Direction: "output", Name: "ResultObj", PADName: "ResltObj", PADDir: "input"}}
		if !slices.Equal(issues, want) {
			t.Fatalf("got %+v, want %+v", issues, want)
		}
	})

	t.Run("reordered identical params stay synced", func(t *testing.T) {
		flowsDir := t.TempDir()
		fd := filepath.Join(flowsDir, "OrderTest")
		if err := os.MkdirAll(fd, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(fd, "Main.robin"), []byte("SET X TO 1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		meta := `{
  "flow_id": "id-o",
  "flow_name": "OrderTest",
  "subflows": [
    {"name": "SF_Work", "file": "subflows/SF_Work.robin", "input_params": ["B", "A"], "output_params": ["Y", "X"]},
    {"name": "SF_OutOnly", "file": "subflows/SF_OutOnly.robin", "input_params": ["Cfg"], "output_params": []}
  ]
}`
		if err := os.WriteFile(filepath.Join(fd, "flow.meta.json"), []byte(meta), 0o644); err != nil {
			t.Fatal(err)
		}
		ioJSON := `{
  "subflows": [
    {"name": "SF_Work", "inputs": ["A", "b"], "outputs": ["X", "Y"]},
    {"name": "SF_OutOnly", "outputs": ["Cfg"]}
  ]
}`
		if err := os.WriteFile(filepath.Join(fd, FlowIOFileName), []byte(ioJSON), 0o644); err != nil {
			t.Fatal(err)
		}
		svc := New(Options{FlowsDir: flowsDir})
		rep, err := svc.FlowIO(FlowIORequest{Flow: "OrderTest", OutDir: flowsDir})
		if err != nil {
			t.Fatalf("FlowIO error: %v", err)
		}
		sfWork := rep.Flows[0].Subflows[0]
		if sfWork.State != StateSynced || len(sfWork.ParamIssues) != 0 {
			t.Fatalf("SF_Work should be SYNCED with no issues, got %+v", sfWork)
		}
		sfOutOnly := rep.Flows[0].Subflows[1]
		wantIssues := []ParamIssue{{Kind: "swapped", Direction: "output", Name: "Cfg", PADName: "Cfg", PADDir: "input"}}
		if sfOutOnly.State != StateModified || !slices.Equal(sfOutOnly.ParamIssues, wantIssues) {
			t.Fatalf("SF_OutOnly mismatch: got %+v, want issues %+v", sfOutOnly, wantIssues)
		}
	})
}
