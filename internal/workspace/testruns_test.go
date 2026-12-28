package workspace

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDiscoverClassifiesTestCaseVsFlow(t *testing.T) {
	ws := t.TempDir()
	flowID := "9f7d2a91-b7b6-47f8-a832-e27673ec19eb"
	tc1ID := "dc2655b1-917f-4e01-ba9a-17bbcb17ea43"
	tc2ID := "bd7a9cad-d18c-43ed-832e-3aaf0d7088ad"

	// Regular flow
	fDir := filepath.Join(ws, flowID, "h1")
	if err := os.MkdirAll(fDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(fDir, "pData"), string(makePDataBytes(t, PData{
		FlowID:   flowID,
		FlowName: "D365_Pedidos",
		SerializedProject: SerializedProject{
			Script: "SET X TO 1\n",
		},
	})))

	// Test case classified via External.RunTestSubflow
	tc1Dir := filepath.Join(ws, tc1ID, "C94B74CD")
	if err := os.MkdirAll(tc1Dir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(tc1Dir, "pData"), string(makePDataBytes(t, PData{
		FlowID:   tc1ID,
		FlowName: "TC_ClassifyOrder",
		SerializedProject: SerializedProject{
			Script: "@@flowname: 'D365 - Pedidos'\n@@subflowname: 'SF_06_ClassifyOrder'\nExternal.RunTestSubflow FlowId: '" + flowID + "' SubFlowName: 'SF_06_ClassifyOrder' ResultScope=> ResultScope\n@@subflowname: 'SF_02_ApplyOverrides'\nExternal.RunTestSubflow FlowId: '" + flowID + "' SubFlowName: 'SF_02_ApplyOverrides' ResultScope=> ResultScope\n",
		},
	})))

	// Test case classified via Testing module in flow.manifest + nested target FlowID dir
	tc2Dir := filepath.Join(ws, tc2ID, "ADBCC0EF")
	nested := filepath.Join(tc2Dir, flowID)
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(nested, "script.robin"), "SET Y TO 2\n")
	writeFile(t, filepath.Join(tc2Dir, "pData"), string(makePDataBytes(t, PData{
		FlowID:   tc2ID,
		FlowName: "TC_ManifestOnly",
		SerializedProject: SerializedProject{
			Script:       "Testing.Assert ValueToAssert: True ErrorMessage: $'''ok'''\n",
			FlowManifest: `{"ModuleReferences":[{"AssemblyName":"Microsoft.Flow.RPA.Desktop.Modules.Testing.Actions","Name":"Testing"}]}`,
		},
	})))

	snaps, err := Discover(ws)
	if err != nil {
		t.Fatalf("Discover: %v", err)
	}
	if len(snaps) != 3 {
		t.Fatalf("got %d snaps, want 3", len(snaps))
	}

	byID := make(map[string]FlowSnapshot, len(snaps))
	for _, s := range snaps {
		byID[s.FlowID] = s
	}

	if got := byID[flowID].Kind; got != KindFlow {
		t.Fatalf("flow kind = %q, want %q", got, KindFlow)
	}
	tc1 := byID[tc1ID]
	if tc1.Kind != KindTestCase || tc1.TargetFlowID != flowID || tc1.TargetFlowName != "D365 - Pedidos" {
		t.Fatalf("unexpected tc1: %+v", tc1)
	}
	if len(tc1.TargetSubflows) != 2 || tc1.TargetSubflows[0] != "SF_02_ApplyOverrides" || tc1.TargetSubflows[1] != "SF_06_ClassifyOrder" {
		t.Fatalf("unexpected tc1 subflows: %+v", tc1.TargetSubflows)
	}
	tc2 := byID[tc2ID]
	if tc2.Kind != KindTestCase || tc2.TargetFlowID != flowID {
		t.Fatalf("unexpected tc2: %+v", tc2)
	}
}

func TestLatestLocalRunAndGifDetection(t *testing.T) {
	scriptsDir := t.TempDir()
	tcID := "dc2655b1-917f-4e01-ba9a-17bbcb17ea43"

	// Missing dir -> nil, nil
	run, err := LatestLocalRun(scriptsDir, tcID)
	if err != nil || run != nil {
		t.Fatalf("expected nil,nil got %+v, %v", run, err)
	}

	// Older passing run (empty Binaries)
	oldBin := filepath.Join(scriptsDir, tcID, "Runs", "run-old", "Binaries")
	if err := os.MkdirAll(oldBin, 0o755); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-5 * time.Minute)
	_ = os.Chtimes(filepath.Dir(oldBin), oldTime, oldTime)
	_ = os.Chtimes(oldBin, oldTime, oldTime)

	run, err = LatestLocalRun(scriptsDir, tcID)
	if err != nil || run == nil {
		t.Fatalf("LatestLocalRun: %v, %+v", err, run)
	}
	if run.RunID != "run-old" || run.ErrorGifPath != "" {
		t.Fatalf("unexpected passing run: %+v", run)
	}

	// Newer failing run with .gif
	newBin := filepath.Join(scriptsDir, tcID, "Runs", "run-new", "Binaries")
	if err := os.MkdirAll(newBin, 0o755); err != nil {
		t.Fatal(err)
	}
	gifPath := filepath.Join(newBin, "err.gif")
	writeFile(t, gifPath, "GIF89a")

	run, err = LatestLocalRun(scriptsDir, tcID)
	if err != nil || run == nil {
		t.Fatalf("LatestLocalRun failing: %v, %+v", err, run)
	}
	if run.RunID != "run-new" || run.ErrorGifPath != gifPath {
		t.Fatalf("unexpected failing run: %+v", run)
	}
}

func TestLoadTestResult(t *testing.T) {
	dir := t.TempDir()

	// Missing
	res, err := LoadTestResult(dir, "TC_Missing", "id-missing")
	if err != nil || res != nil {
		t.Fatalf("expected nil,nil got %+v, %v", res, err)
	}

	// UTF-8 BOM by name
	byName := filepath.Join(dir, "TC_A_B.json")
	writeFile(t, byName, "\uFEFF"+`{"test_name":"TC_A/B","status":"FAILED","failed_case":"case_6","error_message":"boom"}`)
	oldT := time.Now().Add(-2 * time.Minute)
	_ = os.Chtimes(byName, oldT, oldT)

	res, err = LoadTestResult(dir, "TC_A/B", "id-ab")
	if err != nil || res == nil {
		t.Fatalf("LoadTestResult by name: %v, %+v", err, res)
	}
	if res.Status != "failed" || res.Passed || res.FailedCase != "case_6" || res.ErrorMessage != "boom" {
		t.Fatalf("unexpected result: %+v", res)
	}

	// Newer file by ID wins
	byID := filepath.Join(dir, "id-ab.json")
	writeFile(t, byID, `{"test_name":"TC_A/B","status":"Passed","cases_total":3,"cases_passed":3}`)
	res, err = LoadTestResult(dir, "TC_A/B", "id-ab")
	if err != nil || res == nil {
		t.Fatalf("LoadTestResult by id: %v, %+v", err, res)
	}
	if res.Status != "passed" || !res.Passed || res.FilePath != byID {
		t.Fatalf("expected newer by-id result, got %+v", res)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}
