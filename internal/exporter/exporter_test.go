package exporter

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Khaym03/padc/internal/workspace"
)

func TestSanitizeFileName(t *testing.T) {
	cases := map[string]string{
		`Facturar: Pedidos / V1?`: "Facturar_ Pedidos _ V1_",
		`  spaced   name... `:     "spaced name",
		`CON`:                     "_CON",
		``:                        "fallback",
	}
	for in, want := range cases {
		if got := SanitizeFileName(in, "fallback"); got != want {
			t.Errorf("SanitizeFileName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestExportAllIdempotentDisambiguationAndClean(t *testing.T) {
	outDir := t.TempDir()
	now := time.Now()

	scriptV1 := "@@Type: 'Local'\nSET A TO 1\nFUNCTION SubOne GLOBAL\n    SET X TO 1\nEND FUNCTION\nFUNCTION SubTwo GLOBAL\n    SET Y TO 2\nEND FUNCTION\n"
	snaps := []workspace.FlowSnapshot{
		{
			FlowID:       "11111111-aaaa-bbbb-cccc-000000000001",
			FlowName:     "Duplicate Flow",
			Script:       scriptV1,
			ScriptSource: "pData",
			ModTime:      now,
			PData:        &workspace.PData{FlowID: "11111111-aaaa-bbbb-cccc-000000000001", FlowName: "Duplicate Flow", ETag: `W/"1"`},
		},
		{
			FlowID:       "22222222-aaaa-bbbb-cccc-000000000002",
			FlowName:     "duplicate flow",
			Script:       "SET Z TO 9\n",
			ScriptSource: "pData",
			ModTime:      now,
			PData:        &workspace.PData{FlowID: "22222222-aaaa-bbbb-cccc-000000000002", FlowName: "duplicate flow", ETag: `W/"2"`},
		},
	}

	res1, err := ExportAll(snaps, Options{OutDir: outDir, Clean: true})
	if err != nil {
		t.Fatalf("first ExportAll failed: %v", err)
	}
	if len(res1) != 2 {
		t.Fatalf("expected 2 results, got %d", len(res1))
	}
	if res1[0].Dir == res1[1].Dir {
		t.Fatalf("expected disambiguated dirs for colliding names, both got %q", res1[0].Dir)
	}
	if !res1[0].Changed || res1[0].FilesWritten == 0 {
		t.Fatalf("expected first export to write files: %+v", res1[0])
	}

	// Second export with identical content must skip all files.
	res2, err := ExportAll(snaps, Options{OutDir: outDir, Clean: true})
	if err != nil {
		t.Fatalf("second ExportAll failed: %v", err)
	}
	if res2[0].Changed || res2[0].FilesWritten != 0 {
		t.Fatalf("expected idempotent second export to skip all files: %+v", res2[0])
	}

	// Update flow 0 removing SubTwo -> Clean should remove SubTwo.robin.
	snaps[0].Script = "@@Type: 'Local'\nSET A TO 1\nFUNCTION SubOne GLOBAL\n    SET X TO 1\nEND FUNCTION\n"
	res3, err := ExportAll(snaps, Options{OutDir: outDir, Clean: true})
	if err != nil {
		t.Fatalf("third ExportAll failed: %v", err)
	}
	if res3[0].FilesRemoved != 1 {
		t.Fatalf("expected 1 stale subflow removed, got %+v", res3[0])
	}
	if _, err := os.Stat(filepath.Join(res3[0].Dir, "subflows", "SubTwo.robin")); !os.IsNotExist(err) {
		t.Fatalf("expected SubTwo.robin to be removed")
	}
}

func TestExportWithoutPDataUsesRobinArgumentsAndManifest(t *testing.T) {
	outDir := t.TempDir()
	snaps := []workspace.FlowSnapshot{
		{
			FlowID:       "8b40169b-3af6-f111-a2d0-00224808f707",
			FlowName:     "D365 - Pedidos - v1.3.0",
			ScriptSource: "PADDebuggerTemp",
			ModTime:      time.Now(),
			Manifest: &workspace.FlowManifest{
				PowerFxEnabled: false,
				EngineVersion:  &workspace.EngineVersion{Major: 2, Minor: 14, Build: 215, Revision: 26322},
			},
			Script: "@INPUT InConfig : { 'FriendlyName': 'InConfig', 'Type': 'String', 'IsOptional': False }\nSET X TO 1\n",
		},
	}

	res, err := ExportAll(snaps, Options{OutDir: outDir, Clean: true})
	if err != nil {
		t.Fatalf("ExportAll failed: %v", err)
	}
	metaRaw, err := os.ReadFile(filepath.Join(res[0].Dir, "flow.meta.json"))
	if err != nil {
		t.Fatal(err)
	}
	metaStr := string(metaRaw)
	if !containsAll(metaStr, `"InConfig"`, `"Input"`, `"Text"`, `"2.14.215.26322"`) {
		t.Fatalf("expected Robin arguments and standalone manifest in flow.meta.json, got:\n%s", metaStr)
	}
}

func TestExportProtectsLocalEditsAndReportsConflict(t *testing.T) {
	outDir := t.TempDir()
	now := time.Now()
	snap := workspace.FlowSnapshot{
		FlowID:       "99999999-aaaa-bbbb-cccc-000000000001",
		FlowName:     "ProtectedFlow",
		Script:       "SET A TO 1\nFUNCTION SF_01 GLOBAL\n    SET X TO 1\nEND FUNCTION\n",
		ScriptSource: "pData",
		ModTime:      now,
	}

	res1, err := ExportAll([]workspace.FlowSnapshot{snap}, Options{OutDir: outDir, Clean: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res1[0].Conflicts) != 0 {
		t.Fatalf("expected 0 conflicts on initial export, got %+v", res1[0].Conflicts)
	}

	// Simulate AI editing subflows/SF_01.robin locally.
	sfPath := filepath.Join(res1[0].Dir, "subflows", "SF_01.robin")
	aiEdit := "SET X TO 999\n"
	if err := os.WriteFile(sfPath, []byte(aiEdit), 0o644); err != nil {
		t.Fatal(err)
	}

	// Re-export from PAD (without -force) must preserve the AI edit and report a conflict.
	res2, err := ExportAll([]workspace.FlowSnapshot{snap}, Options{OutDir: outDir, Clean: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res2[0].Conflicts) != 1 || res2[0].Conflicts[0] != "subflows/SF_01.robin" {
		t.Fatalf("expected conflict on subflows/SF_01.robin, got %+v", res2[0].Conflicts)
	}
	got, _ := os.ReadFile(sfPath)
	if string(got) != aiEdit {
		t.Fatalf("AI local edit was overwritten! got %q", string(got))
	}

	// With Force=true, PAD version overwrites cleanly.
	res3, err := ExportAll([]workspace.FlowSnapshot{snap}, Options{OutDir: outDir, Clean: true, Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if len(res3[0].Conflicts) != 0 {
		t.Fatalf("expected 0 conflicts with Force=true, got %+v", res3[0].Conflicts)
	}
}

func containsAll(s string, subs ...string) bool {
	for _, sub := range subs {
		if !bytes.Contains([]byte(s), []byte(sub)) {
			return false
		}
	}
	return true
}

func TestExportAutoPrunesTrackedOrphansAndPreservesLocalOnly(t *testing.T) {
	outDir := t.TempDir()
	now := time.Now()
	snap := workspace.FlowSnapshot{
		FlowID:       "88888888-aaaa-bbbb-cccc-000000000001",
		FlowName:     "OrphanFlow",
		Script:       "SET A TO 1\nFUNCTION SubOne GLOBAL\n    SET X TO 1\nEND FUNCTION\nFUNCTION SubTwo GLOBAL\n    SET Y TO 2\nEND FUNCTION\n",
		ScriptSource: "pData",
		ModTime:      now,
	}

	res1, err := ExportAll([]workspace.FlowSnapshot{snap}, Options{OutDir: outDir, Clean: false})
	if err != nil {
		t.Fatal(err)
	}
	flowDir := res1[0].Dir
	subDir := filepath.Join(flowDir, "subflows")

	// Create an untracked local-only subflow.
	localNewPath := filepath.Join(subDir, "LocalNew.robin")
	if err := os.WriteFile(localNewPath, []byte("SET L TO 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// a) Delete SubOne in PAD (unmodified locally) -> re-export with Clean: false must auto-prune SubOne
	//    and silently preserve untracked LocalNew.robin with 0 conflicts.
	snap.Script = "SET A TO 1\nFUNCTION SubTwo GLOBAL\n    SET Y TO 2\nEND FUNCTION\n"
	res2, err := ExportAll([]workspace.FlowSnapshot{snap}, Options{OutDir: outDir, Clean: false})
	if err != nil {
		t.Fatal(err)
	}
	if res2[0].FilesRemoved != 1 {
		t.Fatalf("expected 1 tracked orphan removed, got %+v", res2[0])
	}
	if len(res2[0].Conflicts) != 0 {
		t.Fatalf("expected 0 conflicts, got %+v", res2[0].Conflicts)
	}
	if _, err := os.Stat(filepath.Join(subDir, "SubOne.robin")); !os.IsNotExist(err) {
		t.Fatal("expected unmodified orphan SubOne.robin to be removed automatically")
	}
	if _, err := os.Stat(localNewPath); err != nil {
		t.Fatalf("expected untracked LocalNew.robin to be preserved, err=%v", err)
	}
	st := LoadSyncState(flowDir)
	if _, stillTracked := st.UnitHashes["subflows/SubOne.robin"]; stillTracked {
		t.Fatalf("expected SubOne.robin to be removed from sync-state.json, got %+v", st.UnitHashes)
	}

	// b) Locally edit SubTwo.robin and delete SubTwo in PAD -> re-export with Clean: false must preserve it and report conflict.
	subTwoPath := filepath.Join(subDir, "SubTwo.robin")
	if err := os.WriteFile(subTwoPath, []byte("SET Y TO 999\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	snap.Script = "SET A TO 1\n"
	res3, err := ExportAll([]workspace.FlowSnapshot{snap}, Options{OutDir: outDir, Clean: false})
	if err != nil {
		t.Fatal(err)
	}
	if res3[0].FilesRemoved != 0 {
		t.Fatalf("expected locally modified orphan NOT to be removed, got %+v", res3[0])
	}
	if len(res3[0].Conflicts) != 1 || res3[0].Conflicts[0] != "subflows/SubTwo.robin (deleted in PAD, modified locally)" {
		t.Fatalf("unexpected conflicts: %+v", res3[0].Conflicts)
	}
	if _, err := os.Stat(subTwoPath); err != nil {
		t.Fatalf("expected modified orphan SubTwo.robin to be preserved, err=%v", err)
	}

	// c) Re-export with Clean: true, Force: true removes both SubTwo.robin and LocalNew.robin.
	res4, err := ExportAll([]workspace.FlowSnapshot{snap}, Options{OutDir: outDir, Clean: true, Force: true})
	if err != nil {
		t.Fatal(err)
	}
	if res4[0].FilesRemoved != 2 {
		t.Fatalf("expected 2 files removed with Clean+Force, got %+v", res4[0])
	}
	if _, err := os.Stat(subTwoPath); !os.IsNotExist(err) {
		t.Fatal("expected SubTwo.robin to be removed with Clean+Force")
	}
	if _, err := os.Stat(localNewPath); !os.IsNotExist(err) {
		t.Fatal("expected LocalNew.robin to be removed with Clean+Force")
	}
}
