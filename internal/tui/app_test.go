package tui

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/Khaym03/padc/internal/config"
	"github.com/Khaym03/padc/internal/service"
	"github.com/Khaym03/padc/internal/tui/views"
)

func key(s string) tea.KeyPressMsg {
	switch s {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	default:
		r := []rune(s)
		return tea.KeyPressMsg{Text: s, Code: r[0]}
	}
}

func TestAppNavigationChordsOverlaysAndConfigHotReload(t *testing.T) {
	root := t.TempDir()
	flowsDir := filepath.Join(root, "flows")
	flowDir := filepath.Join(flowsDir, "Demo")
	if err := os.MkdirAll(filepath.Join(flowDir, ".pad"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(flowDir, "Main.robin"), []byte("SET A TO 1\n"), 0o644); err != nil {
		t.Fatalf("write Main: %v", err)
	}

	cfgPath := filepath.Join(root, "config.toml")
	cfg := config.Default()
	cfg.FlowsDir = flowsDir
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatalf("save cfg: %v", err)
	}

	svc := service.New(service.Options{
		FlowsDir:      flowsDir,
		WorkspaceDirs: []string{filepath.Join(root, "empty-ws")},
		KBCacheDir:    filepath.Join(root, "kb"),
	})

	app := NewApp(svc, cfg, cfgPath)
	app.Update(tea.WindowSizeMsg{Width: 120, Height: 36})

	// View() returns declarative AltScreen view.
	v := app.View()
	if !v.AltScreen || !strings.Contains(v.Content, "padc") {
		t.Fatalf("unexpected initial View(): alt=%v content=%q", v.AltScreen, v.Content)
	}

	// Switch tabs 1..4.
	for _, tc := range []struct {
		k   string
		tab Tab
	}{
		{"2", TabCheck},
		{"3", TabKB},
		{"4", TabConnections},
		{"1", TabFlows},
	} {
		app.Update(key(tc.k))
		if app.tab != tc.tab {
			t.Fatalf("key %q -> tab %v, want %v", tc.k, app.tab, tc.tab)
		}
	}

	// Chord hint appears in bottom bar while pending.
	app.Update(key("y"))
	if !strings.Contains(app.View().Content, "bootstrap") {
		t.Fatalf("expected pending y chord hint in View()")
	}
	app.Update(key("esc"))

	// Help overlay opens & closes.
	app.Update(key("?"))
	if app.overlay != overlayHelp || !strings.Contains(app.View().Content, "padc Keybindings") {
		t.Fatal("expected help overlay to open")
	}
	if h := lipgloss.Height(app.View().Content); h > 36 {
		t.Fatalf("help overlay makes the view %d lines tall, want at most 36", h)
	}
	app.Update(key("esc"))
	if app.overlay != overlayNone {
		t.Fatal("expected help overlay to close")
	}

	// Command Palette opens & closes.
	app.Update(key(":"))
	if app.overlay != overlayPalette || !strings.Contains(app.View().Content, "Command Palette") {
		t.Fatal("expected command palette to open")
	}
	app.Update(key("esc"))

	// Density cycling persists to config.toml.
	app.Update(key("D"))
	reloaded, err := config.Load(cfgPath)
	if err != nil {
		t.Fatalf("reload cfg: %v", err)
	}
	if reloaded.Density != "comfortable" {
		t.Fatalf("expected persisted density comfortable, got %q", reloaded.Density)
	}

	// Hot-reload external config.toml update.
	reloaded.Theme = "tokyo-night"
	time.Sleep(20 * time.Millisecond)
	if err := config.Save(cfgPath, reloaded); err != nil {
		t.Fatalf("save updated cfg: %v", err)
	}
	app.Update(watchTickMsg{at: time.Now()})
	if app.cfg.Theme != "tokyo-night" {
		t.Fatalf("expected hot-reloaded theme tokyo-night, got %q", app.cfg.Theme)
	}

	// Two-level flow drill-in & back navigation via Backspace / Enter / Esc.
	stRep, _ := svc.Status(service.StatusRequest{OutDir: flowsDir})
	app.Update(refreshDoneMsg{status: &stRep})
	if app.flows.InFlowList() || app.flows.ActiveFlow() != "Demo" {
		t.Fatalf("expected single flow Demo auto-selected, got inList=%v active=%q", app.flows.InFlowList(), app.flows.ActiveFlow())
	}
	app.Update(key("backspace"))
	if !app.flows.InFlowList() {
		t.Fatal("expected Backspace to return to Projects / Flows list")
	}
	app.Update(key("enter"))
	if app.flows.InFlowList() || app.flows.ActiveFlow() != "Demo" {
		t.Fatalf("expected Enter to drill into Demo, got inList=%v active=%q", app.flows.InFlowList(), app.flows.ActiveFlow())
	}
	app.Update(key("esc"))
	if !app.flows.InFlowList() {
		t.Fatal("expected Esc to return to Projects / Flows list")
	}

	// Rename modal via 'r' -> type new name -> Enter -> executes RenameFlow cmd cleanly.
	app.Update(key("r"))
	if app.overlay != overlayInput || !strings.Contains(app.View().Content, "Rename / Alias Project") {
		t.Fatal("expected rename input modal to open on 'r'")
	}
	app.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	for _, ch := range []string{"P", "e", "d", "i", "d", "o", "s"} {
		app.Update(key(ch))
	}
	_, cmd := app.Update(key("enter"))
	if app.overlay != overlayNone || cmd == nil {
		t.Fatalf("expected rename submit to close overlay and return tea.Cmd, overlay=%v cmd=%v", app.overlay, cmd)
	}
	resMsg := cmd()
	app.Update(resMsg)
	if _, err := os.Stat(filepath.Join(flowsDir, "Pedidos", "Main.robin")); err != nil {
		t.Fatalf("expected renamed flow dir Pedidos on disk: %v", err)
	}

	// Verify flow.io.json variables and planned subflows appear as steps next to the code.
	ioJSON := `{"inputs":[{"name":"InDemo","data_type":"Text","optional":true,"default_value":"abc","description":"Demo input"}],"outputs":[{"name":"OutDemo","data_type":"Number","optional":false,"description":"Demo output"}],"subflows":[{"name":"SF_Demo","description":"Demo subflow"}]}`
	if err := os.WriteFile(filepath.Join(flowsDir, "Pedidos", service.FlowIOFileName), []byte(ioJSON), 0o644); err != nil {
		t.Fatalf("write flow.io.json: %v", err)
	}
	ioRep, err := svc.FlowIO(service.FlowIORequest{OutDir: flowsDir})
	if err != nil {
		t.Fatalf("FlowIO: %v", err)
	}
	stRep, _ = svc.Status(service.StatusRequest{OutDir: flowsDir})
	app.Update(refreshDoneMsg{status: &stRep, ioReport: &ioRep})
	app.Update(key("1"))
	if app.flows.InFlowList() {
		app.Update(key("enter"))
	}
	rendered := app.View().Content
	for _, want := range []string{"InDemo", "OutDemo", "SF_Demo", "Main"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected %s in the Flow tab:\n%s", want, rendered)
		}
	}
}

type fakeClipboard struct{ text string }

func (f *fakeClipboard) ReadText() (string, error) { return f.text, nil }

func (f *fakeClipboard) WriteText(text string) error {
	f.text = text
	return nil
}

func TestYankClipsUnitWithErrorsAndWarns(t *testing.T) {
	root := t.TempDir()
	flowsDir := filepath.Join(root, "flows")
	if err := os.MkdirAll(filepath.Join(flowsDir, "Demo"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(flowsDir, "Demo", "Main.robin"), []byte("IF x = 1 THEN\n"), 0o644); err != nil {
		t.Fatalf("write Main: %v", err)
	}
	clip := &fakeClipboard{}
	svc := service.New(service.Options{
		FlowsDir:      flowsDir,
		WorkspaceDirs: []string{filepath.Join(root, "empty-ws")},
		Clipboard:     clip,
	})
	cfg := config.Default()
	cfg.FlowsDir = flowsDir
	app := NewApp(svc, cfg, "")
	stRep, err := svc.Status(service.StatusRequest{OutDir: flowsDir})
	if err != nil {
		t.Fatalf("Status: %v", err)
	}
	app.Update(refreshDoneMsg{status: &stRep})

	app.Update(key("y"))
	_, cmd := app.Update(key("y"))
	if cmd == nil {
		t.Fatal("expected yy to return a clip command")
	}
	app.Update(cmd())
	if !strings.Contains(clip.text, "IF x = 1 THEN") {
		t.Fatalf("unit with errors was not copied: %q", clip.text)
	}
	if app.flashKind != flashWarning || app.flashText != "clipped Demo / Main · ⚠ 1 error" {
		t.Fatalf("unexpected flash: kind=%v text=%q", app.flashKind, app.flashText)
	}
}

// Walks a new flow the way a user would: Enter until done, save in PAD, then e to confirm.
func TestEnterCopiesEveryStepAndExportConfirms(t *testing.T) {
	root := t.TempDir()
	wsDir := filepath.Join(root, "ws")
	flowsDir := filepath.Join(root, "flows")
	flowID := "11111111-2222-3333-4444-555555555555"
	savePAD := func(script string) {
		t.Helper()
		raw, err := json.Marshal(map[string]any{
			"FlowId": flowID, "FlowName": "Demo",
			"SerializedProject": map[string]any{"Script": script},
		})
		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		dir := filepath.Join(wsDir, flowID, "h1")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "pData"), []byte(base64.StdEncoding.EncodeToString(raw)), 0o644); err != nil {
			t.Fatalf("write pData: %v", err)
		}
	}
	savePAD("SET A TO 1\n")

	clip := &fakeClipboard{}
	svc := service.New(service.Options{
		FlowsDir:      flowsDir,
		WorkspaceDirs: []string{wsDir},
		KBCacheDir:    filepath.Join(root, "kb"),
		Clipboard:     clip,
	})
	if _, err := svc.Export(service.ExportRequest{}); err != nil {
		t.Fatalf("Export: %v", err)
	}
	demo := filepath.Join(flowsDir, "Demo")
	for rel, body := range map[string]string{
		"Main.robin":            "CALL Worker\n",
		"subflows/Worker.robin": "SET B TO 2\n",
		service.FlowIOFileName:  `{"inputs":[{"name":"InPath","data_type":"Text","description":"Path"}]}`,
	} {
		path := filepath.Join(demo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatalf("write %s: %v", rel, err)
		}
	}

	cfg := config.Default()
	cfg.FlowsDir = flowsDir
	app := NewApp(svc, cfg, "")
	app.Update(app.refreshAllCmd("")())

	press := func(k string) {
		t.Helper()
		_, cmd := app.Update(key(k))
		if cmd == nil {
			t.Fatalf("%s returned no command", k)
		}
		_, follow := app.Update(cmd())
		if follow != nil {
			app.Update(follow())
		}
	}
	for _, want := range []string{"InPath", "InPath", "Path", "Worker", "SET B TO 2", "CALL Worker"} {
		press("enter")
		if !strings.HasPrefix(clip.text, want) {
			t.Fatalf("clipboard = %q, want prefix %q", clip.text, want)
		}
	}
	if !strings.Contains(app.flashText, "all copied") {
		t.Fatalf("expected completion hint, got %q", app.flashText)
	}

	savePAD("@INPUT InPath : { 'Description': 'Path', 'FriendlyName': 'InPath', 'Type': 'String', 'IsOptional': False }\nCALL Worker\n\nFUNCTION Worker GLOBAL\n    SET B TO 2\nEND FUNCTION\n")
	press("e")
	if got := app.View().Content; !strings.Contains(got, "Demo · up to date") {
		t.Fatalf("expected every step confirmed after export:\n%s", got)
	}
}

func TestTabWalksStepValuesInOrder(t *testing.T) {
	root := t.TempDir()
	flowsDir := filepath.Join(root, "flows")
	demo := filepath.Join(flowsDir, "Demo")
	if err := os.MkdirAll(filepath.Join(demo, "subflows"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(demo, "subflows", "Worker.robin"), []byte("SET B TO 2\n"), 0o644); err != nil {
		t.Fatalf("write Worker: %v", err)
	}
	clip := &fakeClipboard{}
	svc := service.New(service.Options{FlowsDir: flowsDir, WorkspaceDirs: []string{filepath.Join(root, "ws")}, Clipboard: clip})
	cfg := config.Default()
	cfg.FlowsDir = flowsDir
	app := NewApp(svc, cfg, "")
	// Modified subflows shortcut straight to their code from the list.
	status := &service.StatusReport{Flows: []service.FlowStatus{{
		FlowName: "Demo", Dir: demo,
		Units: []service.UnitStatus{{Name: "Worker", RelPath: "subflows/Worker.robin", State: service.StateModified}},
	}}}
	ioRep := &service.FlowIOReport{Flows: []service.FlowIOContract{{
		FlowName: "Demo",
		Subflows: []service.IOSubflow{{Name: "Worker", InputParams: []string{"User"}, State: service.StateSynced}},
	}}}
	app.Update(refreshDoneMsg{status: status, ioReport: ioRep})

	field := func() string {
		f, _, _ := app.flows.SelectedField()
		return f.Label
	}
	if field() != "Code" {
		t.Fatalf("list shortcut = %q, want Code", field())
	}
	for _, enterPane := range []string{"tab", "l"} {
		app.Update(key(enterPane))
		for i, want := range []string{"Name", "Input", "Code"} {
			if i > 0 {
				app.Update(key("tab"))
			}
			if app.focus != views.FocusRight || field() != want {
				t.Fatalf("%s: stop %d = %q (focus %v), want %q", enterPane, i, field(), app.focus, want)
			}
		}
		app.Update(key("tab"))
		if app.focus != views.FocusLeft || field() != "Code" {
			t.Fatalf("%s: Tab after the last value should return to the list, got focus %v field %q", enterPane, app.focus, field())
		}
	}

	// Copy what is needed along the way.
	app.Update(key("tab"))
	_, cmd := app.Update(key("enter"))
	app.Update(cmd())
	if clip.text != "Worker" || field() != "Input" {
		t.Fatalf("clipboard = %q, field = %q; want Worker then Input", clip.text, field())
	}
	// A refresh must not lose the position.
	app.Update(refreshDoneMsg{status: status, ioReport: ioRep})
	if field() != "Input" {
		t.Fatalf("refresh moved the field to %q", field())
	}
}
