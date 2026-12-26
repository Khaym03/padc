package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDetectFlowModulesAndContextRepoFallback(t *testing.T) {
	flowsDir := t.TempDir()
	flowDir := filepath.Join(flowsDir, "Fresh")
	if err := os.MkdirAll(flowDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(flowDir, "flow.meta.json"), []byte(`{"flow_name":"Fresh","flow_id":"11111111-2222-3333-4444-555555555555"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(flowDir, "Main.robin"), []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := New(Options{FlowsDir: flowsDir})
	mods, err := svc.DetectFlowModules("Fresh")
	if err != nil {
		t.Fatalf("DetectFlowModules(empty) failed: %v", err)
	}
	if len(mods) != 0 {
		t.Fatalf("expected 0 modules on empty flow, got %v", mods)
	}

	rep, err := svc.BuildContext(ContextRequest{
		Flow:                  "Fresh",
		IncludeCode:           true,
		IncludeResponseFormat: true,
	})
	if err != nil {
		t.Fatalf("BuildContext failed: %v", err)
	}
	if !strings.Contains(rep.Pack.Markdown, "https://github.com/Khaym03/padc") {
		t.Error("expected context pack to include GitHub repo reference")
	}
	if !strings.Contains(rep.Pack.Markdown, `file="<relative-path>"`) {
		t.Error("expected context pack to include file output format instructions")
	}

	if err := os.WriteFile(filepath.Join(flowDir, "Main.robin"), []byte("Variables.CreateNewList List=> MyList\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mods, err = svc.DetectFlowModules("Fresh")
	if err != nil {
		t.Fatalf("DetectFlowModules(Variables) failed: %v", err)
	}
	if len(mods) != 1 || mods[0] != "Variables" {
		t.Fatalf("got modules %v, want [Variables]", mods)
	}
}
