package workspace

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func makePDataBytes(t *testing.T, pd PData) []byte {
	t.Helper()
	b, err := json.Marshal(pd)
	if err != nil {
		t.Fatalf("marshal PData: %v", err)
	}
	return []byte(base64.StdEncoding.EncodeToString(b))
}

func TestDecodePDataAndArguments(t *testing.T) {
	vtText := 1
	vtNum := 2
	pd := PData{
		FlowID:   "11111111-2222-3333-4444-555555555555",
		FlowName: "Demo Flow",
		ETag:     `W/"12345"`,
		Arguments: []Argument{
			{Name: "InText", Type: 1, ValueType: &vtText},
			{Name: "OutNum", Type: 2, ValueType: &vtNum},
			{Name: "OutAny", Type: 2, ValueType: nil},
		},
		SerializedProject: SerializedProject{
			Script:       "SET X TO 1\r\n",
			FlowManifest: `{"PowerFxEnabled":false,"EngineVersion":{"Major":2,"Minor":74,"Build":1,"Revision":0}}`,
		},
	}

	encoded := append(makePDataBytes(t, pd), '\n')
	got, err := DecodePData(encoded)
	if err != nil {
		t.Fatalf("DecodePData failed: %v", err)
	}
	if got.FlowName != "Demo Flow" || got.ETag != `W/"12345"` {
		t.Fatalf("unexpected metadata: %+v", got)
	}
	if got.Arguments[0].Direction() != "Input" || got.Arguments[0].DataType() != "Text" {
		t.Fatalf("unexpected arg 0: %s / %s", got.Arguments[0].Direction(), got.Arguments[0].DataType())
	}
	if got.Arguments[1].Direction() != "Output" || got.Arguments[1].DataType() != "Number" {
		t.Fatalf("unexpected arg 1: %s / %s", got.Arguments[1].Direction(), got.Arguments[1].DataType())
	}
	if got.Arguments[2].DataType() != "Any" {
		t.Fatalf("expected Any for nil ValueType, got %s", got.Arguments[2].DataType())
	}
	m := got.ParseManifest()
	if m == nil || m.EngineVersion.String() != "2.74.1.0" {
		t.Fatalf("unexpected manifest: %+v", m)
	}
}

func TestDiscoverPicksNewestHashAndHandlesRobinFallback(t *testing.T) {
	root := t.TempDir()

	// Flow A: two hash dirs, newer hash only has pData (no script.robin)
	flowA := "aaaaaaaa-0000-0000-0000-000000000001"
	oldDir := filepath.Join(root, flowA, "OLDHASH")
	newDir := filepath.Join(root, flowA, "NEWHASH")
	if err := os.MkdirAll(oldDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(newDir, 0o755); err != nil {
		t.Fatal(err)
	}

	oldPD := makePDataBytes(t, PData{
		FlowID:            flowA,
		FlowName:          "Alpha",
		SerializedProject: SerializedProject{Script: "SET V TO 'old'\n"},
	})
	newPD := makePDataBytes(t, PData{
		FlowID:            flowA,
		FlowName:          "Alpha",
		SerializedProject: SerializedProject{Script: "SET V TO 'new'\n"},
	})

	oldFile := filepath.Join(oldDir, "pData")
	newFile := filepath.Join(newDir, "pData")
	if err := os.WriteFile(oldFile, oldPD, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(newFile, newPD, 0o644); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	_ = os.Chtimes(oldFile, now.Add(-time.Hour), now.Add(-time.Hour))
	_ = os.Chtimes(newFile, now, now)

	// Flow B: pData + strictly newer script.robin
	flowB := "bbbbbbbb-0000-0000-0000-000000000002"
	dirB := filepath.Join(root, flowB, "HASHB")
	if err := os.MkdirAll(dirB, 0o755); err != nil {
		t.Fatal(err)
	}
	pdB := filepath.Join(dirB, "pData")
	rbB := filepath.Join(dirB, "script.robin")
	if err := os.WriteFile(pdB, makePDataBytes(t, PData{
		FlowID:            flowB,
		FlowName:          "Beta",
		SerializedProject: SerializedProject{Script: "SET B TO 'pdata'\n"},
	}), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(rbB, []byte("SET B TO 'newer-robin'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(pdB, now.Add(-10*time.Second), now.Add(-10*time.Second))
	_ = os.Chtimes(rbB, now, now)

	snaps, err := Discover(root)
	if err != nil {
		t.Fatalf("Discover failed: %v", err)
	}
	if len(snaps) != 2 {
		t.Fatalf("expected 2 flows, got %d", len(snaps))
	}

	if snaps[0].FlowName != "Alpha" || snaps[0].Script != "SET V TO 'new'\n" || snaps[0].ScriptSource != "pData" {
		t.Fatalf("unexpected Alpha snapshot: %+v", snaps[0])
	}
	if snaps[1].FlowName != "Beta" || snaps[1].Script != "SET B TO 'newer-robin'\n" || snaps[1].ScriptSource != "script.robin" {
		t.Fatalf("unexpected Beta snapshot: %+v", snaps[1])
	}
	if !snaps[0].MatchFilter("alp") || !snaps[0].MatchFilter("aaaaaaaa") || snaps[0].MatchFilter("beta") {
		t.Fatalf("MatchFilter behaved unexpectedly")
	}
}

func TestDiscoverMultiMergesDebuggerTempAndAppliesAliases(t *testing.T) {
	base := t.TempDir()
	wsRoot := filepath.Join(base, "Workspace")
	dbgRoot := filepath.Join(base, "PADDebuggerTemp")

	// Flow only in PADDebuggerTemp (no pData, has script.robin + flow.manifest).
	guidOnlyDbg := "8b40169b-3af6-f111-a2d0-00224808f707"
	dbgFlowDir := filepath.Join(dbgRoot, guidOnlyDbg)
	if err := os.MkdirAll(dbgFlowDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dbgFlowDir, "script.robin"), []byte("SET A TO 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dbgFlowDir, "flow.manifest"), []byte(`{"PowerFxEnabled":false,"EngineVersion":{"Major":2,"Minor":14,"Build":215,"Revision":1}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Flow in BOTH Workspace (older pData with FlowName) and PADDebuggerTemp (newer script.robin without pData).
	guidBoth := "11111111-2222-3333-4444-555555555555"
	wsBothDir := filepath.Join(wsRoot, guidBoth, "HASH1")
	dbgBothDir := filepath.Join(dbgRoot, guidBoth)
	if err := os.MkdirAll(wsBothDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dbgBothDir, 0o755); err != nil {
		t.Fatal(err)
	}
	wsFile := filepath.Join(wsBothDir, "pData")
	dbgFile := filepath.Join(dbgBothDir, "script.robin")
	if err := os.WriteFile(wsFile, makePDataBytes(t, PData{
		FlowID:            guidBoth,
		FlowName:          "Shared Flow",
		ETag:              `W/"77"`,
		SerializedProject: SerializedProject{Script: "SET V TO 'older'\n"},
	}), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dbgFile, []byte("SET V TO 'newer-from-designer'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	_ = os.Chtimes(wsFile, now.Add(-time.Minute), now.Add(-time.Minute))
	_ = os.Chtimes(dbgFile, now, now)

	// Save & reload alias map.
	aliasFile := filepath.Join(base, "padc.names.json")
	if err := SaveNameAliases(aliasFile, map[string]string{guidOnlyDbg: "D365 - Pedidos - v1.3.0"}); err != nil {
		t.Fatal(err)
	}
	aliases, err := LoadNameAliases(aliasFile)
	if err != nil {
		t.Fatal(err)
	}

	snaps, err := DiscoverMulti([]string{wsRoot, dbgRoot, filepath.Join(base, "NonExistent")}, aliases)
	if err != nil {
		t.Fatalf("DiscoverMulti failed: %v", err)
	}
	if len(snaps) != 2 {
		t.Fatalf("expected 2 merged flows, got %d", len(snaps))
	}

	// Sorted alphabetically: "D365 - Pedidos - v1.3.0", then "Shared Flow"
	if snaps[0].FlowName != "D365 - Pedidos - v1.3.0" || snaps[0].ScriptSource != "PADDebuggerTemp" || snaps[0].Manifest == nil {
		t.Fatalf("unexpected debugger-only flow: %+v", snaps[0])
	}
	if snaps[1].FlowName != "Shared Flow" || snaps[1].Script != "SET V TO 'newer-from-designer'\n" || snaps[1].ScriptSource != "PADDebuggerTemp" {
		t.Fatalf("expected merged flow to keep FlowName from pData and newer script from PADDebuggerTemp, got: %+v", snaps[1])
	}
}
