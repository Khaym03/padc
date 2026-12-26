package service

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseAIResponse(t *testing.T) {
	t.Run("attributes and fallbacks", func(t *testing.T) {
		input := "Here are the updated files:\n\n" +
			"```robin file=\"main.robin\"\r\nCALL Foo\r\n```\n\n" +
			"```robin file=subflows/Foo.robin\nSET X TO 1\n```\n\n" +
			"```json path=\"flow.io.json\"\n{\"version\":1}\n```\n\n" +
			"### **`flow.summary.md`**\n" +
			"~~~markdown\n# Summary\n~~~\n\n" +
			"```robin file=\"main.robin\"\nCALL Foo\nSET Done TO True\n```\n"

		got, err := ParseAIResponse(input)
		if err != nil {
			t.Fatalf("ParseAIResponse failed: %v", err)
		}
		if len(got) != 4 {
			t.Fatalf("got %d files, want 4: %+v", len(got), got)
		}
		if got[0].Path != "main.robin" || got[0].Content != "CALL Foo\nSET Done TO True\n" {
			t.Errorf("main.robin unexpected: %+v", got[0])
		}
		if got[1].Path != "subflows/Foo.robin" || got[1].Content != "SET X TO 1\n" {
			t.Errorf("subflows/Foo.robin unexpected: %+v", got[1])
		}
		if got[2].Path != "flow.io.json" || got[2].Content != "{\"version\":1}\n" {
			t.Errorf("flow.io.json unexpected: %+v", got[2])
		}
		if got[3].Path != "flow.summary.md" || got[3].Content != "# Summary\n" {
			t.Errorf("flow.summary.md unexpected: %+v", got[3])
		}
	})

	t.Run("rejects unsafe paths", func(t *testing.T) {
		bad := []string{
			"```robin file=\"../evil.robin\"\nSET A TO 1\n```",
			"```robin file=\"subflows/a/b.robin\"\nSET A TO 1\n```",
			"```text file=\"notes.txt\"\nhello\n```",
			"```robin file=\"C:\\temp\\main.robin\"\nSET A TO 1\n```",
		}
		for _, in := range bad {
			if _, err := ParseAIResponse(in); err == nil {
				t.Errorf("expected error for %q", in)
			}
		}
	})

	t.Run("rejects invalid flow.io.json", func(t *testing.T) {
		in := "```json file=\"flow.io.json\"\n{not json}\n```"
		if _, err := ParseAIResponse(in); err == nil {
			t.Fatal("expected error for invalid JSON")
		}
	})
}

func TestPreviewAndApplyAIResponse(t *testing.T) {
	flowsDir := t.TempDir()
	flowDir := filepath.Join(flowsDir, "Orders")
	if err := os.MkdirAll(filepath.Join(flowDir, "subflows"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(flowDir, "flow.meta.json"), []byte(`{"flow_name":"Orders","flow_id":"11111111-2222-3333-4444-555555555555"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(flowDir, "Main.robin"), []byte("SET A TO 1\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(flowDir, "subflows", "Old.robin"), []byte("SET B TO 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	svc := New(Options{FlowsDir: flowsDir})
	resp := "```robin file=\"main.robin\"\nSET A TO 1\n```\n" +
		"```robin file=\"subflows/Old.robin\"\nSET B TO 99\n```\n" +
		"```robin file=\"subflows/NewSub.robin\"\nSET C TO 3\n```\n"

	prev, err := svc.PreviewAIResponse("Orders", resp)
	if err != nil {
		t.Fatalf("PreviewAIResponse failed: %v", err)
	}
	if len(prev.Files) != 3 {
		t.Fatalf("got %d preview files, want 3: %+v", len(prev.Files), prev.Files)
	}
	wantActions := map[string]string{
		"main.robin":            "unchanged",
		"subflows/Old.robin":    "update",
		"subflows/NewSub.robin": "create",
	}
	for _, f := range prev.Files {
		if f.Action != wantActions[f.Path] {
			t.Errorf("%s: got action %q, want %q", f.Path, f.Action, wantActions[f.Path])
		}
	}

	res, err := svc.ApplyAIResponse("Orders", resp)
	if err != nil {
		t.Fatalf("ApplyAIResponse failed: %v", err)
	}
	if res.Created != 1 || res.Updated != 1 || res.Unchanged != 1 {
		t.Fatalf("unexpected apply counts: %+v", res)
	}
	gotNew, err := os.ReadFile(filepath.Join(flowDir, "subflows", "NewSub.robin"))
	if err != nil || string(gotNew) != "SET C TO 3\n" {
		t.Errorf("NewSub.robin = %q, err = %v", string(gotNew), err)
	}
	gotOld, err := os.ReadFile(filepath.Join(flowDir, "subflows", "Old.robin"))
	if err != nil || string(gotOld) != "SET B TO 99\n" {
		t.Errorf("Old.robin = %q, err = %v", string(gotOld), err)
	}
}
