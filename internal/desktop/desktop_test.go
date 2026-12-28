package desktop

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"
	"github.com/wailsapp/wails/v3/pkg/updater/providers/github"

	"github.com/Khaym03/padc/internal/config"
	"github.com/Khaym03/padc/internal/hotkey"
	"github.com/Khaym03/padc/internal/service"
)

const (
	ordersID = "11111111-2222-3333-4444-555555555555"
	otherID  = "99999999-2222-3333-4444-555555555555"
	script   = "CALL Save\nFUNCTION Save GLOBAL\n    SET A TO 1\nEND FUNCTION\n"
)

type clipboard struct{ text string }

func (c *clipboard) ReadText() (string, error)   { return c.text, nil }
func (c *clipboard) WriteText(text string) error { c.text = text; return nil }

type noHost struct{}

func (noHost) PickFolder(string, string) (string, error) { return "", nil }
func (noHost) SaveFile(string, string) (string, error)   { return "", nil }
func (noHost) OpenURL(string) error                      { return nil }
func (noHost) OpenFolder(string) error                   { return nil }

type fixture struct {
	t      *testing.T
	api    *API
	padDir string
	clip   *clipboard

	mu     sync.Mutex
	events []Snapshot
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	root := t.TempDir()
	f := &fixture{t: t, padDir: filepath.Join(root, "pad"), clip: &clipboard{}}
	cfg := config.Default()
	cfg.FlowsDir = filepath.Join(root, "flows")
	cfgPath := filepath.Join(root, "config.toml")
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	api, err := New(Options{
		ConfigPath:      cfgPath,
		PreferencesPath: filepath.Join(root, "preferences.toml"),
		Service: service.Options{
			WorkspaceDirs:         []string{f.padDir},
			GlobalNamesPath:       filepath.Join(root, "names.json"),
			GlobalConnectionsPath: filepath.Join(root, "conns.json"),
			Clipboard:             f.clip,
		},
		Emit: func(name string, data any) {
			if snap, ok := data.(Snapshot); ok {
				f.mu.Lock()
				f.events = append(f.events, snap)
				f.mu.Unlock()
			}
		},
	}, noHost{}, NewUpdates(nil, "dev"))
	if err != nil {
		t.Fatal(err)
	}
	f.api = api
	return f
}

func (f *fixture) savePAD(id, name, script string) {
	f.t.Helper()
	raw, err := json.Marshal(map[string]any{
		"FlowId": id, "FlowName": name, "SerializedProject": map[string]any{"Script": script},
	})
	if err != nil {
		f.t.Fatal(err)
	}
	dir := filepath.Join(f.padDir, id, "hash")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pData"), []byte(base64.StdEncoding.EncodeToString(raw)), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) step(name string) Step {
	f.t.Helper()
	for _, fl := range f.api.Start().Snapshot.Flows {
		for _, s := range fl.Steps {
			if s.Name == name {
				return s
			}
		}
	}
	f.t.Fatalf("step %q not found in %+v", name, f.api.Start().Snapshot)
	return Step{}
}

func (f *fixture) edit(rel, code string) {
	f.t.Helper()
	dir := f.api.Start().Snapshot.Flows[0].Dir
	if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(rel)), []byte(code), 0o644); err != nil {
		f.t.Fatal(err)
	}
	f.api.Refresh()
}

func (f *fixture) copyAll(s Step) {
	f.t.Helper()
	for i := s.Start; i >= 0; {
		res, err := f.api.CopyField(s.Key, i, false)
		if err != nil {
			f.t.Fatal(err)
		}
		i = res.Next
	}
}

func TestStepLifecycle(t *testing.T) {
	f := newFixture(t)
	f.savePAD(ordersID, "Orders", script)
	f.api.Refresh()

	snap := f.api.Start().Snapshot
	if len(snap.Flows) != 0 || len(snap.Detected) != 1 || snap.Detected[0].Added {
		t.Fatalf("a detected flow must wait for the user to add it: %+v", snap)
	}
	if _, err := f.api.AddFlow(ordersID, ""); err != nil {
		t.Fatal(err)
	}
	if s := f.step("Save"); s.Pending || s.State != service.StateSynced {
		t.Fatalf("just added: %+v", s)
	}

	f.edit("subflows/Save.robin", "SET A TO 2")
	if s := f.step("Save"); !s.Pending || s.Copied {
		t.Fatalf("after the AI edit: %+v", s)
	}

	f.copyAll(f.step("Save"))
	if s := f.step("Save"); !s.Pending || !s.Copied || !strings.Contains(f.clip.text, "SET A TO 2") {
		t.Fatalf("after copying: %+v, clipboard %q", s, f.clip.text)
	}

	f.edit("subflows/Save.robin", "SET A TO 3\n")
	if s := f.step("Save"); s.Copied {
		t.Fatal("the AI changed the code after it was copied, but the step still says copied")
	}

	f.copyAll(f.step("Save"))
	f.savePAD(ordersID, "Orders", strings.Replace(script, "SET A TO 1", "SET A TO 3", 1))
	f.api.Refresh()
	if s := f.step("Save"); s.Pending || s.Copied || s.State != service.StateSynced {
		t.Fatalf("after pasting and saving in PAD: %+v", s)
	}
}

func TestPADChangesArriveWithoutTouchingLocalEdits(t *testing.T) {
	f := newFixture(t)
	f.savePAD(ordersID, "Orders", script)
	f.api.Refresh()
	if _, err := f.api.AddFlow(ordersID, ""); err != nil {
		t.Fatal(err)
	}

	f.savePAD(ordersID, "Orders", strings.Replace(script, "SET A TO 1", "SET A TO 5", 1))
	f.api.Refresh()
	if code, err := f.api.Code(f.step("Save").Key); err != nil || code != "SET A TO 5\n" {
		t.Fatalf("PAD's change did not arrive: %q, %v", code, err)
	}

	f.edit("subflows/Save.robin", "SET Mine TO 1\n")
	f.savePAD(ordersID, "Orders", strings.Replace(script, "SET A TO 1", "SET A TO 6", 1))
	f.api.Refresh()
	s := f.step("Save")
	if code, _ := f.api.Code(s.Key); s.State != service.StateConflict || code != "SET Mine TO 1\n" {
		t.Fatalf("local edit lost or conflict missed: %s %q", s.State, code)
	}
	if err := f.api.UsePAD(s.Key); err != nil {
		t.Fatal(err)
	}
	s = f.step("Save")
	if code, _ := f.api.Code(s.Key); s.State != service.StateSynced || code != "SET A TO 6\n" {
		t.Fatalf("after choosing PAD: %s %q", s.State, code)
	}
}

func TestFlowsWithTheSameNameDoNotShareAFolder(t *testing.T) {
	f := newFixture(t)
	f.savePAD(ordersID, "Orders", script)
	f.savePAD(otherID, "Orders", script)
	f.api.Refresh()
	for _, id := range []string{ordersID, otherID} {
		if _, err := f.api.AddFlow(id, ""); err != nil {
			t.Fatal(err)
		}
	}
	flows := f.api.Start().Snapshot.Flows
	if len(flows) != 2 || flows[0].Dir == flows[1].Dir || flows[0].ID == flows[1].ID {
		t.Fatalf("flows = %+v", flows)
	}
}

func TestRevisionOnlyGrowsWithRealChanges(t *testing.T) {
	f := newFixture(t)
	f.savePAD(ordersID, "Orders", script)
	f.api.Refresh()
	before := f.api.Start().Snapshot.Revision
	f.api.Refresh()
	f.api.Refresh()
	if got := f.api.Start().Snapshot.Revision; got != before {
		t.Errorf("revision went from %d to %d without changes", before, got)
	}
}

func TestRunNoticesChangesOnItsOwn(t *testing.T) {
	f := newFixture(t)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); Run(ctx, f.api) }()
	defer func() { cancel(); <-done }()

	waitFor := func(what string, ok func(Snapshot) bool) {
		t.Helper()
		for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			if ok(f.api.Start().Snapshot) {
				return
			}
		}
		t.Fatalf("timed out waiting for %s: %+v", what, f.api.Start().Snapshot)
	}

	// PAD's folder does not exist yet, as on a computer where PAD was never opened.
	f.savePAD(ordersID, "Orders", script)
	waitFor("the flow opened in PAD", func(s Snapshot) bool { return len(s.Detected) == 1 })
	if _, err := f.api.AddFlow(ordersID, ""); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(f.api.Start().Snapshot.Flows[0].Dir, "Main.robin")
	if err := os.WriteFile(path, []byte("CALL Save\nSET B TO 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitFor("the AI's edit", func(s Snapshot) bool { return len(s.Flows) == 1 && s.Flows[0].Pending == 1 })
}

func TestPreferencesReachTheService(t *testing.T) {
	f := newFixture(t)
	p := f.api.Start().Preferences
	if p.Onboarded || p.SubflowScope != config.ScopeGlobal {
		t.Fatalf("defaults = %+v", p)
	}
	f.savePAD(ordersID, "Orders", script)
	f.api.Refresh()
	if _, err := f.api.AddFlow(ordersID, ""); err != nil {
		t.Fatal(err)
	}
	f.edit("subflows/Fresh.robin", "SET B TO 1\n")
	if s := f.step("Fresh"); s.Scope != config.ScopeGlobal {
		t.Errorf("new subflow is %q", s.Scope)
	}
	p.SubflowScope = config.ScopeLocal
	if err := f.api.SavePreferences(p); err != nil {
		t.Fatal(err)
	}
	if s := f.step("Fresh"); s.Scope != config.ScopeLocal {
		t.Errorf("after choosing local, the new subflow is %q", s.Scope)
	}
	if s := f.step("Save"); s.Scope != config.ScopeGlobal {
		t.Errorf("the choice changed a subflow that PAD already has: %q", s.Scope)
	}
}

type fakeUpdater struct {
	release   *updater.Release
	checkErr  error
	downloads int
	restarts  int
}

func (u *fakeUpdater) Check(context.Context) (*updater.Release, error) { return u.release, u.checkErr }
func (u *fakeUpdater) DownloadAndInstall(context.Context) error        { u.downloads++; return nil }
func (u *fakeUpdater) Restart(context.Context) error                   { u.restarts++; return nil }

func withUpdates(t *testing.T, f *fixture, u Updater, version string) *API {
	t.Helper()
	api, err := New(f.api.engine.opts, noHost{}, NewUpdates(u, version))
	if err != nil {
		t.Fatal(err)
	}
	return api
}

func TestUpdateDownloadsAndWaitsForTheUser(t *testing.T) {
	f := newFixture(t)
	u := &fakeUpdater{release: &updater.Release{Version: "0.5.0"}}
	api := withUpdates(t, f, u, "v0.4.0")

	if err := api.RestartToUpdate(t.Context()); err == nil {
		t.Error("restarted with nothing downloaded")
	}
	api.updates.check(t.Context(), false)
	if s := api.updates.Status(); s.State != UpdateReady || s.Version != "0.5.0" || u.restarts != 0 {
		t.Fatalf("status = %+v, restarts = %d", s, u.restarts)
	}
	api.updates.check(t.Context(), false)
	if u.downloads != 1 {
		t.Errorf("downloaded %d times", u.downloads)
	}
	if err := api.RestartToUpdate(t.Context()); err != nil || u.restarts != 1 {
		t.Fatalf("restart: %v, %d", err, u.restarts)
	}

	// Reopened still on the old version: the swap failed, so do not offer the same restart forever.
	again := withUpdates(t, f, u, "v0.4.0")
	again.updates.check(t.Context(), false)
	if s := again.updates.Status(); s.State != UpdateFailed || u.downloads != 1 {
		t.Fatalf("after a failed swap: %+v, downloads = %d", s, u.downloads)
	}
	if s := again.CheckForUpdates(t.Context()); s.State != UpdateReady {
		t.Errorf("a manual retry gave %+v", s)
	}

	// Reopened on the new version: the note is cleared.
	done := withUpdates(t, f, u, "v0.5.0")
	if got := done.engine.preferences().UpdateAttempt; got != "" {
		t.Errorf("attempt %q was kept after a successful update", got)
	}
}

func TestUpdateIsQuietInTheBackground(t *testing.T) {
	f := newFixture(t)
	api := withUpdates(t, f, &fakeUpdater{checkErr: errors.New("offline")}, "0.4.0")
	api.updates.check(t.Context(), false)
	if s := api.updates.Status(); s.State != UpdateIdle {
		t.Errorf("background check without internet shows %+v", s)
	}
	if s := api.CheckForUpdates(t.Context()); s.State != UpdateFailed {
		t.Errorf("manual check without internet shows %+v", s)
	}
	for _, version := range []string{"dev", "v0.4.0-3-gabc123", "v0.4.0-dirty"} {
		if s := NewUpdates(&fakeUpdater{}, version).Status(); s.State != UpdateDisabled {
			t.Errorf("version %q is not a release but shows %+v", version, s)
		}
	}
}

func TestUpdateNeverPicksTheCLIOrTheInstaller(t *testing.T) {
	req := updater.CheckRequest{Platform: "windows", Arch: "amd64"}
	names := []string{
		"checksums.txt",
		"padc-0.5.0-windows-amd64.exe",
		"padc-0.5.0-x64.msi",
		"padc-desktop-0.5.0-windows-amd64-installer.exe",
		"padc-desktop-0.5.0-windows-arm64.exe",
	}
	var assets []github.ReleaseAsset
	for _, n := range names {
		assets = append(assets, github.ReleaseAsset{Name: n})
	}
	if i := matchAppAsset(req, assets); i != -1 {
		t.Fatalf("picked %q", names[i])
	}
	assets = append(assets, github.ReleaseAsset{Name: "padc-desktop-0.5.0-windows-amd64.exe"})
	if i := matchAppAsset(req, assets); i != len(names) {
		t.Fatalf("picked index %d, want the app", i)
	}
}

type fixedSource struct {
	updater.Provider
	rel *updater.Release
}

func (s fixedSource) Check(context.Context, updater.CheckRequest) (*updater.Release, error) {
	return s.rel, nil
}

func TestUpdateWithoutChecksumIsRejected(t *testing.T) {
	rel := &updater.Release{Version: "0.5.0"}
	if _, err := (verifiedSource{fixedSource{rel: rel}}).Check(t.Context(), updater.CheckRequest{}); err == nil {
		t.Error("accepted a release that cannot be verified")
	}
	rel.Verification = &updater.Verification{DigestAlgo: "sha256", Digest: []byte{1}}
	if got, err := (verifiedSource{fixedSource{rel: rel}}).Check(t.Context(), updater.CheckRequest{}); err != nil || got != rel {
		t.Errorf("rejected a verified release: %v", err)
	}
}

func TestStartCallsOnStart(t *testing.T) {
	f := newFixture(t)
	called := 0
	f.api.engine.opts.OnStart = func() { called++ }
	f.api.Start()
	if called != 1 {
		t.Fatalf("OnStart called %d times, want 1", called)
	}
}

func TestPreviewAndApplyAIResponse(t *testing.T) {
	f := newFixture(t)
	f.savePAD(ordersID, "Orders", script)
	f.api.Refresh()
	if _, err := f.api.AddFlow(ordersID, ""); err != nil {
		t.Fatal(err)
	}
	resp := "```robin file=\"subflows/NewFromAI.robin\"\nSET X TO 42\n```\n"
	prev, err := f.api.PreviewAIResponse("Orders", resp)
	if err != nil {
		t.Fatalf("PreviewAIResponse: %v", err)
	}
	if len(prev.Files) != 1 || prev.Files[0].Action != "create" {
		t.Fatalf("unexpected preview: %+v", prev)
	}
	res, err := f.api.ApplyAIResponse("Orders", resp)
	if err != nil {
		t.Fatalf("ApplyAIResponse: %v", err)
	}
	if res.Created != 1 {
		t.Fatalf("unexpected apply result: %+v", res)
	}
	found := false
	for _, fl := range f.api.engine.current().Flows {
		if fl.Name != "Orders" {
			continue
		}
		for _, s := range fl.Steps {
			if s.Name == "NewFromAI" {
				found = true
			}
		}
	}
	if !found {
		t.Fatalf("expected refreshed snapshot to contain NewFromAI step")
	}
}

func TestSnapshotPropagatesParamIssuesScopeChangedAndMistake(t *testing.T) {
	f := newFixture(t)
	localScript := "CALL SF_A\nCALL SF_B\nFUNCTION SF_A Src, OUTPUT Dest\n    SET A TO 1\nEND FUNCTION\nFUNCTION SF_B GLOBAL\n    SET B TO 2\nEND FUNCTION\n"
	f.savePAD(ordersID, "Orders", localScript)
	f.api.Refresh()
	if _, err := f.api.AddFlow(ordersID, ""); err != nil {
		t.Fatal(err)
	}

	// Declare SF_A with Dest mistakenly put in Inputs in PAD (here PAD has Dest in Outputs, so swap in flow.io.json)
	// and declare SF_B as local in flow.io.json while PAD has it global.
	f.edit(service.FlowIOFileName, `{
  "subflows": [
    {"name": "SF_A", "scope": "local", "inputs": ["Src", "Dest"], "outputs": []},
    {"name": "SF_B", "scope": "local"}
  ]
}`)
	// Locally edit SF_B so auto-export preserves it (conflict) when PAD receives SF_A's code in SF_B.
	f.edit("subflows/SF_B.robin", "SET B TO 99\n")
	// Paste SF_A's code into SF_B in PAD.
	f.savePAD(ordersID, "Orders", "CALL SF_A\nCALL SF_B\nFUNCTION SF_A Src, OUTPUT Dest\n    SET A TO 1\nEND FUNCTION\nFUNCTION SF_B GLOBAL\n    SET A TO 1\nEND FUNCTION\n")
	f.api.Refresh()

	sfA := f.step("SF_A")
	if sfA.ScopeChanged {
		t.Errorf("SF_A ScopeChanged = true, want false")
	}
	if sfA.CodeChanged {
		t.Errorf("SF_A CodeChanged = true, want false")
	}
	if len(sfA.ParamIssues) != 1 || sfA.ParamIssues[0].Kind != "swapped" || sfA.ParamIssues[0].Name != "Dest" {
		t.Fatalf("SF_A ParamIssues = %+v, want 1 swapped Dest", sfA.ParamIssues)
	}

	sfB := f.step("SF_B")
	if !sfB.ScopeChanged || sfB.PADScope != config.ScopeGlobal {
		t.Errorf("SF_B ScopeChanged=%v PADScope=%q, want true global", sfB.ScopeChanged, sfB.PADScope)
	}
	if sfB.Mistake == nil || sfB.Mistake.Kind != "wrong_unit" || sfB.Mistake.SourceUnit != "SF_A" {
		t.Fatalf("SF_B Mistake = %+v, want wrong_unit from SF_A", sfB.Mistake)
	}
}

type fakeHotkey struct {
	mu      sync.Mutex
	started int
	stopped int
	trigger func()
}

func (h *fakeHotkey) Supported() bool { return true }
func (h *fakeHotkey) Combo() string   { return hotkey.DefaultCombo }
func (h *fakeHotkey) Start(onTrigger func()) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.started++
	h.trigger = onTrigger
	return nil
}
func (h *fakeHotkey) Stop() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.stopped++
	h.trigger = nil
	return nil
}

func TestHotkeyLifecycleAndCleanup(t *testing.T) {
	f := newFixture(t)
	hk := &fakeHotkey{}
	var hotkeyEvents int
	var evMu sync.Mutex
	f.api.engine.opts.Hotkey = hk
	f.api.engine.opts.Emit = func(event string, _ any) {
		if event == EventHotkey {
			evMu.Lock()
			hotkeyEvents++
			evMu.Unlock()
		}
	}

	if got := f.api.Start().Hotkey; !got.Supported || got.Enabled || got.Combo != hotkey.DefaultCombo {
		t.Fatalf("initial hotkey status = %+v", got)
	}

	st, err := f.api.SetHotkey(true)
	if err != nil || !st.Enabled {
		t.Fatalf("SetHotkey(true) = (%+v, %v)", st, err)
	}
	hk.mu.Lock()
	tr := hk.trigger
	hk.mu.Unlock()
	if tr == nil {
		t.Fatal("expected trigger callback to be registered")
	}
	tr()
	evMu.Lock()
	gotEvents := hotkeyEvents
	evMu.Unlock()
	if gotEvents != 1 {
		t.Fatalf("hotkeyEvents = %d, want 1", gotEvents)
	}

	st, err = f.api.SetHotkey(false)
	if err != nil || st.Enabled || hk.stopped != 1 {
		t.Fatalf("SetHotkey(false) = (%+v, %v), stopped=%d", st, err, hk.stopped)
	}

	if _, err := f.api.SetHotkey(true); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); Run(ctx, f.api) }()
	cancel()
	<-done
	if hk.stopped != 2 {
		t.Fatalf("expected Run to stop hotkey on cancel, stopped=%d", hk.stopped)
	}
}

func TestStartBeforeRefreshHasNonNilCollections(t *testing.T) {
	f := newFixture(t)
	raw, err := json.Marshal(f.api.Start())
	if err != nil {
		t.Fatal(err)
	}
	var payload struct {
		Snapshot map[string]json.RawMessage `json:"snapshot"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"flows", "detected", "connections"} {
		if got := strings.TrimSpace(string(payload.Snapshot[key])); got != "[]" {
			t.Errorf("snapshot.%s = %s, want []", key, got)
		}
	}
	var flowsDir string
	if err := json.Unmarshal(payload.Snapshot["flowsDir"], &flowsDir); err != nil || flowsDir == "" {
		t.Errorf("snapshot.flowsDir = %q (err=%v), want non-empty path", flowsDir, err)
	}
}

func TestRelativeFlowsDirFallsBackToDefault(t *testing.T) {
	root := t.TempDir()
	cfg := config.Default()
	cfg.FlowsDir = "./flows"
	cfgPath := filepath.Join(root, "config.toml")
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	api, err := New(Options{
		ConfigPath:      cfgPath,
		PreferencesPath: filepath.Join(root, "preferences.toml"),
		Service: service.Options{
			WorkspaceDirs:         []string{filepath.Join(root, "pad")},
			GlobalNamesPath:       filepath.Join(root, "names.json"),
			GlobalConnectionsPath: filepath.Join(root, "conns.json"),
			Clipboard:             &clipboard{},
		},
	}, noHost{}, NewUpdates(nil, "dev"))
	if err != nil {
		t.Fatal(err)
	}
	got := api.Start().Snapshot.FlowsDir
	want := config.DefaultFlowsDirPath()
	if !filepath.IsAbs(got) || got != want {
		t.Fatalf("FlowsDir = %q, want absolute default %q", got, want)
	}
}

type recHost struct {
	noHost
	openedFolder string
}

func (h *recHost) OpenFolder(path string) error {
	h.openedFolder = path
	return nil
}

func TestDesktopTestLoopIntegration(t *testing.T) {
	root := t.TempDir()
	padDir := filepath.Join(root, "pad")
	scriptsDir := filepath.Join(root, "scripts")
	resultsDir := filepath.Join(root, "test-results")
	clip := &clipboard{}
	host := &recHost{}

	_ = os.MkdirAll(resultsDir, 0o755)
	cfg := config.Default()
	cfg.FlowsDir = filepath.Join(root, "flows")
	cfgPath := filepath.Join(root, "config.toml")
	if err := config.Save(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}

	tcID := "dc2655b1-917f-4e01-ba9a-17bbcb17ea43"
	writePData := func(id, name, sc string) {
		raw, _ := json.Marshal(map[string]any{
			"FlowId": id, "FlowName": name, "SerializedProject": map[string]any{"Script": sc},
		})
		dir := filepath.Join(padDir, id, "h1")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "pData"), []byte(base64.StdEncoding.EncodeToString(raw)), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	writePData(ordersID, "Orders", script)
	writePData(tcID, "TC_Save", "@@flowname: 'Orders'\n@@subflowname: 'Save'\nExternal.RunTestSubflow FlowId: '"+ordersID+"' SubFlowName: 'Save' ResultScope=> ResultScope\nSET P TO $'''test-results'''\nFile.WriteText File: P TextToWrite: $'''{}''' AppendNewLine: False IfFileExists: File.IfFileExists.Overwrite Encoding: File.FileEncoding.UTF8NoBOM\n")

	var mu sync.Mutex
	var runEvents []TestRunProgress
	api, err := New(Options{
		ConfigPath:      cfgPath,
		PreferencesPath: filepath.Join(root, "preferences.toml"),
		Service: service.Options{
			WorkspaceDirs:         []string{padDir},
			ScriptsDir:            scriptsDir,
			TestResultsDir:        resultsDir,
			GlobalNamesPath:       filepath.Join(root, "names.json"),
			GlobalConnectionsPath: filepath.Join(root, "conns.json"),
			Clipboard:             clip,
			TestLauncher: func(string) error {
				go func() {
					time.Sleep(30 * time.Millisecond)
					_ = os.WriteFile(filepath.Join(resultsDir, "TC_Save.json"),
						[]byte(`{"test_name":"TC_Save","status":"passed","cases_total":1,"cases_passed":1}`), 0o644)
				}()
				return nil
			},
		},
		Emit: func(name string, data any) {
			if name == EventTestRun {
				if p, ok := data.(TestRunProgress); ok {
					mu.Lock()
					runEvents = append(runEvents, p)
					mu.Unlock()
				}
			}
		},
	}, host, NewUpdates(nil, "dev"))
	if err != nil {
		t.Fatal(err)
	}

	// Failing result before running
	if err := os.WriteFile(filepath.Join(resultsDir, "TC_Save.json"),
		[]byte(`{"test_name":"TC_Save","status":"failed","failed_case":"case_1","error_message":"bad value"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	oldT := time.Now().Add(-1 * time.Minute)
	_ = os.Chtimes(filepath.Join(resultsDir, "TC_Save.json"), oldT, oldT)

	api.Refresh()
	snap := api.Start().Snapshot
	if len(snap.Detected) != 1 || snap.Detected[0].ID != ordersID {
		t.Fatalf("expected only normal flow in Detected (test case excluded), got %+v", snap.Detected)
	}

	if _, err := api.AddFlow(ordersID, ""); err != nil {
		t.Fatal(err)
	}
	fl := api.Start().Snapshot.Flows[0]
	if len(fl.Tests) != 1 || fl.TestsFailed != 1 {
		t.Fatalf("expected 1 failed test attached to flow, got tests=%+v failed=%d", fl.Tests, fl.TestsFailed)
	}

	// CopyTestFailurePrompt
	fp, err := api.CopyTestFailurePrompt(fl.Name, tcID)
	if err != nil || !fp.Copied || !strings.Contains(clip.text, "bad value") {
		t.Fatalf("CopyTestFailurePrompt: err=%v fp=%+v", err, fp)
	}

	// ScaffoldFlowTest
	scaf, err := api.ScaffoldFlowTest(fl.Name, "Save")
	if err != nil || !scaf.Copied || scaf.CheckErrors != 0 {
		t.Fatalf("ScaffoldFlowTest: err=%v scaf=%+v", err, scaf)
	}

	// CopyWriteTestPrompt
	wp, err := api.CopyWriteTestPrompt(fl.Name, "Save")
	if err != nil || !wp.Copied || !strings.Contains(clip.text, ".ToString()") {
		t.Fatalf("CopyWriteTestPrompt: err=%v wp=%+v", err, wp)
	}

	// ValidateTestClipboard
	val, err := api.ValidateTestClipboard("```robin\n"+scaf.Robin+"```", true)
	if err != nil || !val.Valid || !val.Copied || !val.HasReporter {
		t.Fatalf("ValidateTestClipboard: err=%v val=%+v", err, val)
	}

	// OpenTestGifFolder
	gifDir := filepath.Join(scriptsDir, tcID, "Runs", "r1", "Binaries")
	_ = os.MkdirAll(gifDir, 0o755)
	gifPath := filepath.Join(gifDir, "err.gif")
	_ = os.WriteFile(gifPath, []byte("GIF89a"), 0o644)
	if err := api.OpenTestGifFolder(gifPath); err != nil || host.openedFolder != gifDir {
		t.Fatalf("OpenTestGifFolder: err=%v opened=%q", err, host.openedFolder)
	}

	// RunFlowTests
	rep, err := api.RunFlowTests(context.Background(), fl.Name, "")
	if err != nil || !rep.Passed || rep.PassedCount != 1 {
		t.Fatalf("RunFlowTests: err=%v rep=%+v", err, rep)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(runEvents) < 2 || !runEvents[0].Running || runEvents[len(runEvents)-1].Running {
		t.Fatalf("unexpected run events: %+v", runEvents)
	}
	if api.Start().Snapshot.Flows[0].TestsFailed != 0 {
		t.Fatalf("expected snapshot refreshed with 0 failed tests")
	}
}
