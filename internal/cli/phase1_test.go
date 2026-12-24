package cli

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Khaym03/padc/internal/config"
	"github.com/Khaym03/padc/internal/service"
)

type memClipboard struct {
	text string
}

func (m *memClipboard) ReadText() (string, error) {
	if m.text == "" {
		return "", errors.New("empty clipboard")
	}
	return m.text, nil
}

func (m *memClipboard) WriteText(text string) error {
	m.text = text
	return nil
}

func TestPhase1EndToEndCLI(t *testing.T) {
	root := t.TempDir()
	wsDir := filepath.Join(root, "ws")
	flowsDir := filepath.Join(root, "flows")
	homeDir := filepath.Join(root, "home")
	clip := &memClipboard{}

	flowID := "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	payload := map[string]any{
		"FlowId":   flowID,
		"FlowName": "Invoices",
		"SerializedProject": map[string]any{
			"Script": "SET x TO 1\nCALL Sub\n\nFUNCTION Sub GLOBAL\n    UIAutomation.Click.Click Element: appmask['Win']['Btn']\nEND FUNCTION\n",
			"ControlRepos": map[string]string{
				"controlRepo.appmask": `{"Version":1,"Screens":[{"Name":"Win","ElementTypeName":"Window","Controls":[{"Name":"Btn","ElementTypeName":"Button","Selectors":[]}]}]}`,
			},
		},
	}
	raw, _ := json.Marshal(payload)
	snapDir := filepath.Join(wsDir, flowID, "h1")
	if err := os.MkdirAll(snapDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(snapDir, "pData"), []byte(base64.StdEncoding.EncodeToString(raw)), 0o644); err != nil {
		t.Fatalf("write pData: %v", err)
	}

	factory := func(_ config.Config, ov serviceOverrides) *service.Service {
		out := flowsDir
		if ov.outDir != "" {
			out = ov.outDir
		}
		return service.New(service.Options{
			FlowsDir:              out,
			WorkspaceDirs:         []string{wsDir},
			GlobalNamesPath:       filepath.Join(homeDir, "names.json"),
			LocalNamesPath:        filepath.Join(root, "padc.names.json"),
			GlobalConnectionsPath: filepath.Join(homeDir, "connections.json"),
			LocalConnectionsPath:  filepath.Join(root, "padc.connections.json"),
			Clipboard:             clip,
		})
	}

	runCLI := func(stdin string, args ...string) (int, string, string) {
		t.Helper()
		var stdout, stderr bytes.Buffer
		code := executeWithOptions(args, &Options{
			In:             strings.NewReader(stdin),
			Out:            &stdout,
			Err:            &stderr,
			ServiceFactory: factory,
		})
		return code, stdout.String(), stderr.String()
	}

	// Usage errors -> exit code 2
	if code, _, _ := runCLI("", "clip", "--json"); code != ExitUsage {
		t.Fatalf("clip without args exit = %d, want %d", code, ExitUsage)
	}
	if code, _, _ := runCLI("", "alias", "only-one-arg", "--json"); code != ExitUsage {
		t.Fatalf("alias with 1 arg exit = %d, want %d", code, ExitUsage)
	}

	// list --json
	code, out, errOut := runCLI("", "list", "--json")
	if code != ExitOK || !json.Valid([]byte(out)) || strings.Contains(out, "\x1b") {
		t.Fatalf("list --json failed: code=%d out=%q err=%q", code, out, errOut)
	}

	// export --json
	code, out, errOut = runCLI("", "export", "--json")
	if code != ExitOK || !json.Valid([]byte(out)) || strings.Contains(out, "\x1b") {
		t.Fatalf("export --json failed: code=%d out=%q err=%q", code, out, errOut)
	}

	// status --json
	code, out, errOut = runCLI("", "status", "--json")
	if code != ExitOK || !json.Valid([]byte(out)) || !strings.Contains(out, `"synced": 2`) {
		t.Fatalf("status --json failed: code=%d out=%q err=%q", code, out, errOut)
	}

	// clip --json
	code, out, errOut = runCLI("", "clip", "Invoices", "Sub", "--json")
	if code != ExitOK || !json.Valid([]byte(out)) || !strings.Contains(out, `"copied": true`) {
		t.Fatalf("clip --json failed: code=%d out=%q err=%q", code, out, errOut)
	}
	if !strings.Contains(clip.text, "# [ControlRepository][PowerAutomateDesktop]") {
		t.Fatalf("clipboard missing header: %q", clip.text)
	}

	// clip --bootstrap --stdout on unit referencing missing control
	subPath := filepath.Join(flowsDir, "Invoices", "subflows", "Sub.robin")
	if err := os.WriteFile(subPath, []byte("UIAutomation.Click.Click Element: appmask['Other']['Missing']\nSET ok TO True\n"), 0o644); err != nil {
		t.Fatalf("write sub: %v", err)
	}
	// Without --bootstrap the unit is still copied; findings go to stderr as warnings.
	code, out, errOut = runCLI("", "clip", "Invoices", "Sub")
	if code != ExitOK || !strings.Contains(out, "Copied Invoices / Sub") || !strings.Contains(clip.text, "['Missing']") {
		t.Fatalf("clip with missing ref failed: code=%d out=%q err=%q", code, out, errOut)
	}
	if !strings.Contains(errOut, "1 missing ref") || !strings.Contains(errOut, "[control]") {
		t.Fatalf("expected missing ref warning on stderr, got %q", errOut)
	}
	code, out, errOut = runCLI("", "clip", "Invoices", "Sub", "--force", "--json")
	if code != ExitOK || !json.Valid([]byte(out)) || !strings.Contains(out, `"missing_controls"`) || errOut != "" {
		t.Fatalf("clip --force --json failed: code=%d out=%q err=%q", code, out, errOut)
	}

	code, out, errOut = runCLI("", "clip", "Invoices", "Sub", "--bootstrap", "--stdout")
	if code != ExitOK || !strings.Contains(out, "# TODO_CAPTURE_UI") {
		t.Fatalf("clip --bootstrap --stdout failed: code=%d out=%q err=%q", code, out, errOut)
	}

	// learn --stdin --json
	clipPayload := `SET a TO 1

# [ControlRepository][PowerAutomateDesktop]

{"ControlRepositorySymbols":[],"ImageRepositorySymbol":{"Name":"imgrepo","ImportMetadata":{},"Repository":""},"ConnectionReferences":[{"ConnectorId":"/providers/Microsoft.PowerApps/apis/shared_mail","DisplayName":"Mail","InternalId":"c-1","IsDisabled":false,"LogicalName":"mail_ref","IsEmbedded":false,"ConnectionName":"mail","ConnectionDisplayName":"me@example.com"}]}
`
	code, out, errOut = runCLI(clipPayload, "learn", "Invoices", "--stdin", "--json")
	if code != ExitOK || !json.Valid([]byte(out)) || !strings.Contains(out, `"connections_learned": 1`) {
		t.Fatalf("learn --stdin --json failed: code=%d out=%q err=%q", code, out, errOut)
	}

	// connections --json
	code, out, errOut = runCLI("", "connections", "--json")
	if code != ExitOK || !json.Valid([]byte(out)) || !strings.Contains(out, `"c-1"`) {
		t.Fatalf("connections --json failed: code=%d out=%q err=%q", code, out, errOut)
	}

	// alias set & list --local --json
	code, out, errOut = runCLI("", "alias", flowID, "Facturas", "--local", "--json")
	if code != ExitOK || !json.Valid([]byte(out)) || !strings.Contains(out, `"Facturas"`) {
		t.Fatalf("alias set failed: code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, errOut = runCLI("", "alias", "--local", "--json")
	if code != ExitOK || !json.Valid([]byte(out)) || !strings.Contains(out, `"Facturas"`) {
		t.Fatalf("alias list failed: code=%d out=%q err=%q", code, out, errOut)
	}

	// rename --json
	code, out, errOut = runCLI("", "rename", "Invoices", "Facturas Prod", "--json")
	if code != ExitOK || !json.Valid([]byte(out)) || !strings.Contains(out, `"Facturas Prod"`) {
		t.Fatalf("rename failed: code=%d out=%q err=%q", code, out, errOut)
	}
}
