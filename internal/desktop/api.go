package desktop

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/Khaym03/padc/internal/clisetup"
	"github.com/Khaym03/padc/internal/config"
	"github.com/Khaym03/padc/internal/kb"
	"github.com/Khaym03/padc/internal/service"
	"github.com/Khaym03/padc/internal/steps"
)

// API holds the methods the UI can call. Every exported method is reachable from the frontend, so
// anything that is not meant for it stays unexported or lives outside this type.
type API struct {
	engine  *engine
	updates *Updates
	host    Host
}

// Host is what the window toolkit provides.
type Host interface {
	PickFolder(title, start string) (string, error)
	SaveFile(title, defaultName string) (string, error)
	OpenURL(url string) error
	OpenFolder(path string) error
}

// New creates the backend. updates must come from NewUpdates.
func New(opts Options, host Host, updates *Updates) (*API, error) {
	e, err := newEngine(opts)
	if err != nil {
		return nil, err
	}
	updates.bind(e)
	return &API{engine: e, updates: updates, host: host}, nil
}

// Run keeps the state and the updates going until ctx ends.
func Run(ctx context.Context, a *API) {
	defer a.engine.stopHotkey()
	go a.updates.run(ctx)
	a.engine.run(ctx)
}

// Bootstrap is everything the UI needs when it opens.
type Bootstrap struct {
	CLI         clisetup.Status    `json:"cli"`
	Version     string             `json:"version"`
	Preferences config.Preferences `json:"preferences"`
	Snapshot    Snapshot           `json:"snapshot"`
	Update      UpdateStatus       `json:"update"`
	Hotkey      HotkeyStatus       `json:"hotkey"`
}

// Start returns the state to draw first; later changes arrive as events.
func (a *API) Start() Bootstrap {
	if a.engine.opts.OnStart != nil {
		a.engine.opts.OnStart()
	}
	return Bootstrap{
		CLI:         a.cliStatus(),
		Version:     a.updates.current,
		Preferences: a.engine.preferences(),
		Snapshot:    a.engine.current(),
		Update:      a.updates.Status(),
		Hotkey:      a.engine.hotkeyStatus(),
	}
}

// SetHotkey enables or disables the global copy-next hotkey.
func (a *API) SetHotkey(enabled bool) (HotkeyStatus, error) {
	return a.engine.setHotkey(enabled)
}

func (a *API) cliStatus() clisetup.Status {
	exe, err := os.Executable()
	if err != nil {
		return clisetup.Status{}
	}
	return clisetup.Inspect(filepath.Dir(exe))
}

// SavePreferences stores the choices made in the wizard or in Settings.
func (a *API) SavePreferences(p config.Preferences) error {
	err := a.engine.updatePreferences(func(cur *config.Preferences) {
		p.UpdateAttempt = cur.UpdateAttempt // Not part of the UI.
		*cur = p
	})
	if err == nil {
		a.engine.refresh()
	}
	return err
}

// PickFlowsDir lets the user choose the flows folder. It returns "" when they cancel.
func (a *API) PickFlowsDir(title string) (string, error) {
	dir, err := a.host.PickFolder(title, a.engine.current().FlowsDir)
	if err != nil || dir == "" {
		return "", err
	}
	return dir, a.engine.setFlowsDir(dir)
}

// OpenFlowFolder shows a flow's folder in the file explorer.
func (a *API) OpenFlowFolder(flow string) error {
	for _, f := range a.engine.current().Flows {
		if f.Name == flow {
			return a.host.OpenFolder(f.Dir)
		}
	}
	return errors.New("flow not found")
}

// AddFlow starts following a flow found in PAD. name replaces PAD's own when it is not empty.
func (a *API) AddFlow(id, name string) (string, error) {
	snap := a.engine.current()
	svc := a.engine.service()
	var found *DetectedFlow
	for i := range snap.Detected {
		if strings.EqualFold(snap.Detected[i].ID, id) {
			found = &snap.Detected[i]
		}
	}
	if found == nil {
		return "", errors.New("PAD no longer has this flow in its cache; open it again in PAD")
	}
	want := strings.TrimSpace(name)
	if want == "" {
		want = found.Name
	}
	want = uniqueFlowName(snap.FlowsDir, want, found.ID)
	if want != found.Name {
		if _, err := svc.SetAlias(service.AliasSetRequest{GUID: found.ID, Name: want}); err != nil {
			return "", err
		}
	}
	rep, err := svc.Export(service.ExportRequest{Flow: found.ID})
	if err != nil {
		return "", err
	}
	a.engine.refresh()
	return filepath.Base(rep.Flows[0].Dir), nil
}

// RenameFlow changes the flow's name and folder, returning the new folder name.
func (a *API) RenameFlow(flow, name string) (string, error) {
	rep, err := a.engine.service().RenameFlow(service.RenameFlowRequest{Flow: flow, NewName: name})
	if err != nil {
		return "", err
	}
	a.engine.refresh()
	return rep.FolderName, nil
}

// Refresh re-reads PAD and the flows folder on demand.
func (a *API) Refresh() { a.engine.refresh() }

// UsePAD resolves a conflict by replacing the local version of a step with PAD's.
func (a *API) UsePAD(key string) error {
	s, err := a.engine.step(key)
	if err != nil {
		return err
	}
	if !s.HasCode {
		return errors.New("this step has no code")
	}
	if _, err := a.engine.service().Export(service.ExportRequest{Flow: s.Unit.FlowID, ForceUnits: []string{s.Unit.RelPath}}); err != nil {
		return err
	}
	a.engine.refresh()
	return nil
}

// CopyResult reports what happened with a copy.
type CopyResult struct {
	Next    int    `json:"next"`    // Field to continue with, or -1 when the step is fully copied.
	Issues  string `json:"issues"`  // Validation findings; they never block copying.
	Stubbed int    `json:"stubbed"` // Lines commented out by bootstrap mode.
}

// CopyField copies one value of a step. bootstrap comments out lines that use UI elements PAD does
// not have yet, so the rest can be pasted.
func (a *API) CopyField(key string, field int, bootstrap bool) (CopyResult, error) {
	s, err := a.engine.step(key)
	if err != nil {
		return CopyResult{}, err
	}
	if field < 0 || field >= len(s.Fields) {
		return CopyResult{}, errors.New("this value no longer exists")
	}
	res := CopyResult{Next: -1}
	svc := a.engine.service()
	if f := s.Fields[field]; f.Code {
		rep, err := svc.Clip(service.ClipRequest{Flow: s.Unit.FlowName, Unit: s.Unit.UnitName, Bootstrap: bootstrap})
		if err != nil {
			return CopyResult{}, err
		}
		res.Issues = rep.Units[0].Result.IssueSummary()
		res.Stubbed = len(rep.Units[0].Result.StubbedLines)
	} else if err := svc.CopyText(f.Value); err != nil {
		return CopyResult{}, err
	}
	if s.Fields[field].Ref {
		res.Next = field
		return res, nil
	}
	if next := s.NextField(field); next != field {
		res.Next = next
		return res, nil
	}
	a.engine.markCopied(s)
	return res, nil
}

// Code returns the Robin code of a step for the preview.
func (a *API) Code(key string) (string, error) {
	s, err := a.engine.step(key)
	if err != nil || !s.HasCode {
		return "", err
	}
	raw, err := os.ReadFile(codePath(s))
	return string(raw), err
}

func codePath(s steps.Step) string {
	return filepath.Join(s.Unit.FlowDir, filepath.FromSlash(s.Unit.RelPath))
}

// Learn reads what was copied in PAD and stores its connections and UI elements. flow may be empty.
func (a *API) Learn(flow string) (service.LearnReport, error) {
	rep, err := a.engine.service().Learn(service.LearnRequest{Flow: flow})
	if err == nil {
		a.engine.refresh()
	}
	return rep, err
}

// FlowModules returns the Action KB modules currently detected in a flow's Robin files.
func (a *API) FlowModules(flow string) ([]string, error) {
	return a.engine.service().DetectFlowModules(flow)
}

// CopyContext copies the context pack that explains the flow to an AI, including current flow files
// and response format instructions so browser-based AIs can work end-to-end.
func (a *API) CopyContext(flow string, modules []string) error {
	_, err := a.engine.service().BuildContext(service.ContextRequest{
		Flow:                  flow,
		Modules:               modules,
		Copy:                  true,
		IncludeCode:           true,
		IncludeResponseFormat: true,
	})
	return err
}

// SaveContext saves the full AI context pack as a Markdown file to attach in a browser-based AI.
// It returns "" when the user cancels the save dialog.
func (a *API) SaveContext(flow, title string, modules []string) (string, error) {
	path, err := a.host.SaveFile(title, flow+"-ai-context.md")
	if err != nil || path == "" {
		return "", err
	}
	if _, err := a.engine.service().BuildContext(service.ContextRequest{
		Flow:                  flow,
		Modules:               modules,
		OutFile:               path,
		IncludeCode:           true,
		IncludeResponseFormat: true,
	}); err != nil {
		return "", err
	}
	return path, nil
}

// ClipboardText reads plain text from the clipboard.
func (a *API) ClipboardText() (string, error) {
	return a.engine.service().ReadClipboard()
}

// PreviewAIResponse parses a web AI Markdown response and previews what files would change.
func (a *API) PreviewAIResponse(flow, text string) (service.AIApplyPreview, error) {
	return a.engine.service().PreviewAIResponse(flow, text)
}

// ApplyAIResponse writes files parsed from a web AI Markdown response into the flow folder.
func (a *API) ApplyAIResponse(flow, text string) (service.AIApplyResult, error) {
	res, err := a.engine.service().ApplyAIResponse(flow, text)
	if err == nil {
		a.engine.refresh()
	}
	return res, err
}

// CopyText copies plain text.
func (a *API) CopyText(text string) error { return a.engine.service().CopyText(text) }

// KBModules lists the modules of the action knowledge base.
func (a *API) KBModules() ([]kb.ModuleSummary, error) { return a.engine.service().KBModules() }

// KBSearch finds actions by text and, optionally, module.
func (a *API) KBSearch(query, module string) (service.KBSearchReport, error) {
	return a.engine.service().KBSearch(service.KBSearchRequest{Query: query, Module: module, Limit: 60})
}

// KBShow returns one action.
func (a *API) KBShow(id string) (*kb.Action, error) { return a.engine.service().KBShow(id) }

// KBUpdate downloads the latest action knowledge base and starts using it.
func (a *API) KBUpdate(ctx context.Context) (kb.UpdateResult, error) {
	res, err := a.engine.service().KBUpdate(ctx, service.KBUpdateRequest{})
	if err != nil {
		return res, err
	}
	a.engine.mu.Lock()
	a.engine.rebuildService() // The service loads the knowledge base once.
	a.engine.mu.Unlock()
	a.engine.refresh()
	return res, nil
}

// CheckForUpdates looks for a new version now, retrying one that failed before.
func (a *API) CheckForUpdates(ctx context.Context) UpdateStatus {
	a.updates.check(ctx, true)
	return a.updates.Status()
}

// RestartToUpdate installs the downloaded version and reopens the app.
func (a *API) RestartToUpdate(ctx context.Context) error { return a.updates.restart(ctx) }

// OpenReleases opens the downloads page.
func (a *API) OpenReleases() error { return a.host.OpenURL(ReleasesURL) }

// RunFlowTests launches one PAD test case (when testID is non-empty) or every test linked to flow,
// waits for local results, refreshes the snapshot, and broadcasts EventTestRun progress events.
func (a *API) RunFlowTests(ctx context.Context, flow, testID string) (service.TestRunReport, error) {
	target := strings.TrimSpace(testID)
	if target == "" {
		target = flow
		for _, f := range a.engine.current().Flows {
			if strings.EqualFold(f.Name, flow) && f.ID != "" {
				target = f.ID
				break
			}
		}
	}
	a.engine.opts.Emit(EventTestRun, TestRunProgress{Flow: flow, TestID: testID, Running: true})
	rep, err := a.engine.service().RunTests(ctx, service.TestRunRequest{
		Target: target,
		Wait:   true,
	})
	a.engine.refresh()
	if err != nil {
		a.engine.opts.Emit(EventTestRun, TestRunProgress{Flow: flow, TestID: testID, Running: false})
		return service.TestRunReport{}, err
	}
	a.engine.opts.Emit(EventTestRun, TestRunProgress{Flow: flow, TestID: testID, Running: false, Report: &rep})
	return rep, nil
}

// ScaffoldFlowTest generates a paste-ready PAD Test Case Robin script for subflow and copies it.
func (a *API) ScaffoldFlowTest(flow, subflow string) (service.TestScaffoldResult, error) {
	return a.engine.service().ScaffoldTest(service.TestScaffoldRequest{
		Flow:    flow,
		Subflow: subflow,
		Clip:    true,
	})
}

// CopyTestFailurePrompt builds and copies a browser-AI prompt for a failing PAD test case.
func (a *API) CopyTestFailurePrompt(flow, testID string) (service.TestPromptResult, error) {
	return a.engine.service().BuildFailurePrompt(service.TestFailurePromptRequest{
		Flow:   flow,
		TestID: testID,
		Clip:   true,
	})
}

// CopyWriteTestPrompt builds and copies a browser-AI prompt asking an AI to write tests for subflow.
func (a *API) CopyWriteTestPrompt(flow, subflow string) (service.TestPromptResult, error) {
	return a.engine.service().BuildWriteTestPrompt(service.TestWritePromptRequest{
		Flow:    flow,
		Subflow: subflow,
		Clip:    true,
	})
}

// ValidateTestClipboard validates Classic Robin test code (or a Markdown AI reply) and optionally copies clean Robin.
func (a *API) ValidateTestClipboard(text string, copyClean bool) (service.TestValidationResult, error) {
	return a.engine.service().ValidateTestCode(text, copyClean)
}

// OpenTestGifFolder opens the folder containing a PAD test failure GIF screenshot.
func (a *API) OpenTestGifFolder(gifPath string) error {
	p := strings.TrimSpace(gifPath)
	if p == "" {
		return errors.New("no error GIF path available")
	}
	if _, err := os.Stat(p); err != nil {
		return err
	}
	return a.host.OpenFolder(filepath.Dir(p))
}
