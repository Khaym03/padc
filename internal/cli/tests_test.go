package cli

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Khaym03/padc/internal/config"
	"github.com/Khaym03/padc/internal/service"
)

func TestPadcTestCLIEndToEnd(t *testing.T) {
	root := t.TempDir()
	wsDir := filepath.Join(root, "ws")
	flowsDir := filepath.Join(root, "flows")
	scriptsDir := filepath.Join(root, "scripts")
	resultsDir := filepath.Join(root, "test-results")
	_ = os.MkdirAll(resultsDir, 0o755)
	clip := &memClipboard{}

	flowID := "9f7d2a91-b7b6-47f8-a832-e27673ec19eb"
	tcID := "dc2655b1-917f-4e01-ba9a-17bbcb17ea43"

	writePData := func(id, name, script string) {
		payload := map[string]any{
			"FlowId":   id,
			"FlowName": name,
			"SerializedProject": map[string]any{
				"Script": script,
			},
		}
		raw, _ := json.Marshal(payload)
		dir := filepath.Join(wsDir, id, "h1")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "pData"), []byte(base64.StdEncoding.EncodeToString(raw)), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	writePData(flowID, "D365_Pedidos", "SET X TO 1\n\nFUNCTION SF_02b_ParseBoolOverride RawVal, OUTPUT BoolVal\n    SET BoolVal TO True\nEND FUNCTION\n")
	writePData(tcID, "TC_Parse", "@@flowname: 'D365_Pedidos'\n@@subflowname: 'SF_02b_ParseBoolOverride'\nExternal.RunTestSubflow FlowId: '"+flowID+"' SubFlowName: 'SF_02b_ParseBoolOverride' ResultScope=> ResultScope\nSET P TO $'''test-results'''\nFile.WriteText File: P TextToWrite: $'''{}''' AppendNewLine: False IfFileExists: File.IfFileExists.Overwrite Encoding: File.FileEncoding.UTF8NoBOM\n")

	var nextStatus string
	factory := func(_ config.Config, ov serviceOverrides) *service.Service {
		out := flowsDir
		if ov.outDir != "" {
			out = ov.outDir
		}
		return service.New(service.Options{
			FlowsDir:       out,
			WorkspaceDirs:  []string{wsDir},
			ScriptsDir:     scriptsDir,
			TestResultsDir: resultsDir,
			Clipboard:      clip,
			TestLauncher: func(string) error {
				if nextStatus == "" {
					return nil
				}
				st := nextStatus
				go func() {
					time.Sleep(30 * time.Millisecond)
					body := `{"test_name":"TC_Parse","status":"` + st + `","failed_case":"case_2","error_message":"boom"}`
					_ = os.WriteFile(filepath.Join(resultsDir, "TC_Parse.json"), []byte(body), 0o644)
				}()
				return nil
			},
		})
	}

	run := func(args ...string) (int, string, string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		code := executeWithOptions(args, &Options{
			Out:            &stdout,
			Err:            &stderr,
			ServiceFactory: factory,
		})
		return code, stdout.String(), stderr.String()
	}

	// Usage errors -> exit 2
	if code, _, _ := run("test", "run", "--json"); code != ExitUsage {
		t.Fatalf("test run without arg exit = %d, want %d", code, ExitUsage)
	}
	if code, _, _ := run("test", "scaffold", "only-flow", "--json"); code != ExitUsage {
		t.Fatalf("test scaffold with 1 arg exit = %d, want %d", code, ExitUsage)
	}

	// test list --json
	code, out, errOut := run("test", "list", "--json")
	if code != ExitOK || !json.Valid([]byte(out)) || !strings.Contains(out, `"TC_Parse"`) {
		t.Fatalf("test list failed: code=%d out=%q err=%q", code, out, errOut)
	}

	// test status --json
	code, out, errOut = run("test", "status", "--json")
	if code != ExitOK || !json.Valid([]byte(out)) || !strings.Contains(out, `"never_run"`) {
		t.Fatalf("test status failed: code=%d out=%q err=%q", code, out, errOut)
	}

	// test run --no-wait --json -> exit 0
	nextStatus = ""
	code, out, errOut = run("test", "run", "TC_Parse", "--no-wait", "--json")
	if code != ExitOK || !json.Valid([]byte(out)) || !strings.Contains(out, `"triggered"`) {
		t.Fatalf("test run --no-wait failed: code=%d out=%q err=%q", code, out, errOut)
	}

	// test run pass -> exit 0
	nextStatus = "passed"
	code, out, errOut = run("test", "run", "TC_Parse", "--timeout", "2s", "--poll", "20ms", "--json")
	if code != ExitOK || !json.Valid([]byte(out)) || !strings.Contains(out, `"passed": true`) {
		t.Fatalf("test run pass failed: code=%d out=%q err=%q", code, out, errOut)
	}

	// test run fail -> exit 1 with full JSON on stdout and empty stderr
	nextStatus = "failed"
	code, out, errOut = run("test", "run", "TC_Parse", "--timeout", "2s", "--poll", "20ms", "--json")
	if code != ExitError || !json.Valid([]byte(out)) || !strings.Contains(out, `"passed": false`) || errOut != "" {
		t.Fatalf("test run fail unexpected: code=%d out=%q err=%q", code, out, errOut)
	}

	// test scaffold --clip --json
	code, out, errOut = run("test", "scaffold", "D365_Pedidos", "SF_02b_ParseBoolOverride", "--clip", "--json")
	if code != ExitOK || !json.Valid([]byte(out)) || !strings.Contains(out, `"check_errors": 0`) || !strings.Contains(out, `"copied": true`) {
		t.Fatalf("test scaffold failed: code=%d out=%q err=%q", code, out, errOut)
	}
	if !strings.Contains(clip.text, "External.RunTestSubflow") {
		t.Fatalf("clipboard missing scaffold content: %q", clip.text)
	}
}
