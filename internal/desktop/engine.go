package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Khaym03/padc/internal/clippack"
	"github.com/Khaym03/padc/internal/config"
	"github.com/Khaym03/padc/internal/exporter"
	"github.com/Khaym03/padc/internal/hotkey"
	"github.com/Khaym03/padc/internal/robin"
	"github.com/Khaym03/padc/internal/service"
	"github.com/Khaym03/padc/internal/steps"
	"github.com/Khaym03/padc/internal/watcher"
	"github.com/Khaym03/padc/internal/workspace"
)

var kindNames = map[steps.Kind]string{
	steps.KindVariable: "variable",
	steps.KindSubflow:  "subflow",
	steps.KindMain:     "main",
}

// attachTime is more than the watcher needs to start noticing changes.
const attachTime = time.Second

// Options configures the backend. Empty fields use the same defaults as the CLI.
type Options struct {
	ConfigPath      string
	PreferencesPath string
	Service         service.Options // FlowsDir and SubflowScope are taken from the user's settings.
	Hotkey          hotkey.Controller
	Emit            func(event string, data any)
	OnStart         func()
}

// engine owns the snapshot. mu guards every field below it; refreshMu serializes whole refreshes so
// an older one can never publish after a newer one.
type engine struct {
	opts      Options
	refreshMu sync.Mutex

	hotkeyMu      sync.Mutex
	hotkeyEnabled bool

	mu       sync.Mutex
	svc      *service.Service
	cfg      config.Config
	prefs    config.Preferences
	copied   map[string]string // Step key -> stamp of the content that was copied.
	synced   map[string]string // Flow ID -> stamp of the PAD version already exported.
	flows    []steps.Flow
	snapshot Snapshot
	lastJSON string
	rewatch  chan struct{}
}

func newEngine(opts Options) (*engine, error) {
	var err error
	if opts.ConfigPath == "" {
		if opts.ConfigPath, err = config.DefaultPath(); err != nil {
			return nil, err
		}
	}
	if opts.PreferencesPath == "" {
		if opts.PreferencesPath, err = config.PreferencesPath(); err != nil {
			return nil, err
		}
	}
	if opts.Emit == nil {
		opts.Emit = func(string, any) {}
	}
	e := &engine{
		opts:    opts,
		copied:  make(map[string]string),
		synced:  make(map[string]string),
		rewatch: make(chan struct{}, 1),
	}

	// A broken settings file must not keep the app from opening; it is reported in the snapshot.
	var cfgErr, prefsErr error
	if e.cfg, cfgErr = config.Load(opts.ConfigPath); cfgErr != nil {
		e.cfg = config.Default()
	}
	if !filepath.IsAbs(e.cfg.FlowsDir) {
		if def := config.DefaultFlowsDirPath(); filepath.IsAbs(def) {
			e.cfg.FlowsDir = def
		}
	}
	e.prefs, prefsErr = config.LoadPreferences(opts.PreferencesPath)
	e.snapshot = Snapshot{
		FlowsDir:    e.cfg.FlowsDir,
		Flows:       []Flow{},
		Detected:    []DetectedFlow{},
		Connections: []clippack.ConnectionRef{},
	}
	if err := errors.Join(cfgErr, prefsErr); err != nil {
		e.snapshot.Error = err.Error()
	}
	e.rebuildService()
	return e, nil
}

// rebuildService applies the current settings. Callers hold mu, except during construction.
func (e *engine) rebuildService() {
	opts := e.opts.Service
	opts.FlowsDir = e.cfg.FlowsDir
	opts.SubflowScope = e.prefs.SubflowScope
	// The working directory of a desktop app is arbitrary, so the CLI's per-folder stores are not
	// read: both levels point at the user's own files.
	opts.LocalNamesPath = opts.GlobalNamesPath
	opts.LocalConnectionsPath = opts.GlobalConnectionsPath
	e.svc = service.New(opts)
	clear(e.synced)
}

func (e *engine) service() *service.Service {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.svc
}

func (e *engine) preferences() config.Preferences {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.prefs
}

func (e *engine) updatePreferences(change func(*config.Preferences)) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	next := e.prefs
	change(&next)
	if err := config.SavePreferences(e.opts.PreferencesPath, next); err != nil {
		return err
	}
	scopeChanged := next.SubflowScope != e.prefs.SubflowScope
	e.prefs = next
	if scopeChanged {
		e.rebuildService()
	}
	return nil
}

func (e *engine) setFlowsDir(dir string) error {
	dir = strings.TrimSpace(dir)
	if !filepath.IsAbs(dir) {
		return fmt.Errorf("the flows folder must be an absolute path, got %q", dir)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	e.mu.Lock()
	// Reload first: the TUI may have changed other settings since the app started.
	next, err := config.Load(e.opts.ConfigPath)
	if err == nil {
		next.FlowsDir = dir
		err = config.Save(e.opts.ConfigPath, next)
	}
	if err != nil {
		e.mu.Unlock()
		return err
	}
	e.cfg = next
	clear(e.copied)
	e.rebuildService()
	e.mu.Unlock()

	select {
	case e.rewatch <- struct{}{}:
	default:
	}
	e.refresh()
	return nil
}

func (e *engine) hotkeyStatus() HotkeyStatus {
	e.hotkeyMu.Lock()
	defer e.hotkeyMu.Unlock()
	if e.opts.Hotkey == nil || !e.opts.Hotkey.Supported() {
		return HotkeyStatus{Supported: false, Enabled: false, Combo: hotkey.DefaultCombo}
	}
	return HotkeyStatus{
		Supported: true,
		Enabled:   e.hotkeyEnabled,
		Combo:     e.opts.Hotkey.Combo(),
	}
}

func (e *engine) setHotkey(enabled bool) (HotkeyStatus, error) {
	e.hotkeyMu.Lock()
	defer e.hotkeyMu.Unlock()
	if e.opts.Hotkey == nil || !e.opts.Hotkey.Supported() {
		status := HotkeyStatus{Supported: false, Enabled: false, Combo: hotkey.DefaultCombo}
		if enabled {
			return status, hotkey.ErrUnsupported
		}
		return status, nil
	}
	if enabled {
		if err := e.opts.Hotkey.Start(func() { e.opts.Emit(EventHotkey, nil) }); err != nil {
			e.hotkeyEnabled = false
			return HotkeyStatus{Supported: true, Enabled: false, Combo: e.opts.Hotkey.Combo()}, err
		}
		e.hotkeyEnabled = true
	} else {
		if err := e.opts.Hotkey.Stop(); err != nil {
			return HotkeyStatus{Supported: true, Enabled: e.hotkeyEnabled, Combo: e.opts.Hotkey.Combo()}, err
		}
		e.hotkeyEnabled = false
	}
	return HotkeyStatus{Supported: true, Enabled: e.hotkeyEnabled, Combo: e.opts.Hotkey.Combo()}, nil
}

func (e *engine) stopHotkey() {
	e.hotkeyMu.Lock()
	defer e.hotkeyMu.Unlock()
	if e.opts.Hotkey == nil || !e.hotkeyEnabled {
		return
	}
	_ = e.opts.Hotkey.Stop()
	e.hotkeyEnabled = false
}

// run keeps the snapshot up to date until ctx ends.
func (e *engine) run(ctx context.Context) {
	for ctx.Err() == nil {
		watchCtx, stop := context.WithCancel(ctx)
		done := make(chan struct{})
		go func() {
			defer close(done)
			e.watch(watchCtx)
		}()
		select {
		case <-ctx.Done():
		case <-e.rewatch:
		}
		stop()
		<-done
	}
}

func (e *engine) watch(ctx context.Context) {
	e.mu.Lock()
	flowsDir := e.cfg.FlowsDir
	debounce := time.Duration(e.cfg.WatchIntervalMS) * time.Millisecond
	svc := e.svc
	e.mu.Unlock()

	// Created up front so changes are noticed at once, not after the watcher's slower retry.
	_ = os.MkdirAll(flowsDir, 0o755)
	dirs, err := svc.PADDirs()
	if err != nil {
		dirs = nil
	}
	watchDirs := append(slices.Clone(dirs), flowsDir)
	if resDir := svc.TestResultsDir(); resDir != "" {
		if err := os.MkdirAll(resDir, 0o755); err == nil {
			watchDirs = append(watchDirs, resDir)
		}
	}

	// Read while the watcher attaches, and once more after: a change made in between would trigger
	// no event. Refreshing without changes publishes nothing.
	var first sync.WaitGroup
	first.Go(func() {
		e.refresh()
		select {
		case <-ctx.Done():
		case <-time.After(attachTime):
			e.refresh()
		}
	})
	_ = watcher.WatchMulti(ctx, watchDirs, debounce, e.refresh)
	first.Wait()
}

// refresh brings in what changed in PAD, recomputes every flow, and publishes the result if it differs.
func (e *engine) refresh() {
	e.refreshMu.Lock()
	defer e.refreshMu.Unlock()

	svc := e.service()
	next, flows := e.compute(svc)

	e.mu.Lock()
	if svc != e.svc {
		e.mu.Unlock()
		return // The settings changed meanwhile, and that change triggers its own refresh.
	}
	e.flows = flows
	snap, changed := e.publishLocked(next)
	e.mu.Unlock()
	if changed {
		e.opts.Emit(EventSnapshot, snap)
	}
}

// publishLocked stores next as the current snapshot, giving it a new revision only when it changed.
func (e *engine) publishLocked(next Snapshot) (Snapshot, bool) {
	next.Flows = e.viewLocked(next.Flows)
	next.Revision = 0
	raw, err := json.Marshal(next)
	if err == nil && string(raw) == e.lastJSON {
		return e.snapshot, false
	}
	e.lastJSON = string(raw)
	next.Revision = e.snapshot.Revision + 1
	e.snapshot = next
	return next, true
}

// viewLocked fills in what depends on this session: which steps were copied.
func (e *engine) viewLocked(flows []Flow) []Flow {
	out := slices.Clone(flows)
	for i := range out {
		out[i].Steps = slices.Clone(out[i].Steps)
		for j := range out[i].Steps {
			s := &out[i].Steps[j]
			model, ok := e.stepLocked(s.Key)
			s.Copied = ok && s.Pending && e.copied[s.Key] == model.Stamp
		}
	}
	return out
}

func (e *engine) stepLocked(key string) (steps.Step, bool) {
	for _, f := range e.flows {
		for _, s := range f.Steps {
			if s.Key() == key {
				return s, true
			}
		}
	}
	return steps.Step{}, false
}

func (e *engine) step(key string) (steps.Step, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	s, ok := e.stepLocked(key)
	if !ok {
		return steps.Step{}, errors.New("this step no longer exists")
	}
	return s, nil
}

// markCopied records that everything in s was copied. It keeps the stamp taken before copying: if the
// AI rewrote the file in between, the stamps differ and the step stays pending, which is the safe side.
func (e *engine) markCopied(s steps.Step) {
	e.mu.Lock()
	e.copied[s.Key()] = s.Stamp
	snap, changed := e.publishLocked(e.snapshot)
	e.mu.Unlock()
	if changed {
		e.opts.Emit(EventSnapshot, snap)
	}
}

func (e *engine) current() Snapshot {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.snapshot
}

func (e *engine) compute(svc *service.Service) (Snapshot, []steps.Flow) {
	e.mu.Lock()
	snap := Snapshot{
		FlowsDir:    e.cfg.FlowsDir,
		Flows:       []Flow{},
		Detected:    []DetectedFlow{},
		Connections: []clippack.ConnectionRef{},
	}
	e.mu.Unlock()
	var problems []error

	live, err := svc.List(service.ListRequest{})
	if err != nil {
		problems = append(problems, err)
	}
	liveByID := make(map[string]service.FlowListItem, len(live))
	for _, item := range live {
		liveByID[strings.ToLower(item.FlowID)] = item
	}

	status, err := svc.Status(service.StatusRequest{})
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		problems = append(problems, err)
	}
	added := make(map[string]bool)
	synced := false
	for _, f := range status.Flows {
		id := strings.ToLower(f.FlowID)
		if id == "" {
			continue
		}
		added[id] = true
		item, inPAD := liveByID[id]
		if !inPAD || e.alreadySynced(id, item.Stamp) {
			continue
		}
		// Local edits stay protected; this only brings in what is new in PAD.
		if _, err := svc.Export(service.ExportRequest{Flow: f.FlowID}); err != nil {
			problems = append(problems, err)
			continue
		}
		e.setSynced(id, item.Stamp)
		synced = true
	}
	if synced {
		if status, err = svc.Status(service.StatusRequest{}); err != nil {
			problems = append(problems, err)
		}
	}

	var check *service.CheckReport
	var ioRep *service.FlowIOReport
	if len(status.Flows) > 0 {
		if rep, err := svc.Check(service.CheckRequest{}); err != nil {
			problems = append(problems, err)
		} else {
			check = &rep
		}
		if rep, err := svc.FlowIO(service.FlowIORequest{}); err != nil {
			problems = append(problems, err) // Otherwise variables would silently go missing from the steps.
		} else {
			ioRep = &rep
		}
	}

	testsByID := make(map[string][]service.TestCaseInfo)
	testsByName := make(map[string][]service.TestCaseInfo)
	if trep, err := svc.ListTests(service.TestListRequest{}); err == nil {
		for _, tc := range trep.Tests {
			if id := strings.ToLower(strings.TrimSpace(tc.TargetFlowID)); id != "" {
				testsByID[id] = append(testsByID[id], tc)
			}
			if name := strings.ToLower(strings.TrimSpace(tc.TargetFlowName)); name != "" {
				testsByName[name] = append(testsByName[name], tc)
			}
		}
	}

	flows := steps.Build(&status, check, ioRep)
	for _, f := range flows {
		_, inPAD := liveByID[strings.ToLower(f.FlowID)]
		fv := flowView(f, inPAD, diagnosticsFor(check, f.FlowDir))
		matched := testsByID[strings.ToLower(strings.TrimSpace(f.FlowID))]
		if len(matched) == 0 {
			matched = testsByName[strings.ToLower(strings.TrimSpace(f.FlowName))]
		}
		if matched == nil {
			matched = []service.TestCaseInfo{}
		}
		fv.Tests = matched
		for _, tc := range matched {
			if tc.Status == service.TestStatusFailed {
				fv.TestsFailed++
			}
		}
		snap.Flows = append(snap.Flows, fv)
	}

	slices.SortStableFunc(live, func(a, b service.FlowListItem) int { return strings.Compare(b.ModTime, a.ModTime) })
	for _, item := range live {
		if item.Kind == workspace.KindTestCase {
			continue
		}
		snap.Detected = append(snap.Detected, DetectedFlow{
			ID:       item.FlowID,
			Name:     item.FlowName,
			Named:    item.FlowName != "" && !strings.EqualFold(item.FlowName, item.FlowID),
			Subflows: item.Subflows,
			ModTime:  item.ModTime,
			Added:    added[strings.ToLower(item.FlowID)],
		})
	}

	if conns, err := svc.Connections(service.ConnectionsRequest{}); err != nil {
		problems = append(problems, err)
	} else if conns != nil {
		snap.Connections = conns
	}
	if snap.KB, err = svc.KBInfo(); err != nil {
		problems = append(problems, err)
	}
	if err := errors.Join(problems...); err != nil {
		snap.Error = err.Error()
	}
	return snap, flows
}

func (e *engine) alreadySynced(id, stamp string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.synced[id] == stamp
}

func (e *engine) setSynced(id, stamp string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.synced[id] = stamp
}

func diagnosticsFor(check *service.CheckReport, dir string) []robin.Diagnostic {
	out := []robin.Diagnostic{}
	if check == nil {
		return out
	}
	for _, f := range check.Flows {
		if f.Dir != dir {
			continue
		}
		for _, u := range f.Units {
			for _, d := range u.Diagnostics {
				if d.Unit == "" {
					d.Unit = u.Name
				}
				out = append(out, d)
			}
		}
		out = append(out, f.FlowDiagnostics...)
	}
	return out
}

func flowView(f steps.Flow, inPAD bool, diags []robin.Diagnostic) Flow {
	v := Flow{
		Name:        f.FlowName,
		ID:          f.FlowID,
		Dir:         f.FlowDir,
		Description: f.Description,
		InPAD:       inPAD,
		State:       f.State,
		Pending:     f.PendingCnt,
		Errors:      f.ErrorCount,
		Warnings:    f.WarningCount,
		Steps:       make([]Step, 0, len(f.Steps)),
		Diagnostics: diags,
		Tests:       []service.TestCaseInfo{},
	}
	for _, s := range f.Steps {
		sv := Step{
			Key:          s.Key(),
			Kind:         kindNames[s.Kind],
			Name:         s.Name,
			Direction:    strings.ToLower(s.Direction),
			Scope:        s.Scope,
			PADScope:     s.PADScope,
			ScopeChanged: s.ScopeChanged,
			CodeChanged:  s.CodeChanged,
			ParamIssues:  s.ParamIssues,
			Mistake:      s.Mistake,
			Description:  s.Description,
			State:        s.State,
			Pending:      s.Pending(),
			HasCode:      s.HasCode,
			RelPath:      s.Unit.RelPath,
			Errors:       s.Unit.ErrorCount,
			Warnings:     s.Unit.WarningCount,
			Start:        s.Start,
			Fields:       make([]Field, 0, len(s.Fields)),
		}
		for _, fl := range s.Fields {
			sv.Fields = append(sv.Fields, Field{
				Label:   fl.Label,
				Value:   fl.Value,
				Code:    fl.Code,
				Ref:     fl.Ref,
				Status:  fl.Status,
				PADName: fl.PADName,
				PADDir:  fl.PADDir,
			})
		}
		v.Steps = append(v.Steps, sv)
	}
	return v
}

// uniqueFlowName avoids exporting two different flows with the same name into one folder.
func uniqueFlowName(flowsDir, name, id string) string {
	folder := filepath.Join(flowsDir, exporter.SanitizeFileName(name, id))
	raw, err := os.ReadFile(filepath.Join(folder, "flow.meta.json"))
	if err != nil {
		return name
	}
	var meta exporter.FlowMeta
	if json.Unmarshal(raw, &meta) != nil || strings.EqualFold(meta.FlowID, id) {
		return name
	}
	return fmt.Sprintf("%s (%s)", name, id[:min(8, len(id))])
}
