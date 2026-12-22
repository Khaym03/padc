package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Khaym03/padc/internal/robin"
)

func TestServiceKBAndContext(t *testing.T) {
	root := t.TempDir()
	flowsDir := filepath.Join(root, "flows")
	flowDir := filepath.Join(flowsDir, "Demo")
	if err := os.MkdirAll(filepath.Join(flowDir, ".pad"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(flowDir, "Main.robin"), []byte("Access.CloseAccess Instance: AccessInstance\n"), 0o644); err != nil {
		t.Fatalf("write Main.robin: %v", err)
	}
	if err := os.WriteFile(filepath.Join(flowDir, "flow.summary.md"), []byte("# Demo\nappmask['Win']['Btn']\n"), 0o644); err != nil {
		t.Fatalf("write summary: %v", err)
	}

	clip := &fakeClipboard{}
	svc := New(Options{
		FlowsDir:   flowsDir,
		KBCacheDir: filepath.Join(root, "kb"),
		Clipboard:  clip,
	})

	info, err := svc.KBInfo()
	if err != nil {
		t.Fatalf("KBInfo() error = %v", err)
	}
	if info.ActionCount != 1135 {
		t.Fatalf("ActionCount = %d, want 1135", info.ActionCount)
	}

	mods, err := svc.KBModules()
	if err != nil || len(mods) != 46 {
		t.Fatalf("KBModules() len=%d err=%v, want 46", len(mods), err)
	}

	sr, err := svc.KBSearch(KBSearchRequest{Query: "CloseAccess", Module: "Access", Limit: 5})
	if err != nil || len(sr.Results) == 0 || sr.Results[0].ActionID != "Access.CloseAccess" {
		t.Fatalf("KBSearch() unexpected: %+v err=%v", sr, err)
	}

	act, err := svc.KBShow("Access.CloseAccess")
	if err != nil || act.ActionID != "Access.CloseAccess" {
		t.Fatalf("KBShow() unexpected: %+v err=%v", act, err)
	}
	if _, err := svc.KBShow("Access.DoesNotExist"); err == nil || !strings.Contains(err.Error(), "did you mean") {
		t.Fatalf("expected suggestion error for unknown action, got: %v", err)
	}

	outFile := filepath.Join(root, "context.md")
	ctxRep, err := svc.BuildContext(ContextRequest{Flow: "Demo", Copy: true, OutFile: outFile})
	if err != nil {
		t.Fatalf("BuildContext() error = %v", err)
	}
	if !ctxRep.Copied || ctxRep.OutFile != outFile {
		t.Fatalf("unexpected ContextReport: %+v", ctxRep)
	}
	if len(ctxRep.Pack.Modules) != 1 || ctxRep.Pack.Modules[0] != "Access" {
		t.Fatalf("expected auto-detected module [Access], got %v", ctxRep.Pack.Modules)
	}
	if !strings.Contains(clip.text, "Access.CloseAccess") || !strings.Contains(clip.text, "appmask['Win']['Btn']") {
		t.Fatalf("clipboard context pack missing expected content")
	}
}

func TestServiceCheckThreeLayers(t *testing.T) {
	root := t.TempDir()
	flowsDir := filepath.Join(root, "flows")
	flowDir := filepath.Join(flowsDir, "Orders")
	if err := os.MkdirAll(filepath.Join(flowDir, "subflows"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(flowDir, ".pad"), 0o755); err != nil {
		t.Fatalf("mkdir .pad: %v", err)
	}

	// Cross-subflow variable SharedVar is defined in Worker and read in Main (must not false-positive).
	mainCode := "CALL Worker\nClipboard.SetText Text: SharedVar\n"
	workerCode := "SET SharedVar TO $'''ok'''\nWAIT 700\n"
	if err := os.WriteFile(filepath.Join(flowDir, "Main.robin"), []byte(mainCode), 0o644); err != nil {
		t.Fatalf("write Main: %v", err)
	}
	if err := os.WriteFile(filepath.Join(flowDir, "subflows", "Worker.robin"), []byte(workerCode), 0o644); err != nil {
		t.Fatalf("write Worker: %v", err)
	}

	svc := New(Options{
		FlowsDir:      flowsDir,
		WorkspaceDirs: []string{filepath.Join(root, "empty-ws")},
		KBCacheDir:    filepath.Join(root, "kb"),
		Clipboard:     &fakeClipboard{},
	})

	// Non-strict: static warning (WAIT 700) does not fail.
	rep, err := svc.Check(CheckRequest{Flow: "Orders", Strict: false})
	if err != nil {
		t.Fatalf("Check() error = %v", err)
	}
	if !rep.Passed || rep.ErrorCount != 0 || rep.WarningCount == 0 {
		t.Fatalf("expected pass with warnings, got: %+v", rep)
	}

	// Strict: static warning fails.
	repStrict, err := svc.Check(CheckRequest{Flow: "Orders", Strict: true})
	if err != nil {
		t.Fatalf("Check(strict) error = %v", err)
	}
	if repStrict.Passed {
		t.Fatalf("expected strict mode to fail on warnings: %+v", repStrict)
	}

	// Inject Layer 1 (syntax), Layer 2 (KB), and Layer 3a (missing appmask) errors.
	badMain := "SET Bad TO %1 + 2%\nAccess.CloseAccess BogusArg: 1\nUIAutomation.Click.Click Element: appmask['NoScreen']['NoBtn']\n"
	if err := os.WriteFile(filepath.Join(flowDir, "Main.robin"), []byte(badMain), 0o644); err != nil {
		t.Fatalf("write bad Main: %v", err)
	}
	repBad, err := svc.Check(CheckRequest{Flow: "Orders", Unit: "Main"})
	if err != nil {
		t.Fatalf("Check(bad) error = %v", err)
	}
	if repBad.Passed || repBad.ErrorCount < 3 {
		t.Fatalf("expected >= 3 errors across layers, got: %+v", repBad)
	}

	hasLayer := make(map[robin.Layer]bool)
	for _, d := range repBad.Flows[0].Units[0].Diagnostics {
		hasLayer[d.Layer] = true
	}
	for _, want := range []robin.Layer{robin.LayerSyntax, robin.LayerKB, robin.LayerRefs} {
		if !hasLayer[want] {
			t.Errorf("expected diagnostic from layer %s, got diagnostics: %+v", want, repBad.Flows[0].Units[0].Diagnostics)
		}
	}
}
