// Package tui implements padc's Tuxedo-inspired interactive terminal UI using Bubble Tea v2.
package tui

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/Khaym03/padc/internal/clipboard"
	"github.com/Khaym03/padc/internal/clippack"
	"github.com/Khaym03/padc/internal/config"
	"github.com/Khaym03/padc/internal/kb"
	"github.com/Khaym03/padc/internal/service"
	"github.com/Khaym03/padc/internal/tui/keymap"
	"github.com/Khaym03/padc/internal/tui/overlay"
	"github.com/Khaym03/padc/internal/tui/theme"
	"github.com/Khaym03/padc/internal/tui/views"
)

// Tab identifies one of the 5 main TUI views.
type Tab int

const (
	TabFlows Tab = iota
	TabCheck
	TabIO
	TabKB
	TabConnections
)

type activeOverlay int

const (
	overlayNone activeOverlay = iota
	overlayPalette
	overlayHelp
	overlayTheme
	overlayConfirm
	overlayInput
)

type flashKind int

const (
	flashInfo flashKind = iota
	flashSuccess
	flashWarning
	flashError
)

// Messages emitted by background tea.Cmd calls.
type watchTickMsg struct{ at time.Time }

type refreshDoneMsg struct {
	status      *service.StatusReport
	check       *service.CheckReport
	ioReport    *service.FlowIOReport
	conns       []clippack.ConnectionRef
	aliases     []service.AliasEntry
	kbIdx       *kb.Index
	kbInfo      kb.SourceInfo
	changedFile string
	ioErr       error
	err         error
}

type actionResultMsg struct {
	kind          flashKind
	text          string
	refresh       bool
	newActiveFlow string
}

// stepCopiedMsg reports a value copied from the Flows tab so the cursor can move on.
type stepCopiedMsg struct {
	step    views.Step
	field   int
	advance bool
	kind    flashKind
	text    string
}

// App is the root Bubble Tea v2 model for padc.
type App struct {
	svc     *service.Service
	cfg     config.Config
	cfgPath string
	styles  theme.Styles
	keys    *keymap.Engine

	tab      Tab
	focus    views.FocusPane
	width    int
	height   int
	kbInfo   kb.SourceInfo
	kbIdx    *kb.Index
	check    *service.CheckReport
	status   *service.StatusReport
	ioReport *service.FlowIOReport
	flows    *views.FlowsView
	checks   *views.CheckView
	ioView   *views.IOView
	kbView   *views.KBView
	conns    *views.ConnectionsView
	overlay  activeOverlay
	palette  *overlay.Palette
	help     overlay.Help
	picker   *overlay.ThemePicker
	confirm  overlay.Confirm
	input    *overlay.Input

	searching bool
	searchBuf string

	flashText   string
	flashKind   flashKind
	flashExpiry time.Time

	lastCfgMod   time.Time
	lastFlowSnap map[string]int64
}

// NewApp constructs the root TUI model wired to svc and cfg.
func NewApp(svc *service.Service, cfg config.Config, cfgPath string) *App {
	app := &App{
		svc:     svc,
		cfg:     cfg,
		cfgPath: cfgPath,
		styles:  theme.Build(cfg.Theme, cfg.Density),
		keys:    keymap.New(),
		tab:     TabFlows,
		focus:   views.FocusLeft,
		width:   100,
		height:  30,
		flows:   views.NewFlowsView(),
		checks:  views.NewCheckView(),
		ioView:  views.NewIOView(),
		kbView:  views.NewKBView(),
		conns:   views.NewConnectionsView(),
	}
	app.palette = overlay.NewPalette(paletteCommands())
	if cfgPath != "" {
		if info, err := os.Stat(cfgPath); err == nil {
			app.lastCfgMod = info.ModTime()
		}
	}
	app.lastFlowSnap = snapshotDirMtimes(cfg.FlowsDir)
	return app
}

// Run launches the interactive Bubble Tea v2 program.
func Run(svc *service.Service, cfg config.Config, cfgPath string) error {
	p := tea.NewProgram(NewApp(svc, cfg, cfgPath))
	_, err := p.Run()
	return err
}

// Init kicks off initial data loading and the ~250ms watcher ticker.
func (a *App) Init() tea.Cmd {
	return tea.Batch(a.refreshAllCmd(""), a.watchTickCmd())
}

func (a *App) watchInterval() time.Duration {
	ms := a.cfg.WatchIntervalMS
	if ms < config.MinWatchIntervalMS {
		ms = config.DefaultWatchIntervalMS
	}
	return time.Duration(ms) * time.Millisecond
}

func (a *App) watchTickCmd() tea.Cmd {
	d := a.watchInterval()
	return tea.Tick(d, func(t time.Time) tea.Msg {
		return watchTickMsg{at: t}
	})
}

func (a *App) refreshAllCmd(changedFile string) tea.Cmd {
	svc := a.svc
	flowsDir := a.cfg.FlowsDir
	strict := a.cfg.StrictCheck
	return func() tea.Msg {
		msg := refreshDoneMsg{changedFile: changedFile}
		if st, err := svc.Status(service.StatusRequest{OutDir: flowsDir}); err == nil {
			msg.status = &st
		}
		if ck, err := svc.Check(service.CheckRequest{OutDir: flowsDir, Strict: strict}); err == nil {
			msg.check = &ck
		}
		if ioRep, err := svc.FlowIO(service.FlowIORequest{OutDir: flowsDir}); err == nil {
			msg.ioReport = &ioRep
		} else if st := msg.status; st != nil && len(st.Flows) > 0 {
			msg.ioErr = err // Otherwise variables would silently go missing from the steps.
		}
		if conns, err := svc.Connections(service.ConnectionsRequest{OutDir: flowsDir}); err == nil {
			msg.conns = conns
		}
		if al, err := svc.ListAliases(service.AliasListRequest{}); err == nil {
			msg.aliases = al.Aliases
		}
		if idx, err := kb.Load(kb.DefaultCacheDir()); err == nil {
			msg.kbIdx = idx
			msg.kbInfo = idx.Info()
		}
		return msg
	}
}

func (a *App) setFlash(kind flashKind, text string) {
	a.flashKind = kind
	a.flashText = text
	a.flashExpiry = time.Now().Add(6 * time.Second)
}

func (a *App) applyConfigHotReload() {
	if a.cfgPath == "" {
		return
	}
	info, err := os.Stat(a.cfgPath)
	if err != nil {
		return
	}
	if info.ModTime().Equal(a.lastCfgMod) {
		return
	}
	a.lastCfgMod = info.ModTime()
	loaded, err := config.Load(a.cfgPath)
	if err != nil {
		a.setFlash(flashError, "config.toml reload failed: "+err.Error())
		return
	}
	a.cfg = loaded
	a.styles = theme.Build(a.cfg.Theme, a.cfg.Density)
	a.setFlash(flashInfo, fmt.Sprintf("config reloaded · theme=%s density=%s", a.cfg.Theme, a.cfg.Density))
}

func (a *App) persistConfig() {
	if a.cfgPath == "" {
		return
	}
	if err := config.Save(a.cfgPath, a.cfg); err != nil {
		a.setFlash(flashError, "save config failed: "+err.Error())
		return
	}
	if info, err := os.Stat(a.cfgPath); err == nil {
		a.lastCfgMod = info.ModTime()
	}
}

// Update handles Bubble Tea v2 messages.
func (a *App) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch m := msg.(type) {
	case tea.WindowSizeMsg:
		a.width = max(40, m.Width)
		a.height = max(12, m.Height)
		return a, nil

	case watchTickMsg:
		a.applyConfigHotReload()
		curSnap := snapshotDirMtimes(a.cfg.FlowsDir)
		changed := diffSnapshots(a.lastFlowSnap, curSnap)
		if changed != "" {
			a.lastFlowSnap = curSnap
			return a, tea.Batch(a.refreshAllCmd(changed), a.watchTickCmd())
		}
		return a, a.watchTickCmd()

	case refreshDoneMsg:
		if m.err != nil {
			a.setFlash(flashError, m.err.Error())
			return a, nil
		}
		if m.status != nil {
			a.status = m.status
		}
		if m.check != nil {
			a.check = m.check
			a.checks.SetReport(m.check)
		}
		if m.ioReport != nil {
			a.ioReport = m.ioReport
		}
		a.flows.SetData(a.status, a.check, a.ioReport)
		a.ioView.SetData(a.ioReport, a.flows.SelectedFlowName())
		if m.kbIdx != nil && a.kbIdx == nil {
			a.kbIdx = m.kbIdx
			a.kbView.SetIndex(m.kbIdx)
		}
		if m.kbInfo.Version != "" {
			a.kbInfo = m.kbInfo
		}
		a.conns.SetData(m.conns, m.aliases, a.kbInfo)
		if m.changedFile != "" {
			errs := 0
			if a.check != nil {
				errs = a.check.ErrorCount
			}
			a.setFlash(flashInfo, fmt.Sprintf("● %s updated · %d errors · press yy to clip", filepath.Base(m.changedFile), errs))
		}
		if m.ioErr != nil {
			a.setFlash(flashError, "variables not updated: "+m.ioErr.Error())
		}
		return a, nil

	case actionResultMsg:
		a.setFlash(m.kind, m.text)
		if m.newActiveFlow != "" && !a.flows.InFlowList() {
			a.flows.SetActiveFlow(m.newActiveFlow)
		}
		if m.refresh {
			return a, a.refreshAllCmd("")
		}
		return a, nil

	case stepCopiedMsg:
		text := m.text
		if m.advance {
			if hint := a.flows.Advance(m.step, m.field); hint != "" {
				text += " · " + hint
			}
		} else {
			a.flows.MarkCopied(m.step)
		}
		a.setFlash(m.kind, text)
		return a, nil

	case tea.KeyPressMsg:
		return a.handleKey(m)
	}
	return a, nil
}

func (a *App) handleKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	// Active overlays capture input first.
	switch a.overlay {
	case overlayPalette:
		cmd, closed := a.palette.Update(msg)
		if closed {
			a.overlay = overlayNone
		}
		if cmd != nil {
			return a.dispatchCommandID(cmd.ID)
		}
		return a, nil
	case overlayHelp:
		if a.help.Update(msg) {
			a.overlay = overlayNone
		}
		return a, nil
	case overlayTheme:
		chosen, preview, closed := a.picker.Update(msg)
		if preview != "" {
			a.styles = theme.Build(preview, a.cfg.Density)
		}
		if closed {
			a.overlay = overlayNone
			if chosen != "" {
				a.cfg.Theme = chosen
				a.styles = theme.Build(a.cfg.Theme, a.cfg.Density)
				a.persistConfig()
				a.setFlash(flashSuccess, "theme set to "+chosen)
			} else {
				a.styles = theme.Build(a.cfg.Theme, a.cfg.Density)
			}
		}
		return a, nil
	case overlayConfirm:
		confirmed, closed := a.confirm.Update(msg)
		if closed {
			id := a.confirm.ID
			a.overlay = overlayNone
			if confirmed {
				return a.dispatchCommandID(id)
			}
		}
		return a, nil
	case overlayInput:
		val, submitted, closed := a.input.Update(msg)
		if closed {
			id := a.input.ID
			target := a.input.Target
			a.overlay = overlayNone
			a.input = nil
			if submitted {
				if val == "" {
					a.setFlash(flashInfo, "rename canceled (empty name)")
					return a, nil
				}
				if id == "rename_flow" {
					return a, a.renameFlowCmd(target, val)
				}
			}
		}
		return a, nil
	}

	// Live search input bar.
	if a.searching {
		switch msg.String() {
		case "esc":
			a.searching = false
			a.searchBuf = ""
			a.applySearch("")
		case "enter":
			a.searching = false
			a.applySearch(a.searchBuf)
		case "backspace":
			if len(a.searchBuf) > 0 {
				r := []rune(a.searchBuf)
				a.searchBuf = string(r[:len(r)-1])
				a.applySearch(a.searchBuf)
			}
		case "space":
			a.searchBuf += " "
			a.applySearch(a.searchBuf)
		default:
			if msg.Text != "" {
				a.searchBuf += msg.Text
				a.applySearch(a.searchBuf)
			}
		}
		return a, nil
	}

	if msg.String() == "backspace" && a.tab == TabFlows && !a.flows.InFlowList() {
		a.flows.BackToFlows()
		return a, nil
	}

	res := a.keys.Handle(msg.String())
	return a.dispatchAction(res)
}

func (a *App) applySearch(q string) {
	switch a.tab {
	case TabFlows:
		a.flows.SetSearch(q)
	case TabCheck:
		a.checks.SetSearch(q)
	case TabIO:
		a.ioView.SetSearch(q)
	case TabKB:
		a.kbView.SetSearch(q)
	}
}

func (a *App) dispatchAction(res keymap.Result) (tea.Model, tea.Cmd) {
	n := res.EffectiveCount()
	switch res.Action {
	case keymap.ActionQuit:
		return a, tea.Quit
	case keymap.ActionCancel:
		if a.tab == TabFlows {
			if a.flows.HasSelection() {
				a.flows.ClearSelection()
			} else if !a.flows.InFlowList() {
				a.flows.BackToFlows()
			}
		}
		return a, nil
	case keymap.ActionViewFlows:
		a.tab = TabFlows
	case keymap.ActionViewCheck:
		a.tab = TabCheck
	case keymap.ActionViewIO:
		a.tab = TabIO
		a.ioView.SetActiveFlow(a.flows.SelectedFlowName())
	case keymap.ActionViewKB:
		a.tab = TabKB
	case keymap.ActionViewConnections:
		a.tab = TabConnections
	case keymap.ActionFocusLeft:
		a.focus = views.FocusLeft
	case keymap.ActionFocusRight:
		a.focus = views.FocusRight
	case keymap.ActionToggleFocus:
		if a.focus == views.FocusLeft {
			a.focus = views.FocusRight
		} else {
			a.focus = views.FocusLeft
		}
	case keymap.ActionMoveDown:
		a.moveActive(n)
	case keymap.ActionMoveUp:
		a.moveActive(-n)
	case keymap.ActionHalfPageDown:
		a.moveActive(max(1, a.bodyHeight()/2))
	case keymap.ActionHalfPageUp:
		a.moveActive(-max(1, a.bodyHeight()/2))
	case keymap.ActionGoTop:
		a.goTopActive(res.Count)
	case keymap.ActionGoBottom:
		a.goBottomActive()
	case keymap.ActionStartSearch:
		a.searching = true
		a.searchBuf = ""
	case keymap.ActionOpenPalette:
		a.palette.Reset()
		a.overlay = overlayPalette
	case keymap.ActionOpenHelp:
		a.overlay = overlayHelp
	case keymap.ActionOpenThemePicker:
		a.picker = overlay.NewThemePicker(a.cfg.Theme)
		a.overlay = overlayTheme
	case keymap.ActionCycleDensity:
		a.cfg.Density = theme.NextDensity(a.cfg.Density)
		a.styles = theme.Build(a.cfg.Theme, a.cfg.Density)
		a.persistConfig()
		a.setFlash(flashInfo, "density: "+a.cfg.Density)
	case keymap.ActionToggleVisual, keymap.ActionToggleVisualLine:
		switch a.tab {
		case TabFlows:
			a.flows.ToggleSelect()
		case TabKB:
			if mod, marked := a.kbView.ToggleSelectModule(); mod != "" {
				if marked {
					a.setFlash(flashInfo, "marked module: "+mod)
				} else {
					a.setFlash(flashInfo, "unmarked module: "+mod)
				}
			}
		}
	case keymap.ActionFilterErrors:
		a.flows.SetFilter(views.FilterErrors)
		a.setFlash(flashInfo, "filter: ERRORS")
	case keymap.ActionFilterModified:
		switch a.tab {
		case TabIO:
			f := a.ioView.CycleFilter()
			a.setFlash(flashInfo, "I/O filter: "+f)
		case TabKB:
			mod := a.kbView.CycleModule()
			a.setFlash(flashInfo, "KB module: "+mod)
		default:
			a.flows.SetFilter(views.FilterModified)
			a.setFlash(flashInfo, "filter: MODIFIED")
		}
	case keymap.ActionFilterConflicts:
		a.flows.SetFilter(views.FilterConflicts)
		a.setFlash(flashInfo, "filter: CONFLICT")
	case keymap.ActionFilterAll:
		if a.tab == TabIO {
			a.ioView.SetFilter(views.IOFilterAll)
			a.setFlash(flashInfo, "I/O filter: ALL")
		} else {
			a.flows.SetFilter(views.FilterAll)
			a.setFlash(flashInfo, "filter: ALL")
		}
	case keymap.ActionTogglePending:
		if a.tab != TabFlows {
			return a, nil
		}
		if a.flows.Filter() == views.FilterPending {
			a.flows.SetFilter(views.FilterAll)
			a.setFlash(flashInfo, "filter: ALL")
		} else {
			a.flows.SetFilter(views.FilterPending)
			a.setFlash(flashInfo, "filter: PENDING · p to show all")
		}
	case keymap.ActionToggleSidebar:
		a.flows.ToggleSidebar()
	case keymap.ActionActivate:
		if a.tab == TabFlows && a.flows.InFlowList() {
			a.flows.EnterFlow()
			a.ioView.SetActiveFlow(a.flows.SelectedFlowName())
		} else if a.tab == TabFlows {
			return a, a.copyFieldCmd()
		} else if a.tab == TabIO {
			return a, a.yankIOCmd("auto", a.focus == views.FocusRight)
		} else if a.tab == TabKB && a.focus == views.FocusRight {
			if a.kbView.JumpToSibling() {
				a.focus = views.FocusLeft
			}
		}
	case keymap.ActionYankClip:
		if a.tab == TabIO {
			return a, a.yankIOCmd("auto", false)
		}
		return a, a.yankCmd(false)
	case keymap.ActionYankDescription:
		if a.tab == TabIO {
			return a, a.yankIOCmd("description", false)
		}
		if s, ok := a.flows.SelectedStep(); ok && a.tab == TabFlows {
			return a, a.copyTextCmd(s.Name, "description", s.Description)
		}
	case keymap.ActionYankDefaultValue:
		if a.tab == TabIO {
			return a, a.yankIOCmd("default", false)
		}
		if s, ok := a.flows.SelectedStep(); ok && a.tab == TabFlows {
			return a, a.copyTextCmd(s.Name, "default value", s.Default)
		}
	case keymap.ActionYankBootstrap:
		return a, a.yankCmd(true)
	case keymap.ActionYankNextModified:
		s, ok := a.flows.NextPendingUnit()
		if !ok {
			a.setFlash(flashInfo, "no new or modified units pending")
			return a, nil
		}
		return a, a.clipStepCmd(s, 0, false)
	case keymap.ActionLearnClip:
		return a, a.learnCmd()
	case keymap.ActionExportSelected:
		return a, a.exportCmd(false)
	case keymap.ActionExportAll:
		return a, a.exportCmd(true)
	case keymap.ActionRunCheck:
		return a, a.refreshAllCmd("")
	case keymap.ActionBuildContext:
		return a, a.contextCmd()
	case keymap.ActionRenameFlow:
		a.openRenameModal()
		return a, nil
	case keymap.ActionUpdateKB:
		a.confirm = overlay.Confirm{
			ID:      "kb_update_confirm",
			Title:   "Update Action KB",
			Message: "Download the latest Classic Robin Action KB into ~/.padc/kb?",
		}
		a.overlay = overlayConfirm
	}
	return a, nil
}

func (a *App) dispatchCommandID(id string) (tea.Model, tea.Cmd) {
	if numStr, ok := strings.CutPrefix(id, "goto:"); ok {
		if n, err := strconv.Atoi(numStr); err == nil && n > 0 {
			a.goTopActive(n)
		}
		return a, nil
	}
	switch id {
	case "view_flows":
		a.tab = TabFlows
	case "view_check":
		a.tab = TabCheck
	case "view_io":
		a.tab = TabIO
		a.ioView.SetActiveFlow(a.flows.SelectedFlowName())
	case "view_kb":
		a.tab = TabKB
	case "view_connections":
		a.tab = TabConnections
	case "clip":
		return a, a.yankCmd(false)
	case "clip_bootstrap":
		return a, a.yankCmd(true)
	case "learn":
		return a, a.learnCmd()
	case "export_all":
		return a, a.exportCmd(true)
	case "check":
		return a, a.refreshAllCmd("")
	case "context":
		return a, a.contextCmd()
	case "rename":
		a.openRenameModal()
		return a, nil
	case "theme":
		a.picker = overlay.NewThemePicker(a.cfg.Theme)
		a.overlay = overlayTheme
	case "density":
		a.cfg.Density = theme.NextDensity(a.cfg.Density)
		a.styles = theme.Build(a.cfg.Theme, a.cfg.Density)
		a.persistConfig()
		a.setFlash(flashInfo, "density: "+a.cfg.Density)
	case "help":
		a.overlay = overlayHelp
	case "kb_update_confirm":
		svc := a.svc
		return a, func() tea.Msg {
			res, err := svc.KBUpdate(context.Background(), service.KBUpdateRequest{})
			if err != nil {
				return actionResultMsg{kind: flashError, text: "KB update failed: " + err.Error()}
			}
			return actionResultMsg{
				kind:    flashSuccess,
				text:    fmt.Sprintf("KB updated: v%s -> v%s (%d actions)", res.PreviousVersion, res.NewVersion, res.ActionCount),
				refresh: true,
			}
		}
	case "quit":
		return a, tea.Quit
	}
	return a, nil
}

func (a *App) moveActive(delta int) {
	switch a.tab {
	case TabFlows:
		a.flows.Move(delta, a.focus)
	case TabCheck:
		a.checks.Move(delta, a.focus)
	case TabIO:
		a.ioView.Move(delta, a.focus)
	case TabKB:
		a.kbView.Move(delta, a.focus)
	case TabConnections:
		a.conns.Move(delta)
	}
}

func (a *App) goTopActive(n int) {
	switch a.tab {
	case TabFlows:
		a.flows.GoTop(n)
	case TabCheck:
		a.checks.GoTop(n)
	case TabIO:
		a.ioView.GoTop(n)
	case TabKB:
		a.kbView.GoTop(n)
	case TabConnections:
		a.conns.GoTop(n)
	}
}

func (a *App) goBottomActive() {
	switch a.tab {
	case TabFlows:
		a.flows.GoBottom()
	case TabCheck:
		a.checks.GoBottom()
	case TabIO:
		a.ioView.GoBottom()
	case TabKB:
		a.kbView.GoBottom()
	case TabConnections:
		a.conns.GoBottom()
	}
}

func (a *App) yankIOCmd(mode string, advance bool) tea.Cmd {
	it, ok := a.ioView.SelectedItem()
	if !ok {
		return nil
	}
	var label, text string
	switch mode {
	case "description":
		label = "description"
		text = it.Description
	case "default":
		label = "default value"
		text = it.DefaultValue
	default:
		if a.focus == views.FocusRight {
			if f, fok := a.ioView.SelectedField(); fok {
				label = strings.ToLower(f.Label)
				text = f.Value
			}
		} else {
			label = "name"
			text = it.Name
		}
	}
	if strings.TrimSpace(text) == "" {
		a.setFlash(flashInfo, fmt.Sprintf("no %s for %s", label, it.Name))
		return nil
	}
	nextHint := ""
	if advance && a.focus == views.FocusRight {
		if nf, nok := a.ioView.AdvanceField(); nok {
			nextHint = fmt.Sprintf(" · next: %s %s", nf.Label, views.Truncate(nf.Value, 24))
		}
	}
	return func() tea.Msg {
		if err := clipboard.WriteText(text); err != nil {
			return actionResultMsg{kind: flashError, text: "copy failed: " + err.Error()}
		}
		return actionResultMsg{kind: flashSuccess, text: fmt.Sprintf("copied %s for %s%s", label, it.Name, nextHint)}
	}
}

func (a *App) yankCmd(bootstrap bool) tea.Cmd {
	if a.tab == TabKB {
		act, ok := a.kbView.SelectedAction()
		if !ok {
			return nil
		}
		text := act.GoldenExample
		if text == "" {
			text = act.Template
		}
		return func() tea.Msg {
			if err := clipboard.WriteText(text); err != nil {
				return actionResultMsg{kind: flashError, text: "copy failed: " + err.Error()}
			}
			return actionResultMsg{kind: flashSuccess, text: "copied example for " + act.ActionID}
		}
	}
	s, ok := a.flows.SelectedStep()
	switch {
	case !ok:
		return nil
	case s.HasCode && bootstrap:
		return a.clipUnitCmd(s.Unit, true)
	case s.HasCode:
		return a.clipStepCmd(s, 0, false)
	case s.Kind == views.StepVariable && !bootstrap && a.tab == TabFlows:
		return a.copyTextCmd(s.Name, "name", s.Name)
	}
	a.setFlash(flashInfo, s.Name+" has no code to copy")
	return nil
}

// copyFieldCmd copies the highlighted field and then moves on to whatever comes next.
func (a *App) copyFieldCmd() tea.Cmd {
	s, ok := a.flows.SelectedStep()
	f, i, fok := a.flows.SelectedField()
	if !ok || !fok {
		return nil
	}
	if f.Code {
		if s.State == service.StateOutdated {
			a.setFlash(flashInfo, "PAD has a newer version · press e to export it (yy copies anyway)")
			return nil
		}
		return a.clipStepCmd(s, i, true)
	}
	svc := a.svc
	return func() tea.Msg {
		if err := svc.CopyText(f.Value); err != nil {
			return actionResultMsg{kind: flashError, text: "copy failed: " + err.Error()}
		}
		text := fmt.Sprintf("copied %s of %s", strings.ToLower(f.Label), s.Name)
		return stepCopiedMsg{step: s, field: i, advance: true, kind: flashSuccess, text: text}
	}
}

func (a *App) copyTextCmd(name, label, text string) tea.Cmd {
	if strings.TrimSpace(text) == "" {
		a.setFlash(flashInfo, fmt.Sprintf("no %s for %s", label, name))
		return nil
	}
	svc := a.svc
	return func() tea.Msg {
		if err := svc.CopyText(text); err != nil {
			return actionResultMsg{kind: flashError, text: "copy failed: " + err.Error()}
		}
		return actionResultMsg{kind: flashSuccess, text: fmt.Sprintf("copied %s of %s", label, name)}
	}
}

// clipStepCmd clips the step's Robin unit and records it as copied, optionally moving on.
func (a *App) clipStepCmd(s views.Step, field int, advance bool) tea.Cmd {
	clip := a.clipUnitCmd(s.Unit, false)
	return func() tea.Msg {
		msg := clip()
		if res, ok := msg.(actionResultMsg); ok && res.kind != flashError {
			return stepCopiedMsg{step: s, field: field, advance: advance, kind: res.kind, text: res.text}
		}
		return msg
	}
}

func (a *App) clipUnitCmd(row views.FlowRow, bootstrap bool) tea.Cmd {
	svc := a.svc
	flowsDir := a.cfg.FlowsDir
	return func() tea.Msg {
		rep, err := svc.Clip(service.ClipRequest{
			Flow:      row.FlowName,
			Unit:      row.UnitName,
			OutDir:    flowsDir,
			Bootstrap: bootstrap,
		})
		if err != nil {
			return actionResultMsg{kind: flashError, text: err.Error()}
		}
		label := "clipped"
		if bootstrap {
			label = "bootstrapped"
		}
		text := fmt.Sprintf("%s %s / %s", label, rep.FlowName, row.UnitName)
		if len(rep.Units) == 1 {
			if issues := rep.Units[0].Result.IssueSummary(); issues != "" {
				return actionResultMsg{kind: flashWarning, text: text + " · ⚠ " + issues}
			}
		}
		return actionResultMsg{kind: flashSuccess, text: text}
	}
}

func (a *App) learnCmd() tea.Cmd {
	svc := a.svc
	flowsDir := a.cfg.FlowsDir
	flowName := a.flows.SelectedFlowName()
	return func() tea.Msg {
		rep, err := svc.Learn(service.LearnRequest{Flow: flowName, OutDir: flowsDir})
		if err != nil {
			return actionResultMsg{kind: flashError, text: "learn failed: " + err.Error()}
		}
		return actionResultMsg{
			kind:    flashSuccess,
			text:    fmt.Sprintf("learned %d conn, +%d screen, +%d ctrl", rep.ConnectionsLearned, rep.ScreensAdded, rep.ControlsAdded),
			refresh: true,
		}
	}
}

func (a *App) exportCmd(all bool) tea.Cmd {
	svc := a.svc
	flowsDir := a.cfg.FlowsDir
	flowName := ""
	if !all {
		flowName = a.flows.SelectedFlowName()
	}
	return func() tea.Msg {
		rep, err := svc.Export(service.ExportRequest{Flow: flowName, OutDir: flowsDir})
		if err != nil {
			return actionResultMsg{kind: flashError, text: "export failed: " + err.Error()}
		}
		return actionResultMsg{
			kind:    flashSuccess,
			text:    fmt.Sprintf("exported %d flow(s) · written=%d conflicts=%d", len(rep.Flows), rep.TotalWritten, rep.TotalConflicts),
			refresh: true,
		}
	}
}

func (a *App) openRenameModal() {
	target := a.flows.SelectedFlowName()
	if target == "" {
		a.setFlash(flashInfo, "no project selected to rename")
		return
	}
	initial := target
	placeholder := "Enter friendly project name..."
	if looksLikeGUID(target) {
		// Avoid making the user backspace a 36-char GUID.
		initial = ""
		placeholder = target
	}
	a.input = overlay.NewInput(
		"rename_flow",
		"Rename / Alias Project",
		"Current: "+target+" (saves alias to ~/.padc/names.json)",
		target,
		initial,
		placeholder,
	)
	a.overlay = overlayInput
}

func (a *App) renameFlowCmd(flow, newName string) tea.Cmd {
	svc := a.svc
	flowsDir := a.cfg.FlowsDir
	return func() tea.Msg {
		rep, err := svc.RenameFlow(service.RenameFlowRequest{
			Flow:    flow,
			NewName: newName,
			OutDir:  flowsDir,
		})
		if err != nil {
			return actionResultMsg{kind: flashError, text: "rename failed: " + err.Error()}
		}
		return actionResultMsg{
			kind:          flashSuccess,
			text:          fmt.Sprintf("renamed %q -> %q (alias saved)", rep.OldName, rep.NewName),
			refresh:       true,
			newActiveFlow: rep.FolderName,
		}
	}
}

func looksLikeGUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	return s[8] == '-' && s[13] == '-' && s[18] == '-' && s[23] == '-'
}

func (a *App) contextCmd() tea.Cmd {
	svc := a.svc
	flowsDir := a.cfg.FlowsDir
	flowName := a.flows.SelectedFlowName()
	if flowName == "" && a.status != nil && len(a.status.Flows) > 0 {
		flowName = a.status.Flows[0].FlowName
	}
	var modules []string
	if a.tab == TabKB {
		modules = a.kbView.SelectedModules()
	}
	return func() tea.Msg {
		if flowName == "" {
			return actionResultMsg{kind: flashError, text: "no exported flow available for context pack"}
		}
		rep, err := svc.BuildContext(service.ContextRequest{
			Flow:    flowName,
			OutDir:  flowsDir,
			Modules: modules,
			Copy:    true,
		})
		if err != nil {
			return actionResultMsg{kind: flashError, text: "context failed: " + err.Error()}
		}
		return actionResultMsg{
			kind: flashSuccess,
			text: fmt.Sprintf("copied AI Context Pack (%d mod, %d actions, %d B)", len(rep.Pack.Modules), rep.Pack.ActionCount, rep.Pack.Bytes),
		}
	}
}

func (a *App) bodyHeight() int {
	// 1 header line + 2 footer lines.
	return max(5, a.height-3)
}

// View renders the Bubble Tea v2 declarative View.
func (a *App) View() tea.View {
	st := a.styles
	header := a.renderHeader(st)
	bh := a.bodyHeight()

	var body string
	switch a.overlay {
	case overlayPalette:
		body = a.palette.View(a.width, bh, st)
	case overlayHelp:
		body = a.help.View(a.width, bh, st)
	case overlayTheme:
		body = a.picker.View(a.width, bh, st)
	case overlayConfirm:
		body = a.confirm.View(a.width, bh, st)
	case overlayInput:
		body = a.input.View(a.width, bh, st)
	default:
		switch a.tab {
		case TabFlows:
			body = a.flows.View(a.width, bh, a.focus, st)
		case TabCheck:
			body = a.checks.View(a.width, bh, a.focus, st)
		case TabIO:
			body = a.ioView.View(a.width, bh, a.focus, st)
		case TabKB:
			body = a.kbView.View(a.width, bh, a.focus, st)
		case TabConnections:
			body = a.conns.View(a.width, bh, a.focus, st)
		}
	}

	footer := a.renderFooter(st)
	content := lipgloss.JoinVertical(lipgloss.Left, header, body, footer)

	v := tea.NewView(content)
	v.AltScreen = true
	v.WindowTitle = "padc"
	return v
}

func (a *App) renderHeader(st theme.Styles) string {
	tabs := []string{"1 Flows", "2 Check", "3 I/O", "4 Action KB", "5 Connections"}
	renderedTabs := make([]string, len(tabs))
	for i, label := range tabs {
		if Tab(i) == a.tab {
			renderedTabs[i] = st.TabActive.Render(label)
		} else {
			renderedTabs[i] = st.TabInactive.Render(label)
		}
	}
	kbMeta := ""
	if a.kbInfo.Version != "" {
		kbMeta = "KB v" + a.kbInfo.Version
	}
	projectLabel := filepath.Base(a.cfg.FlowsDir)
	if af := a.flows.ActiveFlow(); af != "" {
		projectLabel = views.Truncate(af, 28)
	}
	left := st.Brand.Render("padc") + "  " + st.HeaderMeta.Render(projectLabel+"  "+kbMeta)
	right := strings.Join(renderedTabs, " ")
	gap := max(1, a.width-lipgloss.Width(left)-lipgloss.Width(right)-2)
	return st.Header.Width(a.width).Render(left + strings.Repeat(" ", gap) + right)
}

func (a *App) renderFooter(st theme.Styles) string {
	var line1 string
	switch {
	case a.searching:
		line1 = st.HintBar.Render("/" + a.searchBuf + "▌")
	case a.keys.PendingHint() != "":
		line1 = st.HintBar.Render(a.keys.PendingHint())
	case a.flashText != "" && (a.flashExpiry.IsZero() || time.Now().Before(a.flashExpiry)):
		switch a.flashKind {
		case flashSuccess:
			line1 = st.FlashSuccess.Render(a.flashText)
		case flashWarning:
			line1 = st.BadgeWarning.Render(a.flashText)
		case flashError:
			line1 = st.FlashError.Render(a.flashText)
		default:
			line1 = st.FlashInfo.Render(a.flashText)
		}
	}

	modeTag := ""
	if a.keys.Mode() == keymap.ModeVisual {
		modeTag = "[VISUAL]  "
	}
	line2 := st.HelpBar.Render(modeTag + "j/k move · 1-5 views · / search · : palette · yy clip · L learn · c check · T theme · D density · ? help · q quit")
	return line1 + "\n" + line2
}

func paletteCommands() []overlay.Command {
	return []overlay.Command{
		{ID: "view_flows", Label: "View: Flows & Sync", Shortcut: "1", Category: "View"},
		{ID: "view_check", Label: "View: Check Diagnostics", Shortcut: "2", Category: "View"},
		{ID: "view_io", Label: "View: I/O & Subflows", Shortcut: "3", Category: "View"},
		{ID: "view_kb", Label: "View: Action KB", Shortcut: "4", Category: "View"},
		{ID: "view_connections", Label: "View: Connections & KB", Shortcut: "5", Category: "View"},
		{ID: "clip", Label: "Clip selected unit", Shortcut: "yy", Category: "Sync"},
		{ID: "clip_bootstrap", Label: "Clip Day-0 bootstrap", Shortcut: "yb", Category: "Sync"},
		{ID: "learn", Label: "Learn from PAD Ctrl+C", Shortcut: "L", Category: "Sync"},
		{ID: "export_all", Label: "Export all PAD flows", Shortcut: "E", Category: "Sync"},
		{ID: "rename", Label: "Rename / alias project", Shortcut: "r", Category: "Sync"},
		{ID: "check", Label: "Re-run 3-layer check", Shortcut: "c", Category: "Check"},
		{ID: "context", Label: "Copy AI Context Pack", Shortcut: "x", Category: "KB"},
		{ID: "theme", Label: "Switch theme", Shortcut: "T", Category: "UI"},
		{ID: "density", Label: "Cycle layout density", Shortcut: "D", Category: "UI"},
		{ID: "help", Label: "Open help overlay", Shortcut: "?", Category: "UI"},
		{ID: "quit", Label: "Quit padc", Shortcut: "q", Category: "App"},
	}
}

func snapshotDirMtimes(root string) map[string]int64 {
	snap := make(map[string]int64)
	if strings.TrimSpace(root) == "" {
		return snap
	}
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		name := strings.ToLower(d.Name())
		if strings.HasSuffix(name, ".robin") || name == "flow.io.json" || name == "flow.meta.json" {
			if info, err := d.Info(); err == nil {
				snap[path] = info.ModTime().UnixNano()
			}
		}
		return nil
	})
	return snap
}

func diffSnapshots(prev, cur map[string]int64) string {
	for path, mt := range cur {
		if old, ok := prev[path]; !ok || old != mt {
			return path
		}
	}
	for path := range prev {
		if _, ok := cur[path]; !ok {
			return path
		}
	}
	return ""
}
