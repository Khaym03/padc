package service

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeClipboard struct {
	text string
}

func (f *fakeClipboard) ReadText() (string, error) {
	if f.text == "" {
		return "", errors.New("clipboard empty")
	}
	return f.text, nil
}

func (f *fakeClipboard) WriteText(text string) error {
	f.text = text
	return nil
}

func TestServiceRoundTrip(t *testing.T) {
	root := t.TempDir()
	wsDir := filepath.Join(root, "ws")
	flowsDir := filepath.Join(root, "flows")
	homeDir := filepath.Join(root, "home")
	localNames := filepath.Join(root, "padc.names.json")
	localConns := filepath.Join(root, "padc.connections.json")
	clip := &fakeClipboard{}

	flowID := "11111111-2222-3333-4444-555555555555"
	controlRepo := `{
  "Version": 1,
  "Screens": [
    {
      "Name": "AppWindow",
      "ElementTypeName": "Window",
      "Controls": [
        { "Name": "OkBtn", "ElementTypeName": "Button", "Selectors": [] }
      ]
    }
  ]
}`
	writePData := func(script string) {
		t.Helper()
		payload := map[string]any{
			"FlowId":   flowID,
			"FlowName": "Orders",
			"ETag":     "etag-1",
			"SerializedProject": map[string]any{
				"Script": script,
				"ControlRepos": map[string]string{
					"controlRepo.appmask": controlRepo,
				},
			},
		}
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatalf("marshal pData: %v", err)
		}
		dir := filepath.Join(wsDir, flowID, "hash1")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir ws: %v", err)
		}
		enc := base64.StdEncoding.EncodeToString(raw)
		if err := os.WriteFile(filepath.Join(dir, "pData"), []byte(enc), 0o644); err != nil {
			t.Fatalf("write pData: %v", err)
		}
	}

	initialScript := `SET x TO 1
CALL Worker

FUNCTION Worker GLOBAL
    UIAutomation.Click.Click Element: appmask['AppWindow']['OkBtn']
END FUNCTION
`
	writePData(initialScript)

	svc := New(Options{
		FlowsDir:              flowsDir,
		WorkspaceDirs:         []string{wsDir},
		GlobalNamesPath:       filepath.Join(homeDir, "names.json"),
		LocalNamesPath:        localNames,
		GlobalConnectionsPath: filepath.Join(homeDir, "connections.json"),
		LocalConnectionsPath:  localConns,
		Clipboard:             clip,
	})

	// 1. List
	listed, err := svc.List(ListRequest{})
	if err != nil {
		t.Fatalf("List() error = %v", err)
	}
	if len(listed) != 1 || listed[0].FlowName != "Orders" || listed[0].Subflows != 1 {
		t.Fatalf("unexpected List() result: %+v", listed)
	}

	// 2. Export
	exp, err := svc.Export(ExportRequest{})
	if err != nil {
		t.Fatalf("Export() error = %v", err)
	}
	if len(exp.Flows) != 1 || exp.TotalWritten == 0 {
		t.Fatalf("unexpected Export() result: %+v", exp)
	}

	// 3. Status SYNCED
	st, err := svc.Status(StatusRequest{})
	if err != nil {
		t.Fatalf("Status() error = %v", err)
	}
	if st.Summary.Synced != 2 || st.Summary.Modified != 0 {
		t.Fatalf("expected 2 synced units, got %+v", st.Summary)
	}

	// 4. Local edit -> MODIFIED
	workerPath := filepath.Join(flowsDir, "Orders", "subflows", "Worker.robin")
	editedWorker := "UIAutomation.Click.Click Element: appmask['AppWindow']['OkBtn']\nSET done TO True\n"
	if err := os.WriteFile(workerPath, []byte(editedWorker), 0o644); err != nil {
		t.Fatalf("edit Worker.robin: %v", err)
	}
	st, err = svc.Status(StatusRequest{})
	if err != nil {
		t.Fatalf("Status() after edit error = %v", err)
	}
	if st.Summary.Modified != 1 {
		t.Fatalf("expected 1 modified unit, got %+v", st.Summary)
	}

	// 5. Clip modified unit -> writes to fake clipboard with ControlRepository header
	clipRep, err := svc.Clip(ClipRequest{Flow: "Orders"})
	if err != nil {
		t.Fatalf("Clip() error = %v", err)
	}
	if !clipRep.Copied || len(clipRep.Units) != 1 {
		t.Fatalf("unexpected Clip() report: %+v", clipRep)
	}
	if !strings.Contains(clip.text, "# [ControlRepository][PowerAutomateDesktop]") || !strings.Contains(clip.text, "OkBtn") {
		t.Fatalf("clipboard payload missing ControlRepository/OkBtn: %s", clip.text)
	}

	// 6. PAD changes simultaneously -> CONFLICT, non-forced Export preserves local edit
	padScript := `SET x TO 2
CALL Worker

FUNCTION Worker GLOBAL
    SET padSide TO True
END FUNCTION
`
	writePData(padScript)
	st, err = svc.Status(StatusRequest{})
	if err != nil {
		t.Fatalf("Status() conflict error = %v", err)
	}
	if st.Summary.Conflict != 1 {
		t.Fatalf("expected 1 conflict, got %+v", st.Summary)
	}
	exp2, err := svc.Export(ExportRequest{})
	if err != nil {
		t.Fatalf("Export() conflict error = %v", err)
	}
	if exp2.TotalConflicts != 1 {
		t.Fatalf("expected 1 conflict preserved, got %+v", exp2)
	}
	afterBytes, _ := os.ReadFile(workerPath)
	if !strings.Contains(string(afterBytes), "SET done TO True") {
		t.Fatalf("local edit was overwritten: %q", string(afterBytes))
	}

	// 7. Bootstrap stubs missing UI control cleanly
	missingWorker := "UIAutomation.Click.Click Element: appmask['NewWin']['SaveBtn']\nSET ok TO True\n"
	if err := os.WriteFile(workerPath, []byte(missingWorker), 0o644); err != nil {
		t.Fatalf("write missingWorker: %v", err)
	}
	bootRep, err := svc.Clip(ClipRequest{Flow: "Orders", Unit: "Worker", Bootstrap: true, DryRun: true})
	if err != nil {
		t.Fatalf("Clip(bootstrap) error = %v", err)
	}
	if bootRep.Copied || bootRep.Checklist == nil || len(bootRep.Units[0].Result.StubbedLines) != 1 {
		t.Fatalf("unexpected bootstrap report: %+v", bootRep)
	}
	if !strings.Contains(bootRep.Units[0].Result.Payload, "# TODO_CAPTURE_UI") {
		t.Fatalf("expected TODO_CAPTURE_UI comment in payload: %s", bootRep.Units[0].Result.Payload)
	}

	// 8. Learn merges new control + connection and regenerates summary
	clip.text = `SET a TO 1

# [ControlRepository][PowerAutomateDesktop]

{
  "ControlRepositorySymbols": [
    {
      "IgnoreImagesOnSerialization": false,
      "Name": "appmask",
      "ImportMetadata": { "DisplayName": "Local computer", "ConnectionString": "", "Type": "Local", "DesktopType": "local" },
      "Repository": "{\"Version\":1,\"Screens\":[{\"Name\":\"NewWin\",\"ElementTypeName\":\"Window\",\"Controls\":[{\"Name\":\"SaveBtn\",\"ElementTypeName\":\"Button\",\"Selectors\":[]}]}]}"
    }
  ],
  "ImageRepositorySymbol": { "Name": "imgrepo", "ImportMetadata": {}, "Repository": "" },
  "ConnectionReferences": [
    {
      "ConnectorId": "/providers/Microsoft.PowerApps/apis/shared_office365",
      "DisplayName": "Office 365 Outlook",
      "InternalId": "conn-guid-123",
      "IsDisabled": false,
      "LogicalName": "new_o365",
      "IsEmbedded": false,
      "ConnectionName": "conn-name",
      "ConnectionDisplayName": "bot@example.com"
    }
  ]
}
`
	learnRep, err := svc.Learn(LearnRequest{Flow: "Orders"})
	if err != nil {
		t.Fatalf("Learn() error = %v", err)
	}
	if learnRep.ConnectionsLearned != 1 || learnRep.ScreensAdded != 1 || learnRep.ControlsAdded != 1 || !learnRep.SummaryUpdated {
		t.Fatalf("unexpected Learn() report: %+v", learnRep)
	}

	// Verify learned control is now resolvable without bootstrap.
	if _, err := svc.Clip(ClipRequest{Flow: "Orders", Unit: "Worker", DryRun: true}); err != nil {
		t.Fatalf("Clip() after Learn() should resolve SaveBtn, got error: %v", err)
	}

	// 9. Connections + Aliases
	conns, err := svc.Connections(ConnectionsRequest{})
	if err != nil {
		t.Fatalf("Connections() error = %v", err)
	}
	if len(conns) != 1 || conns[0].InternalID != "conn-guid-123" {
		t.Fatalf("unexpected Connections(): %+v", conns)
	}

	if _, err := svc.SetAlias(AliasSetRequest{GUID: flowID, Name: "Pedidos", Local: true}); err != nil {
		t.Fatalf("SetAlias() error = %v", err)
	}
	aliases, err := svc.ListAliases(AliasListRequest{Local: true})
	if err != nil {
		t.Fatalf("ListAliases() error = %v", err)
	}
	if len(aliases.Aliases) != 1 || aliases.Aliases[0].Name != "Pedidos" {
		t.Fatalf("unexpected ListAliases(): %+v", aliases)
	}

	// 10. RenameFlow renames folder, updates flow.meta.json & flow.summary.md, and saves global alias.
	ren, err := svc.RenameFlow(RenameFlowRequest{Flow: "Orders", NewName: "D365 - Pedidos - v3"})
	if err != nil {
		t.Fatalf("RenameFlow() error = %v", err)
	}
	if ren.FolderName != "D365 - Pedidos - v3" || ren.FlowID != flowID || ren.AliasPath == "" {
		t.Fatalf("unexpected RenameFlowReport: %+v", ren)
	}
	if _, err := os.Stat(filepath.Join(flowsDir, "D365 - Pedidos - v3", "Main.robin")); err != nil {
		t.Fatalf("renamed flow folder missing Main.robin: %v", err)
	}
	if sumBytes, err := os.ReadFile(filepath.Join(flowsDir, "D365 - Pedidos - v3", "flow.summary.md")); err != nil || !strings.Contains(string(sumBytes), "# D365 - Pedidos - v3") {
		t.Fatalf("flow.summary.md not updated after rename: err=%v content=%q", err, string(sumBytes))
	}
	globalAliases, err := svc.ListAliases(AliasListRequest{Local: false})
	if err != nil || len(globalAliases.Aliases) != 1 || globalAliases.Aliases[0].Name != "D365 - Pedidos - v3" {
		t.Fatalf("expected global alias persisted by RenameFlow, got: %+v err=%v", globalAliases, err)
	}
}

func TestClipCopiesDespiteValidationIssues(t *testing.T) {
	flowsDir := t.TempDir()
	flowDir := filepath.Join(flowsDir, "Demo")
	if err := os.MkdirAll(flowDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	for _, tc := range []struct {
		name, code, want string
	}{
		{"syntax error", "IF x = 1 THEN\nSET y TO 2\n", "1 error"},
		{"missing control", "UIAutomation.Click.Click Element: appmask['Other']['Missing']\n", "1 missing ref"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(filepath.Join(flowDir, "Main.robin"), []byte(tc.code), 0o644); err != nil {
				t.Fatalf("write Main: %v", err)
			}
			clip := &fakeClipboard{}
			svc := New(Options{FlowsDir: flowsDir, WorkspaceDirs: []string{t.TempDir()}, Clipboard: clip})
			rep, err := svc.Clip(ClipRequest{Flow: "Demo", Unit: "Main"})
			if err != nil {
				t.Fatalf("Clip() error = %v", err)
			}
			if !rep.Copied || len(rep.Units) != 1 {
				t.Fatalf("expected one copied unit, got %+v", rep)
			}
			if got := rep.Units[0].Result.IssueSummary(); got != tc.want {
				t.Fatalf("IssueSummary() = %q, want %q", got, tc.want)
			}
			firstLine, _, _ := strings.Cut(tc.code, "\n")
			if !strings.Contains(clip.text, firstLine) {
				t.Fatalf("clipboard missing unit code: %q", clip.text)
			}
		})
	}
}
