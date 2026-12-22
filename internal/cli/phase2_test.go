package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Khaym03/padc/internal/config"
	"github.com/Khaym03/padc/internal/service"
)

func TestPhase2CLI(t *testing.T) {
	root := t.TempDir()
	flowsDir := filepath.Join(root, "flows")
	flowDir := filepath.Join(flowsDir, "Demo")
	if err := os.MkdirAll(filepath.Join(flowDir, ".pad"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	cleanMain := "Access.LaunchAccess.LaunchExistingDbInAutomationMode Path: $'''C:\\db.accdb''' Visible: True Exclusive: False Password: $'''pw''' Instance=> AccessInstance\nAccess.CloseAccess Instance: AccessInstance\n"
	if err := os.WriteFile(filepath.Join(flowDir, "Main.robin"), []byte(cleanMain), 0o644); err != nil {
		t.Fatalf("write Main: %v", err)
	}
	if err := os.WriteFile(filepath.Join(flowDir, "flow.summary.md"), []byte("# Demo\n"), 0o644); err != nil {
		t.Fatalf("write summary: %v", err)
	}

	factory := func(_ config.Config, ov serviceOverrides) *service.Service {
		out := flowsDir
		if ov.outDir != "" {
			out = ov.outDir
		}
		return service.New(service.Options{
			FlowsDir:      out,
			WorkspaceDirs: []string{filepath.Join(root, "empty-ws")},
			KBCacheDir:    filepath.Join(root, "kb"),
			Clipboard:     &memClipboard{},
		})
	}

	runCLI := func(args ...string) (int, string, string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		code := executeWithOptions(args, &Options{
			Out:            &stdout,
			Err:            &stderr,
			ServiceFactory: factory,
		})
		return code, stdout.String(), stderr.String()
	}

	// kb modules --json
	code, out, errOut := runCLI("kb", "modules", "--json")
	if code != ExitOK || !json.Valid([]byte(out)) || !strings.Contains(out, `"Excel"`) {
		t.Fatalf("kb modules --json failed: code=%d out=%q err=%q", code, out, errOut)
	}

	// kb search --json
	code, out, errOut = runCLI("kb", "search", "CloseAccess", "--module", "Access", "--limit", "5", "--json")
	if code != ExitOK || !json.Valid([]byte(out)) || !strings.Contains(out, `"Access.CloseAccess"`) {
		t.Fatalf("kb search failed: code=%d out=%q err=%q", code, out, errOut)
	}

	// kb search with neither query nor module -> exit 2
	if code, _, _ := runCLI("kb", "search", "--json"); code != ExitUsage {
		t.Fatalf("kb search without args exit = %d, want %d", code, ExitUsage)
	}

	// kb show --json
	code, out, errOut = runCLI("kb", "show", "Access.CloseAccess", "--json")
	if code != ExitOK || !json.Valid([]byte(out)) || !strings.Contains(out, `"CloseAccessError"`) {
		t.Fatalf("kb show failed: code=%d out=%q err=%q", code, out, errOut)
	}

	// context --json
	code, out, errOut = runCLI("context", "Demo", "--json")
	if code != ExitOK || !json.Valid([]byte(out)) || !strings.Contains(out, `"Access"`) {
		t.Fatalf("context --json failed: code=%d out=%q err=%q", code, out, errOut)
	}

	// check clean -> exit 0
	if code, out, errOut := runCLI("check", "Demo", "--json"); code != ExitOK || !json.Valid([]byte(out)) || !strings.Contains(out, `"passed": true`) {
		t.Fatalf("check clean failed: code=%d out=%q err=%q", code, out, errOut)
	}

	// check broken -> exit 1 with JSON report on stdout and empty stderr
	if err := os.WriteFile(filepath.Join(flowDir, "Main.robin"), []byte("SET X TO %1 + 2%\n"), 0o644); err != nil {
		t.Fatalf("write bad Main: %v", err)
	}
	code, out, errOut = runCLI("check", "Demo", "--json")
	if code != ExitError || !json.Valid([]byte(out)) || errOut != "" || !strings.Contains(out, `"passed": false`) {
		t.Fatalf("check broken failed: code=%d out=%q err=%q", code, out, errOut)
	}
}
