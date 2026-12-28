package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBuildFailureAndWritePromptsAndContext(t *testing.T) {
	root := t.TempDir()
	wsDir := filepath.Join(root, "ws")
	flowsDir := filepath.Join(root, "flows")
	resultsDir := filepath.Join(root, "test-results")
	clip := &testMemClip{}

	flowID := "9f7d2a91-b7b6-47f8-a832-e27673ec19eb"
	tcID := "dc2655b1-917f-4e01-ba9a-17bbcb17ea43"
	subCode := "SET BoolVal TO DefaultBool\nSET ParseErr TO $''''''\n"

	writeTestPData(t, wsDir, flowID, "D365_Pedidos",
		"SET X TO 1\n\nFUNCTION SF_02b_ParseBoolOverride RawVal, DefaultBool, OUTPUT BoolVal, OUTPUT ParseErr\n    SET BoolVal TO DefaultBool\n    SET ParseErr TO $''''''\nEND FUNCTION\n",
		"")
	writeTestPData(t, wsDir, tcID, "TC_ParseBool",
		"@@flowname: 'D365_Pedidos'\n@@subflowname: 'SF_02b_ParseBoolOverride'\nExternal.RunTestSubflow FlowId: '"+flowID+"' SubFlowName: 'SF_02b_ParseBoolOverride' ResultScope=> ResultScope\nSET P TO $'''test-results'''\nFile.WriteText File: P TextToWrite: $'''{}''' AppendNewLine: False IfFileExists: File.IfFileExists.Overwrite Encoding: File.FileEncoding.UTF8NoBOM\n",
		"")

	_ = os.MkdirAll(resultsDir, 0o755)
	if err := os.WriteFile(filepath.Join(resultsDir, "TC_ParseBool.json"),
		[]byte(`{"test_name":"TC_ParseBool","status":"failed","failed_case":"case_2","error_message":"expected True"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := New(Options{
		FlowsDir:       flowsDir,
		WorkspaceDirs:  []string{wsDir},
		TestResultsDir: resultsDir,
		Clipboard:      clip,
	})

	if _, err := svc.Export(ExportRequest{Flow: flowID}); err != nil {
		t.Fatal(err)
	}
	_ = subCode

	// 1. BuildContext includes Existing PAD Test Cases table.
	ctxRep, err := svc.BuildContext(ContextRequest{Flow: "D365_Pedidos"})
	if err != nil {
		t.Fatalf("BuildContext: %v", err)
	}
	if !strings.Contains(ctxRep.Pack.Markdown, "## Existing PAD Test Cases") ||
		!strings.Contains(ctxRep.Pack.Markdown, "TC_ParseBool") ||
		!strings.Contains(ctxRep.Pack.Markdown, "expected True") {
		t.Fatalf("context pack missing test summary:\n%s", ctxRep.Pack.Markdown)
	}

	// 2. BuildFailurePrompt attaches failure details, subflow file block, test script, and copies.
	fp, err := svc.BuildFailurePrompt(TestFailurePromptRequest{
		Flow:   "D365_Pedidos",
		TestID: tcID,
		Clip:   true,
	})
	if err != nil {
		t.Fatalf("BuildFailurePrompt: %v", err)
	}
	if !fp.Copied || clip.text != fp.Prompt {
		t.Fatalf("expected failure prompt copied to clipboard")
	}
	for _, want := range []string{"case_2", "expected True", `file="subflows/SF_02b_ParseBoolOverride.robin"`, "External.RunTestSubflow", ".ToString()"} {
		if !strings.Contains(fp.Prompt, want) {
			t.Fatalf("failure prompt missing %q:\n%s", want, fp.Prompt)
		}
	}

	// 3. BuildWriteTestPrompt attaches subflow source, scaffold, and empirical PAD rules.
	wp, err := svc.BuildWriteTestPrompt(TestWritePromptRequest{
		Flow:    "D365_Pedidos",
		Subflow: "SF_02b_ParseBoolOverride",
		Clip:    true,
	})
	if err != nil {
		t.Fatalf("BuildWriteTestPrompt: %v", err)
	}
	if !wp.Copied || clip.text != wp.Prompt {
		t.Fatalf("expected write-test prompt copied to clipboard")
	}
	for _, want := range []string{"padc_test_harness_init", "padc_write_test_result", ".ToString()", "SF_02b_ParseBoolOverride"} {
		if !strings.Contains(wp.Prompt, want) {
			t.Fatalf("write-test prompt missing %q:\n%s", want, wp.Prompt)
		}
	}
}

func TestValidateTestCodeUnwrapsFenceAndRejectsErrors(t *testing.T) {
	clip := &testMemClip{}
	svc := New(Options{Clipboard: clip})

	scaf := buildTestScaffoldRobin("TC_Demo", "DemoFlow", "9f7d2a91-b7b6-47f8-a832-e27673ec19eb", "SF_Demo", `C:\Users\User\.padc`, "test-results", "TC_Demo", []string{"InA"}, []string{"OutB"})
	aiReply := "Here is your updated test:\n\n```robin\n" + scaf + "```\n\nPaste it into PAD."

	val, err := svc.ValidateTestCode(aiReply, true)
	if err != nil {
		t.Fatalf("ValidateTestCode valid: %v", err)
	}
	if !val.Valid || val.ErrorCount != 0 || !val.HasReporter || !val.Copied || len(val.Calls) != 1 {
		t.Fatalf("unexpected valid result: %+v", val)
	}
	if strings.Contains(clip.text, "```") {
		t.Fatalf("expected fenced markers stripped from clipboard: %q", clip.text)
	}

	// Invalid Robin must fail validation and NOT overwrite clipboard.
	clip.text = "keep-me"
	bad, err := svc.ValidateTestCode("```robin\nFakeModule.DoesNotExist Foo: 1\n```", true)
	if err != nil {
		t.Fatalf("ValidateTestCode bad: %v", err)
	}
	if bad.Valid || bad.ErrorCount == 0 || bad.Copied || clip.text != "keep-me" {
		t.Fatalf("expected invalid result without copying: %+v (clip=%q)", bad, clip.text)
	}
}
