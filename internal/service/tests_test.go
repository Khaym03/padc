package service

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type testMemClip struct {
	text string
}

func (m *testMemClip) ReadText() (string, error) { return m.text, nil }
func (m *testMemClip) WriteText(s string) error  { m.text = s; return nil }

func writeTestPData(t *testing.T, wsDir, flowID, flowName, script, manifest string) {
	t.Helper()
	payload := map[string]any{
		"FlowId":   flowID,
		"FlowName": flowName,
		"SerializedProject": map[string]any{
			"Script":       script,
			"FlowManifest": manifest,
		},
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(wsDir, flowID, "h1")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pData"), []byte(base64.StdEncoding.EncodeToString(raw)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestListTestsDetectsMissingSubflowsAndStatus(t *testing.T) {
	root := t.TempDir()
	wsDir := filepath.Join(root, "ws")
	scriptsDir := filepath.Join(root, "scripts")
	resultsDir := filepath.Join(root, "test-results")
	_ = os.MkdirAll(resultsDir, 0o755)

	flowID := "9f7d2a91-b7b6-47f8-a832-e27673ec19eb"
	tcWithRepID := "aaaaaaaa-1111-2222-3333-444444444444"
	tcNoRepID := "bbbbbbbb-1111-2222-3333-444444444444"

	writeTestPData(t, wsDir, flowID, "D365_Pedidos",
		"SET X TO 1\n\nFUNCTION SF_02b_ParseBoolOverride RawVal, OUTPUT BoolVal\n    SET BoolVal TO True\nEND FUNCTION\n",
		"")

	writeTestPData(t, wsDir, tcWithRepID, "TC_WithReporter",
		"@@flowname: 'D365_Pedidos'\n@@subflowname: 'SF_02b_ParseBoolOverride'\nExternal.RunTestSubflow FlowId: '"+flowID+"' SubFlowName: 'SF_02b_ParseBoolOverride' ResultScope=> ResultScope\nSET P TO $'''C:\\\\.padc\\\\test-results\\\\TC_WithReporter.json'''\nFile.WriteText File: P TextToWrite: $'''{}''' AppendNewLine: False IfFileExists: File.IfFileExists.Overwrite Encoding: File.FileEncoding.UTF8NoBOM\n",
		"")

	writeTestPData(t, wsDir, tcNoRepID, "TC_MissingSub",
		"@@subflowname: 'SF_Deleted'\nExternal.RunTestSubflow FlowId: '"+flowID+"' SubFlowName: 'SF_Deleted' ResultScope=> ResultScope\n",
		"")

	// Write fresh JSON result for TC_WithReporter
	if err := os.WriteFile(filepath.Join(resultsDir, "TC_WithReporter.json"),
		[]byte(`{"test_name":"TC_WithReporter","status":"passed","cases_total":2,"cases_passed":2}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Write failing .gif run for TC_MissingSub
	gifDir := filepath.Join(scriptsDir, tcNoRepID, "Runs", "run-1", "Binaries")
	_ = os.MkdirAll(gifDir, 0o755)
	_ = os.WriteFile(filepath.Join(gifDir, "fail.gif"), []byte("GIF89a"), 0o644)

	svc := New(Options{
		FlowsDir:       filepath.Join(root, "flows"),
		WorkspaceDirs:  []string{wsDir},
		ScriptsDir:     scriptsDir,
		TestResultsDir: resultsDir,
	})

	rep, err := svc.ListTests(TestListRequest{})
	if err != nil {
		t.Fatalf("ListTests: %v", err)
	}
	if len(rep.Tests) != 2 {
		t.Fatalf("got %d tests, want 2: %+v", len(rep.Tests), rep.Tests)
	}

	byName := make(map[string]TestCaseInfo)
	for _, tc := range rep.Tests {
		byName[tc.TestName] = tc
	}

	w := byName["TC_WithReporter"]
	if !w.HasReporter || w.Status != TestStatusPassed || w.StatusSource != TestSourceResultJSON || len(w.MissingSubflows) != 0 {
		t.Fatalf("unexpected TC_WithReporter: %+v", w)
	}

	m := byName["TC_MissingSub"]
	if m.HasReporter || m.Status != TestStatusFailed || m.StatusSource != TestSourceRunsGif || len(m.MissingSubflows) != 1 || m.MissingSubflows[0] != "SF_Deleted" {
		t.Fatalf("unexpected TC_MissingSub: %+v", m)
	}
	if m.TargetFlowName != "D365_Pedidos" {
		t.Fatalf("expected TargetFlowName filled from target flow, got %q", m.TargetFlowName)
	}
}

func TestRunTestsScenarios(t *testing.T) {
	newFixture := func(t *testing.T, tcID, tcName, script string) (*Service, string, string) {
		t.Helper()
		root := t.TempDir()
		wsDir := filepath.Join(root, "ws")
		scriptsDir := filepath.Join(root, "scripts")
		resultsDir := filepath.Join(root, "test-results")
		_ = os.MkdirAll(resultsDir, 0o755)
		flowID := "9f7d2a91-b7b6-47f8-a832-e27673ec19eb"
		writeTestPData(t, wsDir, flowID, "TargetFlow", "SET X TO 1\n", "")
		writeTestPData(t, wsDir, tcID, tcName, script, "")
		svc := New(Options{
			FlowsDir:       filepath.Join(root, "flows"),
			WorkspaceDirs:  []string{wsDir},
			ScriptsDir:     scriptsDir,
			TestResultsDir: resultsDir,
		})
		return svc, scriptsDir, resultsDir
	}

	flowID := "9f7d2a91-b7b6-47f8-a832-e27673ec19eb"
	repScript := "External.RunTestSubflow FlowId: '" + flowID + "' SubFlowName: 'Sub' ResultScope=> ResultScope\nSET P TO $'''test-results'''\nFile.WriteText File: P TextToWrite: $'''{}''' AppendNewLine: False IfFileExists: File.IfFileExists.Overwrite Encoding: File.FileEncoding.UTF8NoBOM\n"
	plainScript := "External.RunTestSubflow FlowId: '" + flowID + "' SubFlowName: 'Sub' ResultScope=> ResultScope\n"

	t.Run("passed_json", func(t *testing.T) {
		svc, _, resultsDir := newFixture(t, "11111111-1111-1111-1111-111111111111", "TC_Pass", repScript)
		svc.opts.TestLauncher = func(string) error {
			go func() {
				time.Sleep(40 * time.Millisecond)
				_ = os.WriteFile(filepath.Join(resultsDir, "TC_Pass.json"),
					[]byte(`{"test_name":"TC_Pass","status":"passed","cases_total":1,"cases_passed":1}`), 0o644)
			}()
			return nil
		}
		rep, err := svc.RunTests(context.Background(), TestRunRequest{Target: "TC_Pass", Wait: true, Timeout: 2 * time.Second, PollInterval: 20 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		if !rep.Passed || rep.PassedCount != 1 || rep.Results[0].StatusSource != TestSourceResultJSON {
			t.Fatalf("unexpected report: %+v", rep)
		}
	})

	t.Run("failed_json", func(t *testing.T) {
		svc, _, resultsDir := newFixture(t, "22222222-2222-2222-2222-222222222222", "TC_Fail", repScript)
		svc.opts.TestLauncher = func(string) error {
			go func() {
				time.Sleep(40 * time.Millisecond)
				_ = os.WriteFile(filepath.Join(resultsDir, "TC_Fail.json"),
					[]byte(`{"test_name":"TC_Fail","status":"failed","failed_case":"case_6","error_message":"Assertion failed"}`), 0o644)
			}()
			return nil
		}
		rep, err := svc.RunTests(context.Background(), TestRunRequest{Target: "TC_Fail", Wait: true, Timeout: 2 * time.Second, PollInterval: 20 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		if rep.Passed || rep.FailedCount != 1 || rep.Results[0].Result == nil || rep.Results[0].Result.ErrorMessage != "Assertion failed" {
			t.Fatalf("unexpected report: %+v", rep)
		}
	})

	t.Run("failed_gif_heuristic", func(t *testing.T) {
		tcID := "33333333-3333-3333-3333-333333333333"
		svc, scriptsDir, _ := newFixture(t, tcID, "TC_GifFail", plainScript)
		svc.opts.TestLauncher = func(string) error {
			go func() {
				time.Sleep(40 * time.Millisecond)
				bin := filepath.Join(scriptsDir, tcID, "Runs", "run-new", "Binaries")
				_ = os.MkdirAll(bin, 0o755)
				_ = os.WriteFile(filepath.Join(bin, "err.gif"), []byte("GIF89a"), 0o644)
			}()
			return nil
		}
		rep, err := svc.RunTests(context.Background(), TestRunRequest{Target: "TC_GifFail", Wait: true, Timeout: 2 * time.Second, PollInterval: 20 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		if rep.Passed || rep.FailedCount != 1 || rep.Results[0].StatusSource != TestSourceRunsGif || rep.Results[0].Run == nil || rep.Results[0].Run.ErrorGifPath == "" {
			t.Fatalf("unexpected report: %+v", rep)
		}
	})

	t.Run("no_wait_triggered", func(t *testing.T) {
		svc, _, _ := newFixture(t, "44444444-4444-4444-4444-444444444444", "TC_Async", plainScript)
		launched := ""
		svc.opts.TestLauncher = func(id string) error { launched = id; return nil }
		rep, err := svc.RunTests(context.Background(), TestRunRequest{Target: "TC_Async", Wait: false})
		if err != nil {
			t.Fatal(err)
		}
		if launched == "" || !rep.Passed || rep.TriggeredCount != 1 || rep.Results[0].Status != TestStatusTriggered {
			t.Fatalf("unexpected report: %+v (launched=%q)", rep, launched)
		}
	})

	t.Run("timeout", func(t *testing.T) {
		svc, _, _ := newFixture(t, "55555555-5555-5555-5555-555555555555", "TC_Timeout", repScript)
		svc.opts.TestLauncher = func(string) error { return nil }
		rep, err := svc.RunTests(context.Background(), TestRunRequest{Target: "TC_Timeout", Wait: true, Timeout: 120 * time.Millisecond, PollInterval: 25 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		if rep.Passed || rep.TimeoutCount != 1 || rep.Results[0].Status != TestStatusTimeout {
			t.Fatalf("unexpected report: %+v", rep)
		}
	})
}

func TestScaffoldTestValidatesZeroErrors(t *testing.T) {
	root := t.TempDir()
	wsDir := filepath.Join(root, "ws")
	resultsDir := filepath.Join(root, "test-results")
	clip := &testMemClip{}

	flowID := "9f7d2a91-b7b6-47f8-a832-e27673ec19eb"
	script := "SET X TO 1\n\nFUNCTION SF_02b_ParseBoolOverride RawVal, FlagName, DefaultBool, OUTPUT BoolVal, OUTPUT ParseErr\n    SET BoolVal TO DefaultBool\n    SET ParseErr TO $''''''\nEND FUNCTION\n"
	writeTestPData(t, wsDir, flowID, "D365 - Pedidos", script, "")

	svc := New(Options{
		FlowsDir:       filepath.Join(root, "flows"),
		WorkspaceDirs:  []string{wsDir},
		TestResultsDir: resultsDir,
		Clipboard:      clip,
	})

	res, err := svc.ScaffoldTest(TestScaffoldRequest{
		Flow:    "D365",
		Subflow: "SF_02b_ParseBoolOverride",
		Clip:    true,
	})
	if err != nil {
		t.Fatalf("ScaffoldTest: %v", err)
	}
	if res.CheckErrors != 0 {
		t.Fatalf("expected 0 check errors, got %d; robin:\n%s", res.CheckErrors, res.Robin)
	}
	if !res.Copied || clip.text != res.Robin {
		t.Fatalf("expected scaffold copied to clipboard")
	}
	for _, want := range []string{"External.RunTestSubflow", "Testing.Assert", "File.WriteText", "@RawVal:", "@BoolVal=> BoolVal", "@ParseErr=> ParseErr"} {
		if !strings.Contains(res.Robin, want) {
			t.Fatalf("scaffold missing %q:\n%s", want, res.Robin)
		}
	}
}
