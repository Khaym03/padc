package service

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCheckUsesMergedFlowIOManifestForLocalSubflowParams(t *testing.T) {
	flowsDir := t.TempDir()
	fd := filepath.Join(flowsDir, "Retenciones_v2")
	subDir := filepath.Join(fd, "subflows")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}

	meta := `{
  "flow_id": "ac98b9f1-fae7-4db8-8623-0c7d16994fa2",
  "flow_name": "Retenciones_v2",
  "arguments": [],
  "subflows": [
    {
      "name": "RET_COBERTURA",
      "file": "subflows/RET_COBERTURA.robin",
      "signature": "FUNCTION RET_COBERTURA OldIn, OUTPUT OldOut",
      "is_global": false,
      "input_params": ["OldIn"],
      "output_params": ["OldOut"],
      "line_count": 2
    }
  ]
}`
	ioJSON := `{
  "outputs": [
    {"name": "NewMainOut", "data_type": "Text", "optional": false}
  ],
  "subflows": [
    {
      "name": "RET_COBERTURA",
      "scope": "local",
      "inputs": ["NewIn"],
      "outputs": ["NewOut"]
    }
  ]
}`
	mainCode := "SET Val TO $'''ok'''\nCALL RET_COBERTURA NewIn: Val NewOut=> NewMainOut\n"
	subCode := "SET NewOut TO NewIn\n"

	if err := os.WriteFile(filepath.Join(fd, "flow.meta.json"), []byte(meta), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fd, FlowIOFileName), []byte(ioJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fd, "Main.robin"), []byte(mainCode), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "RET_COBERTURA.robin"), []byte(subCode), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := New(Options{FlowsDir: flowsDir})
	rep, err := svc.Check(CheckRequest{Flow: "Retenciones_v2", OutDir: flowsDir})
	if err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	if len(rep.Flows) != 1 {
		t.Fatalf("expected 1 flow report, got %d", len(rep.Flows))
	}

	for _, u := range rep.Flows[0].Units {
		for _, d := range u.Diagnostics {
			if d.Rule == "undefined-variable" || d.Rule == "unused-variable" {
				t.Errorf("unexpected %s in %s: %s", d.Rule, u.Name, d.Message)
			}
		}
	}
	for _, d := range rep.Flows[0].FlowDiagnostics {
		if d.Rule == "undefined-variable" || d.Rule == "unused-variable" {
			t.Errorf("unexpected flow-level %s: %s", d.Rule, d.Message)
		}
	}

	// Removing flow.io.json must fall back to flow.meta.json and flag OldIn/OldOut as unused.
	if err := os.Remove(filepath.Join(fd, FlowIOFileName)); err != nil {
		t.Fatal(err)
	}
	repFallback, err := svc.Check(CheckRequest{Flow: "Retenciones_v2", OutDir: flowsDir})
	if err != nil {
		t.Fatalf("Check() fallback error = %v", err)
	}
	sawOldUnused := false
	for _, u := range repFallback.Flows[0].Units {
		for _, d := range u.Diagnostics {
			if d.Rule == "unused-variable" && u.Name == "RET_COBERTURA" {
				sawOldUnused = true
			}
		}
	}
	if !sawOldUnused {
		t.Fatalf("expected fallback to flow.meta.json to flag unused old params, got: %+v", repFallback.Flows[0].Units)
	}
}
