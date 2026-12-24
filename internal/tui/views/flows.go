package views

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/Khaym03/padc/internal/robin"
	"github.com/Khaym03/padc/internal/service"
	"github.com/Khaym03/padc/internal/tui/theme"
)

// FlowGroup summarizes one exported project/flow for the top-level selector.
type FlowGroup struct {
	FlowName     string
	FlowID       string
	FlowDir      string
	Description  string
	UnitCount    int
	PendingCnt   int
	State        service.UnitState
	ErrorCount   int
	WarningCount int
}

// FlowRow flattens one exported unit across status and check reports for navigation.
type FlowRow struct {
	FlowName     string
	FlowID       string
	FlowDir      string
	UnitName     string
	RelPath      string
	State        service.UnitState
	Hint         string
	ErrorCount   int
	WarningCount int
	Diagnostics  []robin.Diagnostic
}

// FlowsView implements [1] Flow with two levels:
//  1. Project/Flow selector (activeFlow == "")
//  2. Ordered steps to apply in PAD for the selected project (activeFlow != "").
type FlowsView struct {
	flows         []FlowGroup
	filteredFlows []FlowGroup
	allSteps      []Step
	filtered      []Step
	activeFlow    string
	userBackedOut bool
	flowCursor    int
	filter        FilterMode
	search        string
	cursor        int
	fieldCursor   int
	detailFocus   bool // The right pane has focus, so steps open at their first value.
	codeScroll    int
	codeOverflow  int // Code lines hidden below the pane, as of the last render.
	selected      map[string]bool
	copied        map[string]string // Step key -> stamp of the content copied in this session.
	showSidebar   bool
	previewStamp  string
	previewLines  []string
}

// NewFlowsView constructs an empty FlowsView.
func NewFlowsView() *FlowsView {
	return &FlowsView{
		selected: make(map[string]bool),
		copied:   make(map[string]string),
	}
}

func statePriority(s service.UnitState) int {
	switch s {
	case service.StateConflict:
		return 4
	case service.StateModified:
		return 3
	case service.StateOutdated:
		return 2
	case service.StateNew:
		return 1
	default:
		return 0
	}
}

// SetData rebuilds flow groups and steps from the latest status, check, and I/O reports.
func (v *FlowsView) SetData(status *service.StatusReport, check *service.CheckReport, ioRep *service.FlowIOReport) {
	curKey, curField, curScroll := v.position()

	checkByKey := make(map[string]service.CheckUnitReport)
	flowWarns := make(map[string]int)
	if check != nil {
		for _, f := range check.Flows {
			flowWarns[strings.ToLower(f.FlowName)] = len(f.FlowDiagnostics)
			for _, u := range f.Units {
				checkByKey[strings.ToLower(f.FlowName+"/"+u.RelPath)] = u
			}
		}
	}

	var groups []FlowGroup
	var steps []Step
	if status != nil {
		for _, f := range status.Flows {
			contract := findContract(ioRep, f)
			var rows []FlowRow
			grp := FlowGroup{
				FlowName:     f.FlowName,
				FlowID:       f.FlowID,
				FlowDir:      f.Dir,
				Description:  contract.Description,
				UnitCount:    len(f.Units),
				State:        service.StateSynced,
				WarningCount: flowWarns[strings.ToLower(f.FlowName)],
			}
			for _, u := range f.Units {
				row := FlowRow{
					FlowName: f.FlowName,
					FlowID:   f.FlowID,
					FlowDir:  f.Dir,
					UnitName: u.Name,
					RelPath:  u.RelPath,
					State:    u.State,
					Hint:     u.Hint,
				}
				if cu, ok := checkByKey[strings.ToLower(f.FlowName+"/"+u.RelPath)]; ok {
					row.ErrorCount = cu.ErrorCount
					row.WarningCount = cu.WarningCount
					row.Diagnostics = cu.Diagnostics
				}
				grp.ErrorCount += row.ErrorCount
				grp.WarningCount += row.WarningCount
				rows = append(rows, row)
			}
			flowSteps := buildSteps(f.FlowName, rows, contract)
			for _, s := range flowSteps {
				if statePriority(s.State) > statePriority(grp.State) {
					grp.State = s.State
				}
				if s.Pending() {
					grp.PendingCnt++
				}
			}
			steps = append(steps, flowSteps...)
			groups = append(groups, grp)
		}
	}
	v.flows = groups
	v.allSteps = steps

	// Preserve activeFlow if it still exists; auto-enter when there is a single flow unless user backed out.
	if v.activeFlow != "" {
		stillExists := false
		for _, g := range v.flows {
			if g.FlowName == v.activeFlow {
				stillExists = true
				break
			}
		}
		if !stillExists {
			v.activeFlow = ""
		}
	}
	if v.activeFlow == "" && len(v.flows) == 1 && !v.userBackedOut {
		v.activeFlow = v.flows[0].FlowName
	}

	v.refilter()
	if !v.restorePosition(curKey, curField, curScroll) {
		v.selectFirstPending()
	}
}

func findContract(rep *service.FlowIOReport, flow service.FlowStatus) service.FlowIOContract {
	if rep != nil {
		for _, c := range rep.Flows {
			if strings.EqualFold(c.FlowName, flow.FlowName) {
				return c
			}
		}
	}
	return service.FlowIOContract{FlowName: flow.FlowName}
}

func (v *FlowsView) position() (key string, field, scroll int) {
	if s, ok := v.SelectedStep(); ok {
		return s.Key(), v.fieldCursor, v.codeScroll
	}
	return "", 0, 0
}

// restorePosition keeps the user on the same step after a refresh or filter change.
func (v *FlowsView) restorePosition(key string, field, scroll int) bool {
	for i, s := range v.filtered {
		if key != "" && !v.InFlowList() && s.Key() == key {
			v.cursor = i
			v.fieldCursor = ClampCursor(field, len(s.Fields))
			v.codeScroll = scroll
			v.loadPreview()
			return true
		}
	}
	return false
}

func (v *FlowsView) selectStep(i int) {
	v.cursor = ClampCursor(i, len(v.filtered))
	v.fieldCursor, v.codeScroll, v.codeOverflow = 0, 0, 0
	if s, ok := v.SelectedStep(); ok && !v.detailFocus {
		v.fieldCursor = s.Start
	}
	v.loadPreview()
}

// SetFocus tells the view which pane has focus. Entering the right pane starts at the first value
// (the name), so the user can walk through them in order; leaving it restores the step's shortcut.
func (v *FlowsView) SetFocus(focus FocusPane) {
	if detail := focus == FocusRight; detail != v.detailFocus {
		v.detailFocus = detail
		v.selectStep(v.cursor)
	}
}

// NextField moves to the next value of the selected step, reporting false when there are no more.
func (v *FlowsView) NextField() bool {
	s, ok := v.SelectedStep()
	if !ok || v.fieldCursor+1 >= len(s.Fields) {
		return false
	}
	v.fieldCursor++
	return true
}

func (v *FlowsView) selectFirstPending() {
	for i, s := range v.filtered {
		if s.Pending() {
			v.selectStep(i)
			return
		}
	}
	v.selectStep(0)
}

// InFlowList reports whether the view is currently showing the top-level project/flow list.
func (v *FlowsView) InFlowList() bool {
	return v.activeFlow == ""
}

// ActiveFlow returns the name of the selected flow, or empty when in the flow list.
func (v *FlowsView) ActiveFlow() string {
	return v.activeFlow
}

// SetActiveFlow selects a specific flow by folder name (used after renaming an active flow).
func (v *FlowsView) SetActiveFlow(name string) {
	v.activeFlow = name
	v.userBackedOut = false
	v.refilter()
	v.selectFirstPending()
}

// SelectedFlowName returns the active flow name, or the highlighted flow name in the flow list.
func (v *FlowsView) SelectedFlowName() string {
	if v.activeFlow != "" {
		return v.activeFlow
	}
	if g, ok := v.SelectedFlow(); ok {
		return g.FlowName
	}
	return ""
}

// SelectedFlow returns the currently highlighted FlowGroup when in the flow list.
func (v *FlowsView) SelectedFlow() (FlowGroup, bool) {
	if len(v.filteredFlows) == 0 {
		return FlowGroup{}, false
	}
	v.flowCursor = ClampCursor(v.flowCursor, len(v.filteredFlows))
	return v.filteredFlows[v.flowCursor], true
}

// EnterFlow opens the highlighted flow from the flow list at its first pending step.
func (v *FlowsView) EnterFlow() bool {
	if !v.InFlowList() {
		return false
	}
	g, ok := v.SelectedFlow()
	if !ok {
		return false
	}
	v.activeFlow = g.FlowName
	v.userBackedOut = false
	v.search = ""
	v.refilter()
	v.selectFirstPending()
	return true
}

// BackToFlows returns from a selected flow's steps back to the top-level flow list.
func (v *FlowsView) BackToFlows() bool {
	if v.InFlowList() {
		return false
	}
	prev := v.activeFlow
	v.activeFlow = ""
	v.userBackedOut = true
	v.search = ""
	v.refilter()
	for i, g := range v.filteredFlows {
		if g.FlowName == prev {
			v.flowCursor = i
			break
		}
	}
	return true
}

// SetFilter changes the active filter mode and refreshes the visible slice.
func (v *FlowsView) SetFilter(f FilterMode) {
	v.filter = f
	v.refilterKeepingPosition()
}

// Filter returns the active filter mode.
func (v *FlowsView) Filter() FilterMode {
	return v.filter
}

// SetSearch applies a substring filter across flows (in flow list) or step names (inside a flow).
func (v *FlowsView) SetSearch(q string) {
	v.search = strings.TrimSpace(strings.ToLower(q))
	v.refilterKeepingPosition()
}

func (v *FlowsView) refilterKeepingPosition() {
	key, field, scroll := v.position()
	v.refilter()
	if !v.restorePosition(key, field, scroll) {
		v.selectStep(0)
	}
}

// ToggleSidebar flips the optional live filter sidebar (`ff`).
func (v *FlowsView) ToggleSidebar() {
	v.showSidebar = !v.showSidebar
}

// Move advances the step cursor, or the field cursor and code scroll when the right pane is focused.
func (v *FlowsView) Move(delta int, focus FocusPane) {
	if v.InFlowList() {
		if len(v.filteredFlows) == 0 {
			return
		}
		v.flowCursor = ClampCursor(v.flowCursor+delta, len(v.filteredFlows))
		return
	}
	if focus == FocusRight {
		v.moveDetail(delta)
		return
	}
	if next := ClampCursor(v.cursor+delta, len(v.filtered)); next != v.cursor {
		v.selectStep(next)
	}
}

// moveDetail walks through the fields; once on the code field it scrolls the preview.
func (v *FlowsView) moveDetail(delta int) {
	s, ok := v.SelectedStep()
	if !ok {
		return
	}
	for ; delta > 0; delta-- {
		if v.fieldCursor < len(s.Fields)-1 {
			v.fieldCursor++
		} else if v.codeOverflow > 0 {
			v.codeScroll++
			v.codeOverflow--
		}
	}
	for ; delta < 0; delta++ {
		if v.codeScroll > 0 {
			v.codeScroll--
			v.codeOverflow++
		} else if v.fieldCursor > 0 {
			v.fieldCursor--
		}
	}
}

// GoTop jumps to the first row (or 1-based row n when n > 0).
func (v *FlowsView) GoTop(n int) {
	if v.InFlowList() {
		if n > 0 {
			v.flowCursor = ClampCursor(n-1, len(v.filteredFlows))
		} else {
			v.flowCursor = 0
		}
		return
	}
	v.selectStep(max(0, n-1))
}

// GoBottom jumps to the last row.
func (v *FlowsView) GoBottom() {
	if v.InFlowList() {
		v.flowCursor = ClampCursor(len(v.filteredFlows)-1, len(v.filteredFlows))
		return
	}
	v.selectStep(len(v.filtered) - 1)
}

// ToggleSelect toggles visual selection on the current step.
func (v *FlowsView) ToggleSelect() {
	if v.InFlowList() {
		return
	}
	s, ok := v.SelectedStep()
	if !ok {
		return
	}
	k := s.Key()
	if v.selected[k] {
		delete(v.selected, k)
	} else {
		v.selected[k] = true
	}
}

// HasSelection reports whether any rows are visually marked.
func (v *FlowsView) HasSelection() bool {
	return len(v.selected) > 0
}

// ClearSelection clears all visual selections.
func (v *FlowsView) ClearSelection() {
	clear(v.selected)
}

// SelectedStep returns the currently highlighted step (false when in the top-level flow list).
func (v *FlowsView) SelectedStep() (Step, bool) {
	if v.InFlowList() || len(v.filtered) == 0 {
		return Step{}, false
	}
	v.cursor = ClampCursor(v.cursor, len(v.filtered))
	return v.filtered[v.cursor], true
}

// Selected returns the Robin unit of the highlighted step (false when it has no code).
func (v *FlowsView) Selected() (FlowRow, bool) {
	s, ok := v.SelectedStep()
	return s.Unit, ok && s.HasCode
}

// SelectedField returns the highlighted field of the selected step and its index.
func (v *FlowsView) SelectedField() (StepField, int, bool) {
	s, ok := v.SelectedStep()
	if !ok || len(s.Fields) == 0 {
		return StepField{}, 0, false
	}
	v.fieldCursor = ClampCursor(v.fieldCursor, len(s.Fields))
	return s.Fields[v.fieldCursor], v.fieldCursor, true
}

// MarkCopied remembers that everything in s was copied. Copying does not prove it was pasted,
// so the step stays pending until PAD reports it, and the mark is dropped if the content changes.
func (v *FlowsView) MarkCopied(s Step) {
	v.copied[s.Key()] = s.stamp
}

func (v *FlowsView) isCopied(s Step) bool {
	stamp, ok := v.copied[s.Key()]
	return ok && s.Pending() && stamp == s.stamp
}

// Advance moves on after field of s was copied: to its next field, or to the next pending step
// once s is complete. It returns a short hint describing what comes next.
func (v *FlowsView) Advance(s Step, field int) string {
	next := s.nextField(field)
	done := next == field
	if done {
		v.MarkCopied(s)
	}
	cur, ok := v.SelectedStep()
	if !ok || cur.Key() != s.Key() || v.fieldCursor != field {
		return "" // The user already moved elsewhere.
	}
	if !done {
		v.fieldCursor = next
		return "next: " + s.Fields[next].Label
	}
	if !s.Pending() {
		return ""
	}
	if n, ok := v.nextStep(func(c Step) bool { return c.Pending() && !v.isCopied(c) }, true); ok {
		return "next: " + n.Name
	}
	return "all copied: save in PAD, then press e"
}

// NextPendingUnit locates the next new or modified unit (preferring the active flow, or switching to its flow).
func (v *FlowsView) NextPendingUnit() (Step, bool) {
	return v.nextStep(func(s Step) bool {
		return s.HasCode && (s.State == service.StateNew || s.State == service.StateModified)
	}, false)
}

// nextStep selects the next step matching want, wrapping around and optionally staying in the active flow.
func (v *FlowsView) nextStep(want func(Step) bool, sameFlow bool) (Step, bool) {
	curKey, _, _ := v.position()
	startIdx := -1
	for i, s := range v.allSteps {
		if s.Key() == curKey {
			startIdx = i
			break
		}
	}
	for off := 1; off <= len(v.allSteps); off++ {
		target := v.allSteps[(startIdx+off)%len(v.allSteps)]
		if !want(target) || (sameFlow && target.FlowName != v.activeFlow) {
			continue
		}
		if v.activeFlow != target.FlowName {
			v.activeFlow = target.FlowName
			v.userBackedOut = false
			v.refilter()
		}
		for i, s := range v.filtered {
			if s.Key() == target.Key() {
				v.selectStep(i)
				break
			}
		}
		return target, true
	}
	return Step{}, false
}

// RowCount returns the number of currently visible rows (flows in flow list, or steps inside a flow).
func (v *FlowsView) RowCount() int {
	if v.InFlowList() {
		return len(v.filteredFlows)
	}
	return len(v.filtered)
}

func (v *FlowsView) refilter() {
	matching := make(map[string]bool)
	out := make([]Step, 0, len(v.allSteps))
	for _, s := range v.allSteps {
		if !v.filter.matches(s) {
			continue
		}
		matching[s.FlowName] = true
		if v.activeFlow != "" && s.FlowName != v.activeFlow {
			continue
		}
		if v.search != "" && !strings.Contains(strings.ToLower(s.Name+" "+s.Description+" "+s.Unit.RelPath), v.search) {
			continue
		}
		out = append(out, s)
	}
	v.filtered = out
	v.cursor = ClampCursor(v.cursor, len(v.filtered))

	fOut := make([]FlowGroup, 0, len(v.flows))
	for _, g := range v.flows {
		if v.filter != FilterAll && !matching[g.FlowName] {
			continue
		}
		if v.search != "" && !strings.Contains(strings.ToLower(g.FlowName+" "+g.FlowID), v.search) {
			continue
		}
		fOut = append(fOut, g)
	}
	v.filteredFlows = fOut
	v.flowCursor = ClampCursor(v.flowCursor, len(v.filteredFlows))
}

func (v *FlowsView) loadPreview() {
	s, ok := v.SelectedStep()
	if !ok || !s.HasCode {
		v.previewStamp = ""
		v.previewLines = nil
		return
	}
	if stamp := s.Key() + s.stamp; stamp != v.previewStamp {
		v.previewStamp = stamp
		full := filepath.Join(s.Unit.FlowDir, filepath.FromSlash(s.Unit.RelPath))
		data, err := os.ReadFile(full)
		if err != nil {
			v.previewLines = []string{"(unable to read " + full + ")"}
			return
		}
		norm := strings.ReplaceAll(string(data), "\r\n", "\n")
		v.previewLines = strings.Split(strings.TrimRight(norm, "\n"), "\n")
	}
}

// View renders the Flow split-pane view.
func (v *FlowsView) View(width, height int, focus FocusPane, st theme.Styles) string {
	sidebar := v.renderSidebar(st)
	leftW := max(26, (width*42)/100)
	if v.showSidebar {
		leftW = max(24, ((width-21)*42)/100)
	}
	rightW := max(20, width-leftW-1)
	if v.showSidebar {
		rightW = max(20, width-21-leftW-1)
	}

	left := v.renderLeft(leftW, height, focus == FocusLeft, st)
	right := v.renderRight(rightW, height, focus == FocusRight, st)
	return SplitPane(sidebar, left, right, v.showSidebar, width, height, st)
}

func (v *FlowsView) renderSidebar(st theme.Styles) string {
	var cAll, cPend, cMod, cErr, cCnf, cOut int
	for _, r := range v.allSteps {
		if v.activeFlow != "" && r.FlowName != v.activeFlow {
			continue
		}
		cAll++
		if r.Pending() {
			cPend++
		}
		switch r.State {
		case service.StateModified:
			cMod++
		case service.StateConflict:
			cCnf++
		case service.StateOutdated:
			cOut++
		}
		if r.Unit.ErrorCount > 0 {
			cErr++
		}
	}
	var b strings.Builder
	b.WriteString(st.PaneTitle.Render("Filters"))
	b.WriteString("\n\n")
	line := func(label string, count int, active bool) string {
		prefix := "  "
		if active {
			prefix = "› "
		}
		return fmt.Sprintf("%s%-9s %3d\n", prefix, label, count)
	}
	b.WriteString(line("fa ALL", cAll, v.filter == FilterAll))
	b.WriteString(line("p  PEND", cPend, v.filter == FilterPending))
	b.WriteString(line("fm MOD", cMod, v.filter == FilterModified))
	b.WriteString(line("fe ERR", cErr, v.filter == FilterErrors))
	b.WriteString(line("fc CNF", cCnf, v.filter == FilterConflicts))
	b.WriteString(st.Muted.Render(fmt.Sprintf("   OUT      %3d", cOut)))
	return b.String()
}

func (v *FlowsView) renderLeft(w, h int, focused bool, st theme.Styles) string {
	if v.InFlowList() {
		return v.renderFlowList(w, h, focused, st)
	}

	var b strings.Builder
	pending, copied := 0, 0
	for _, s := range v.allSteps {
		if s.FlowName != v.activeFlow || !s.Pending() {
			continue
		}
		if v.isCopied(s) {
			copied++
		} else {
			pending++
		}
	}
	suffix := " · up to date"
	if pending > 0 {
		suffix = fmt.Sprintf(" · %d pending", pending)
	} else if copied > 0 {
		suffix = fmt.Sprintf(" · %d to confirm (e)", copied)
	}
	if v.filter != FilterAll {
		suffix += " [" + v.filter.Label() + "]"
	}
	title := Truncate(v.activeFlow, max(8, w-lipgloss.Width(suffix)-3)) + suffix
	if focused {
		b.WriteString(st.PaneTitle.Render("▸ " + title))
	} else {
		b.WriteString(st.Muted.Render("  " + title))
	}
	b.WriteByte('\n')

	if len(v.filtered) == 0 {
		b.WriteString(st.Muted.Render("  Nothing matches. Press fa to show all or Esc for projects."))
		return b.String()
	}

	var rows []string
	section, cursorRow := 0, 0
	for i, s := range v.filtered {
		if i == 0 || s.Kind != v.filtered[i-1].Kind {
			section++
			rows = append(rows, st.Muted.Bold(true).Render(fmt.Sprintf(" %d. %s", section, s.Kind.Label())))
		}
		if i == v.cursor {
			cursorRow = len(rows)
		}
		rows = append(rows, v.renderStepRow(s, i == v.cursor, w, st))
	}
	start, end := WindowSlice(len(rows), cursorRow, max(1, h-2))
	b.WriteString(strings.Join(rows[start:end], "\n"))
	return b.String()
}

func (v *FlowsView) renderStepRow(s Step, current bool, w int, st theme.Styles) string {
	mark := " "
	if v.selected[s.Key()] {
		mark = "*"
	}
	tag := "   "
	switch {
	case s.Direction == "Input":
		tag = st.Muted.Render("in ")
	case s.Direction == "Output":
		tag = st.Muted.Render("out")
	case s.Unit.ErrorCount > 0:
		tag = st.BadgeError.Render(fmt.Sprintf("%-3s", fmt.Sprintf("%dE", s.Unit.ErrorCount)))
	case s.Unit.WarningCount > 0:
		tag = st.BadgeWarning.Render(fmt.Sprintf("%-3s", fmt.Sprintf("%dW", s.Unit.WarningCount)))
	}
	icon, label, style := stateLabel(s.State, st)
	if v.isCopied(s) {
		icon, label, style = "○", "copied", st.Muted
	}
	nameW := max(6, w-st.Item.GetHorizontalPadding()-16)
	text := fmt.Sprintf("%s%s %-*s %s %s", mark, style.Render(icon), nameW, Truncate(s.Name, nameW), style.Render(fmt.Sprintf("%-8s", label)), tag)
	switch {
	case current:
		return st.ItemSelected.Width(w).Render(text)
	case v.selected[s.Key()]:
		return st.ItemMarked.Render(text)
	default:
		return st.Item.Render(text)
	}
}

func (v *FlowsView) renderFlowList(w, h int, focused bool, st theme.Styles) string {
	var b strings.Builder
	title := fmt.Sprintf("Projects / Flows (%d)", len(v.filteredFlows))
	if v.filter != FilterAll {
		title += " [" + v.filter.Label() + "]"
	}
	title = Truncate(title, w-3)
	if focused {
		b.WriteString(st.PaneTitle.Render("▸ " + title))
	} else {
		b.WriteString(st.Muted.Render("  " + title))
	}
	b.WriteByte('\n')

	if len(v.filteredFlows) == 0 {
		b.WriteString(st.Muted.Render("  No exported flows. Press E to export from PAD."))
		return b.String()
	}

	avail := max(1, h-2)
	start, end := WindowSlice(len(v.filteredFlows), v.flowCursor, avail)
	nameW := max(6, w-st.Item.GetHorizontalPadding()-19)
	for i := start; i < end; i++ {
		g := v.filteredFlows[i]
		diag := ""
		if g.ErrorCount > 0 {
			diag = st.BadgeError.Render(fmt.Sprintf("%dE", g.ErrorCount))
		} else if g.WarningCount > 0 {
			diag = st.BadgeWarning.Render(fmt.Sprintf("%dW", g.WarningCount))
		}
		icon, label, style := stateLabel(g.State, st)
		if g.PendingCnt > 0 {
			label = fmt.Sprintf("%d pending", g.PendingCnt)
		}
		name := Truncate(g.FlowName, nameW)
		rowText := fmt.Sprintf(" %s %-*s %s %s", style.Render(icon), nameW, name, style.Render(fmt.Sprintf("%-11s", label)), diag)
		if i == v.flowCursor {
			b.WriteString(st.ItemSelected.Width(w).Render(rowText))
		} else {
			b.WriteString(st.Item.Render(rowText))
		}
		b.WriteByte('\n')
	}
	return strings.TrimRight(b.String(), "\n")
}

func (v *FlowsView) renderRight(w, h int, focused bool, st theme.Styles) string {
	if v.InFlowList() {
		return v.renderFlowDetail(w, st)
	}
	s, ok := v.SelectedStep()
	if !ok {
		return st.Muted.Render("  Select a step to see what to do in PAD.")
	}

	hairline := st.Hairline.Render(strings.Repeat("─", max(10, w-2)))
	heading := Truncate(stepHeading(s), w-2)
	var top []string
	if focused {
		top = append(top, st.PaneTitle.Render("▸ "+heading))
	} else {
		top = append(top, st.DetailHeading.Render("  "+heading))
	}
	steps := stepGuide(s)
	if v.isCopied(s) {
		steps = []string{"Copied. After pasting, save the flow in PAD and press e to confirm."}
	}
	var guide []string
	for _, ln := range steps {
		for _, wl := range wrapLines(ln, w-4) {
			guide = append(guide, "  "+st.DetailValue.Render(wl))
		}
	}
	// On tiny panes the fields matter more than the full guide.
	top = append(top, guide[:min(len(guide), max(1, h/2))]...)
	top = append(top, hairline)

	fields, fieldRow := v.renderFields(s, w, st)
	avail := max(1, h-len(top))
	if !s.HasCode {
		start, end := WindowSlice(len(fields), fieldRow, avail)
		return strings.Join(append(top, fields[start:end]...), "\n")
	}

	// Leave at least a third of the pane to the code preview on small terminals.
	start, end := WindowSlice(len(fields), fieldRow, max(1, avail-1-avail/3))
	lines := append(append(top, fields[start:end]...), hairline)
	codeH := max(0, h-len(lines))
	v.codeScroll = min(v.codeScroll, max(0, len(v.previewLines)-codeH))
	v.codeOverflow = max(0, len(v.previewLines)-codeH-v.codeScroll)
	for i := v.codeScroll; i < min(len(v.previewLines), v.codeScroll+codeH); i++ {
		lines = append(lines, st.Muted.Render(fmt.Sprintf("%4d │ ", i+1))+st.Code.Render(Truncate(v.previewLines[i], max(8, w-9))))
	}
	return strings.Join(lines, "\n")
}

// renderFields returns the wrapped field lines and the row where the selected field starts.
func (v *FlowsView) renderFields(s Step, w int, st theme.Styles) ([]string, int) {
	keyW := min(14, max(7, w/2-3))
	var lines []string
	selectedRow := 0
	for i, f := range s.Fields {
		value, valueStyle := f.Value, st.DetailValue
		if f.Code {
			value = fmt.Sprintf("%d line(s)", len(v.previewLines))
			if s.Unit.ErrorCount > 0 || s.Unit.WarningCount > 0 {
				value += fmt.Sprintf(" · %dE %dW (see Check)", s.Unit.ErrorCount, s.Unit.WarningCount)
			}
		}
		if f.Ref {
			valueStyle = st.Muted
		}
		prefix := "  "
		if i == v.fieldCursor {
			prefix = "▸ "
			selectedRow = len(lines)
			valueStyle = st.PaneTitle
		}
		for n, ln := range wrapLines(value, w-keyW-4) {
			key := strings.Repeat(" ", keyW+2)
			if n == 0 {
				key = fmt.Sprintf("%s%-*s", prefix, keyW, Truncate(f.Label, keyW))
			}
			lines = append(lines, st.DetailKey.Render(key)+" "+valueStyle.Render(ln))
		}
	}
	return lines, selectedRow
}

func (v *FlowsView) renderFlowDetail(w int, st theme.Styles) string {
	g, ok := v.SelectedFlow()
	if !ok {
		return st.Muted.Render("  Select a project and press Enter to open it.")
	}
	lines := []string{st.DetailHeading.Render("  " + Truncate(g.FlowName, w-2))}
	add := func(text string, style lipgloss.Style) {
		for _, ln := range wrapLines(text, w-4) {
			lines = append(lines, "  "+style.Render(ln))
		}
	}
	if g.Description != "" {
		add(g.Description, st.DetailValue)
	}
	if g.PendingCnt > 0 {
		add(fmt.Sprintf("%d step(s) to apply in PAD. Press Enter to start.", g.PendingCnt), st.BadgeModified)
	} else {
		add("Nothing to apply in PAD.", st.BadgeSynced)
	}
	add(fmt.Sprintf("%d unit(s) · check: %dE %dW", g.UnitCount, g.ErrorCount, g.WarningCount), st.DetailValue)
	if g.FlowID != "" {
		add("flow_id: "+g.FlowID, st.Muted)
	}
	add("Enter open · r rename/alias · e export · E export all · L learn · c check", st.ActionBarStyle)
	return strings.Join(lines, "\n")
}

func stepHeading(s Step) string {
	kind := map[StepKind]string{StepVariable: strings.ToLower(s.Direction) + " variable", StepSubflow: "subflow", StepMain: "main flow"}[s.Kind]
	state := "up to date"
	switch s.State {
	case service.StateNew:
		state = "new"
	case service.StateModified:
		state = "modified"
	case service.StateConflict:
		state = "conflict"
	case service.StateOutdated:
		state = "outdated"
	}
	return fmt.Sprintf("%s · %s · %s", s.Name, kind, state)
}

// stepGuide explains, in order, what to do in PAD Designer for s.
func stepGuide(s Step) []string {
	switch s.State {
	case service.StateSynced:
		return []string{"Nothing to do: PAD already has this version."}
	case service.StateOutdated:
		return []string{"PAD has a newer version. Press e to export it here."}
	case service.StateConflict:
		return []string{"Changed here and in PAD. Pasting replaces the PAD version, so review it first."}
	}
	if s.Kind == StepVariable {
		if s.State == service.StateModified {
			return []string{"In PAD, edit this variable under Variables > Input / output variables."}
		}
		return []string{"In PAD: Variables > Input / output variables > + > " + s.Direction + ", then paste each value."}
	}
	if s.Kind == StepSubflow && s.State == service.StateNew {
		if !s.HasCode {
			return []string{"1. In PAD, create this subflow.", "2. Its code is not written yet (no .robin file)."}
		}
		return []string{"1. In PAD, create this subflow.", "2. Open it and paste the code."}
	}
	return []string{"In PAD, open " + s.Name + ", press Ctrl+A and paste the code with Ctrl+V."}
}
