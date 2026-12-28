package service

import (
	"os"
	"path/filepath"
	"testing"
)

const testFlowID = "11111111-2222-3333-4444-555555555555"

type syncFixture struct {
	t       *testing.T
	svc     *Service
	padFile string
	flowDir string
}

func newSyncFixture(t *testing.T, script string) *syncFixture {
	t.Helper()
	root := t.TempDir()
	flowsDir := filepath.Join(root, "flows")
	padDir := filepath.Join(root, "ws", testFlowID, "hash")
	if err := os.MkdirAll(padDir, 0o755); err != nil {
		t.Fatal(err)
	}
	f := &syncFixture{t: t, padFile: filepath.Join(padDir, "script.robin")}
	f.savePAD(script)
	f.svc = New(Options{
		FlowsDir:             flowsDir,
		WorkspaceDirs:        []string{filepath.Join(root, "ws")},
		LocalNamesPath:       filepath.Join(root, "names.json"),
		LocalConnectionsPath: filepath.Join(root, "conns.json"),
		Clipboard:            &fakeClipboard{},
	})
	rep, err := f.svc.Export(ExportRequest{})
	if err != nil {
		t.Fatal(err)
	}
	f.flowDir = rep.Flows[0].Dir
	return f
}

func (f *syncFixture) savePAD(script string) {
	f.t.Helper()
	if err := os.WriteFile(f.padFile, []byte(script), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *syncFixture) edit(rel, code string) {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.flowDir, filepath.FromSlash(rel)), []byte(code), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *syncFixture) read(rel string) string {
	f.t.Helper()
	raw, err := os.ReadFile(filepath.Join(f.flowDir, filepath.FromSlash(rel)))
	if err != nil {
		f.t.Fatal(err)
	}
	return string(raw)
}

func (f *syncFixture) state(unit string) UnitState {
	f.t.Helper()
	rep, err := f.svc.Status(StatusRequest{})
	if err != nil {
		f.t.Fatal(err)
	}
	for _, u := range rep.Flows[0].Units {
		if u.Name == unit {
			return u.State
		}
	}
	f.t.Fatalf("unit %q not found", unit)
	return ""
}

func TestPastedUnitWithoutFinalNewlineIsSynced(t *testing.T) {
	f := newSyncFixture(t, "CALL Save\nFUNCTION Save GLOBAL\n    SET A TO 1\nEND FUNCTION\n")

	f.edit("subflows/Save.robin", "SET A TO 2") // No newline at the end, as some editors save it.
	if got := f.state("Save"); got != StateModified {
		t.Fatalf("after editing: %s, want %s", got, StateModified)
	}
	f.savePAD("CALL Save\nFUNCTION Save GLOBAL\n    SET A TO 2\nEND FUNCTION\n")
	if got := f.state("Save"); got != StateSynced {
		t.Fatalf("after pasting in PAD: %s, want %s", got, StateSynced)
	}
}

func TestExportForceUnitsReplacesOnlyThatUnit(t *testing.T) {
	f := newSyncFixture(t, "CALL Save\nFUNCTION Save GLOBAL\n    SET A TO 1\nEND FUNCTION\n")

	f.edit("subflows/Save.robin", "SET A TO 2\n")
	f.edit("Main.robin", "CALL Save\nSET Mine TO 1\n")
	f.savePAD("CALL Save\nFUNCTION Save GLOBAL\n    SET A TO 3\nEND FUNCTION\n")
	if got := f.state("Save"); got != StateConflict {
		t.Fatalf("before: %s, want %s", got, StateConflict)
	}

	if _, err := f.svc.Export(ExportRequest{Flow: testFlowID, ForceUnits: []string{"subflows/Save.robin"}}); err != nil {
		t.Fatal(err)
	}
	if got := f.read("subflows/Save.robin"); got != "SET A TO 3\n" {
		t.Errorf("Save = %q, want PAD's version", got)
	}
	if got := f.read("Main.robin"); got != "CALL Save\nSET Mine TO 1\n" {
		t.Errorf("Main was overwritten: %q", got)
	}
}

func (f *syncFixture) unitStatus(unit string) UnitStatus {
	f.t.Helper()
	rep, err := f.svc.Status(StatusRequest{})
	if err != nil {
		f.t.Fatal(err)
	}
	for _, u := range rep.Flows[0].Units {
		if u.Name == unit {
			return u
		}
	}
	f.t.Fatalf("unit %q not found", unit)
	return UnitStatus{}
}

func TestDetectPasteMistakes(t *testing.T) {
	base := "CALL SF_A\nCALL SF_B\nFUNCTION SF_A GLOBAL\n    SET A TO 1\nEND FUNCTION\nFUNCTION SF_B GLOBAL\n    SET B TO 2\nEND FUNCTION\n"

	t.Run("wrong subflow pasted into SF_B", func(t *testing.T) {
		f := newSyncFixture(t, base)
		f.savePAD("CALL SF_A\nCALL SF_B\nFUNCTION SF_A GLOBAL\n    SET A TO 1\nEND FUNCTION\nFUNCTION SF_B GLOBAL\n    SET A TO 1\nEND FUNCTION\n")
		us := f.unitStatus("SF_B")
		if us.Mistake == nil || us.Mistake.Kind != "wrong_unit" || us.Mistake.SourceUnit != "SF_A" {
			t.Fatalf("SF_B mistake = %+v, want wrong_unit from SF_A", us.Mistake)
		}
	})

	t.Run("same unit pasted twice in PAD", func(t *testing.T) {
		f := newSyncFixture(t, base)
		f.savePAD("CALL SF_A\nCALL SF_B\nFUNCTION SF_A GLOBAL\n    SET A TO 1\n    SET A TO 1\nEND FUNCTION\nFUNCTION SF_B GLOBAL\n    SET B TO 2\nEND FUNCTION\n")
		us := f.unitStatus("SF_A")
		if us.Mistake == nil || us.Mistake.Kind != "appended" {
			t.Fatalf("SF_A mistake = %+v, want appended", us.Mistake)
		}
	})

	t.Run("forgot Ctrl+A when pasting local edit", func(t *testing.T) {
		f := newSyncFixture(t, base)
		f.edit("subflows/SF_A.robin", "SET A TO 2\n")
		f.savePAD("CALL SF_A\nCALL SF_B\nFUNCTION SF_A GLOBAL\n    SET A TO 1\n    SET A TO 2\nEND FUNCTION\nFUNCTION SF_B GLOBAL\n    SET B TO 2\nEND FUNCTION\n")
		us := f.unitStatus("SF_A")
		if us.Mistake == nil || us.Mistake.Kind != "appended" {
			t.Fatalf("SF_A mistake = %+v, want appended", us.Mistake)
		}
	})

	t.Run("no false positive on intentional outdated PAD edit", func(t *testing.T) {
		f := newSyncFixture(t, base)
		f.savePAD("CALL SF_A\nCALL SF_B\nFUNCTION SF_A GLOBAL\n    SET A TO 1\n    SET Extra TO 9\nEND FUNCTION\nFUNCTION SF_B GLOBAL\n    SET B TO 2\nEND FUNCTION\n")
		us := f.unitStatus("SF_A")
		if us.State != StateOutdated || us.Mistake != nil {
			t.Fatalf("SF_A = %+v, want OUTDATED with no mistake", us)
		}
	})
}
