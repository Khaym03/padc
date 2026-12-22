package views

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Khaym03/padc/internal/robin"
	"github.com/Khaym03/padc/internal/service"
	"github.com/Khaym03/padc/internal/tui/theme"
)

// FlowGroup summarizes one exported project/flow for the top-level selector.
type FlowGroup struct {
	FlowName     string
	FlowID       string
	FlowDir      string
	UnitCount    int
	State        service.UnitState
	ErrorCount   int
	WarningCount int
	ModifiedCnt  int
	ConflictCnt  int
	OutdatedCnt  int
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

// Key uniquely identifies a FlowRow for visual multi-selection.
func (r FlowRow) Key() string {
	return r.FlowName + "/" + r.RelPath
}

// FlowsView implements [1] Flows & Sync with two levels:
//  1. Project/Flow selector (activeFlow == "")
//  2. Subflow list for the selected project (activeFlow != ""), showing only subflow names.
type FlowsView struct {
	flows         []FlowGroup
	filteredFlows []FlowGroup
	allRows       []FlowRow
	filtered      []FlowRow
	activeFlow    string
	userBackedOut bool
	flowCursor    int
	filter        FilterMode
	search        string
	cursor        int
	detailScroll  int
	selected      map[string]bool
	showSidebar   bool
	previewPath   string
	previewLines  []string
}

// NewFlowsView constructs an empty FlowsView.
func NewFlowsView() *FlowsView {
	return &FlowsView{
		selected: make(map[string]bool),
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

// SetData rebuilds flow groups and unit rows from the latest status and check reports.
func (v *FlowsView) SetData(status *service.StatusReport, check *service.CheckReport) {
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
	var rows []FlowRow
	if status != nil {
		for _, f := range status.Flows {
			grp := FlowGroup{
				FlowName:     f.FlowName,
				FlowID:       f.FlowID,
				FlowDir:      f.Dir,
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
				if statePriority(row.State) > statePriority(grp.State) {
					grp.State = row.State
				}
				switch row.State {
				case service.StateModified:
					grp.ModifiedCnt++
				case service.StateConflict:
					grp.ConflictCnt++
				case service.StateOutdated:
					grp.OutdatedCnt++
				}
				grp.ErrorCount += row.ErrorCount
				grp.WarningCount += row.WarningCount
				rows = append(rows, row)
			}
			groups = append(groups, grp)
		}
	}
	v.flows = groups
	v.allRows = rows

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
	v.loadPreview()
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
	v.loadPreview()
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

// EnterFlow opens the highlighted flow from the flow list to display only its subflows.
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
	v.cursor = 0
	v.detailScroll = 0
	v.search = ""
	v.refilter()
	v.loadPreview()
	return true
}

// BackToFlows returns from a selected flow's subflows back to the top-level flow list.
func (v *FlowsView) BackToFlows() bool {
	if v.InFlowList() {
		return false
	}
	prev := v.activeFlow
	v.activeFlow = ""
	v.userBackedOut = true
	v.detailScroll = 0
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
	v.detailScroll = 0
	v.refilter()
	v.loadPreview()
}

// Filter returns the active filter mode.
func (v *FlowsView) Filter() FilterMode {
	return v.filter
}

// SetSearch applies a substring filter across flows (in flow list) or subflow names (inside a flow).
func (v *FlowsView) SetSearch(q string) {
	v.search = strings.TrimSpace(strings.ToLower(q))
	v.refilter()
	v.loadPreview()
}

// ToggleSidebar flips the optional live filter sidebar (`ff`).
func (v *FlowsView) ToggleSidebar() {
	v.showSidebar = !v.showSidebar
}

// Move advances cursor (or detail scroll when right pane is focused).
func (v *FlowsView) Move(delta int, focus FocusPane) {
	if v.InFlowList() {
		if len(v.filteredFlows) == 0 {
			return
		}
		v.flowCursor = ClampCursor(v.flowCursor+delta, len(v.filteredFlows))
		return
	}
	if focus == FocusRight {
		v.detailScroll = max(0, v.detailScroll+delta)
		maxScroll := max(0, len(v.previewLines)-4)
		if v.detailScroll > maxScroll {
			v.detailScroll = maxScroll
		}
		return
	}
	if len(v.filtered) == 0 {
		return
	}
	v.cursor = ClampCursor(v.cursor+delta, len(v.filtered))
	v.detailScroll = 0
	v.loadPreview()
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
	if n > 0 {
		v.cursor = ClampCursor(n-1, len(v.filtered))
	} else {
		v.cursor = 0
	}
	v.detailScroll = 0
	v.loadPreview()
}

// GoBottom jumps to the last row.
func (v *FlowsView) GoBottom() {
	if v.InFlowList() {
		v.flowCursor = ClampCursor(len(v.filteredFlows)-1, len(v.filteredFlows))
		return
	}
	v.cursor = ClampCursor(len(v.filtered)-1, len(v.filtered))
	v.detailScroll = 0
	v.loadPreview()
}

// ToggleSelect toggles visual selection on the current subflow row.
func (v *FlowsView) ToggleSelect() {
	if v.InFlowList() {
		return
	}
	row, ok := v.Selected()
	if !ok {
		return
	}
	k := row.Key()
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

// Selected returns the currently highlighted FlowRow (false when in the top-level flow list).
func (v *FlowsView) Selected() (FlowRow, bool) {
	if v.InFlowList() || len(v.filtered) == 0 {
		return FlowRow{}, false
	}
	v.cursor = ClampCursor(v.cursor, len(v.filtered))
	return v.filtered[v.cursor], true
}

// NextModified locates the next MODIFIED row (preferring the active flow, or switching to its flow).
func (v *FlowsView) NextModified() (FlowRow, bool) {
	if len(v.allRows) == 0 {
		return FlowRow{}, false
	}
	curKey := ""
	if cur, ok := v.Selected(); ok {
		curKey = cur.Key()
	}
	startIdx := -1
	for i, r := range v.allRows {
		if r.Key() == curKey {
			startIdx = i
			break
		}
	}
	for off := 1; off <= len(v.allRows); off++ {
		idx := (startIdx + off) % len(v.allRows)
		if v.allRows[idx].State == service.StateModified {
			target := v.allRows[idx]
			if v.activeFlow != target.FlowName {
				v.activeFlow = target.FlowName
				v.userBackedOut = false
				v.refilter()
			}
			for fi, fr := range v.filtered {
				if fr.Key() == target.Key() {
					v.cursor = fi
					v.detailScroll = 0
					v.loadPreview()
					break
				}
			}
			return target, true
		}
	}
	return FlowRow{}, false
}

// RowCount returns the number of currently visible rows (flows in flow list, or subflows inside a flow).
func (v *FlowsView) RowCount() int {
	if v.InFlowList() {
		return len(v.filteredFlows)
	}
	return len(v.filtered)
}

func (v *FlowsView) refilter() {
	// Filter top-level flows.
	fOut := make([]FlowGroup, 0, len(v.flows))
	for _, g := range v.flows {
		switch v.filter {
		case FilterErrors:
			if g.ErrorCount == 0 {
				continue
			}
		case FilterModified:
			if g.ModifiedCnt == 0 {
				continue
			}
		case FilterConflicts:
			if g.ConflictCnt == 0 {
				continue
			}
		}
		if v.search != "" {
			hay := strings.ToLower(g.FlowName + " " + g.FlowID)
			if !strings.Contains(hay, v.search) {
				continue
			}
		}
		fOut = append(fOut, g)
	}
	v.filteredFlows = fOut
	v.flowCursor = ClampCursor(v.flowCursor, len(v.filteredFlows))

	// Filter subflows for the active flow.
	out := make([]FlowRow, 0, len(v.allRows))
	for _, r := range v.allRows {
		if v.activeFlow != "" && r.FlowName != v.activeFlow {
			continue
		}
		switch v.filter {
		case FilterErrors:
			if r.ErrorCount == 0 {
				continue
			}
		case FilterModified:
			if r.State != service.StateModified {
				continue
			}
		case FilterConflicts:
			if r.State != service.StateConflict {
				continue
			}
		}
		if v.search != "" {
			hay := strings.ToLower(r.UnitName + " " + r.RelPath)
			if !strings.Contains(hay, v.search) {
				continue
			}
		}
		out = append(out, r)
	}
	v.filtered = out
	v.cursor = ClampCursor(v.cursor, len(v.filtered))
}

func (v *FlowsView) loadPreview() {
	row, ok := v.Selected()
	if !ok {
		v.previewPath = ""
		v.previewLines = nil
		return
	}
	full := filepath.Join(row.FlowDir, filepath.FromSlash(row.RelPath))
	if full == v.previewPath && len(v.previewLines) > 0 {
		return
	}
	v.previewPath = full
	data, err := os.ReadFile(full)
	if err != nil {
		v.previewLines = []string{"(unable to read " + full + ")"}
		return
	}
	norm := strings.ReplaceAll(string(data), "\r\n", "\n")
	v.previewLines = strings.Split(strings.TrimRight(norm, "\n"), "\n")
}

// View renders the Flows & Sync split-pane view.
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
	var cAll, cMod, cErr, cCnf, cOut int
	for _, r := range v.allRows {
		if v.activeFlow != "" && r.FlowName != v.activeFlow {
			continue
		}
		cAll++
		switch r.State {
		case service.StateModified:
			cMod++
		case service.StateConflict:
			cCnf++
		case service.StateOutdated:
			cOut++
		}
		if r.ErrorCount > 0 {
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
	title := fmt.Sprintf("%s [%s] (%d)", Truncate(v.activeFlow, max(12, w-18)), v.filter.Label(), len(v.filtered))
	if focused {
		b.WriteString(st.PaneTitle.Render("▸ " + title))
	} else {
		b.WriteString(st.Muted.Render("  " + title))
	}
	b.WriteByte('\n')

	avail := max(1, h-2)
	if len(v.filtered) == 0 {
		b.WriteString(st.Muted.Render("  No matching subflows. Press fa to reset filter or Esc for flows."))
		return b.String()
	}

	start, end := WindowSlice(len(v.filtered), v.cursor, avail)
	nameW := max(10, w-14)
	for i := start; i < end; i++ {
		r := v.filtered[i]
		mark := " "
		if v.selected[r.Key()] {
			mark = "*"
		}
		diag := st.BadgeSynced.Render("✓")
		if r.ErrorCount > 0 {
			diag = st.BadgeError.Render(fmt.Sprintf("%dE", r.ErrorCount))
		} else if r.WarningCount > 0 {
			diag = st.BadgeWarning.Render(fmt.Sprintf("%dW", r.WarningCount))
		}
		name := Truncate(r.UnitName, nameW)
		rowText := fmt.Sprintf("%s %s %-*s %s", mark, BadgeForState(r.State, st), nameW, name, diag)
		if i == v.cursor {
			b.WriteString(st.ItemSelected.Width(w).Render(rowText))
		} else if v.selected[r.Key()] {
			b.WriteString(st.ItemMarked.Render(rowText))
		} else {
			b.WriteString(st.Item.Render(rowText))
		}
		b.WriteByte('\n')
	}
	return strings.TrimRight(b.String(), "\n")
}

func (v *FlowsView) renderFlowList(w, h int, focused bool, st theme.Styles) string {
	var b strings.Builder
	title := fmt.Sprintf("Projects / Flows [%s] (%d)", v.filter.Label(), len(v.filteredFlows))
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
	nameW := max(10, w-19)
	for i := start; i < end; i++ {
		g := v.filteredFlows[i]
		diag := st.BadgeSynced.Render("✓")
		if g.ErrorCount > 0 {
			diag = st.BadgeError.Render(fmt.Sprintf("%dE", g.ErrorCount))
		} else if g.WarningCount > 0 {
			diag = st.BadgeWarning.Render(fmt.Sprintf("%dW", g.WarningCount))
		}
		countTag := st.Muted.Render(fmt.Sprintf("(%2d)", g.UnitCount))
		name := Truncate(g.FlowName, nameW)
		rowText := fmt.Sprintf("  %s %-*s %s %s", BadgeForState(g.State, st), nameW, name, countTag, diag)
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
		g, ok := v.SelectedFlow()
		if !ok {
			return st.Muted.Render("  Select a project and press Enter to browse its subflows.")
		}
		var b strings.Builder
		b.WriteString(st.DetailHeading.Render("  " + g.FlowName))
		b.WriteByte('\n')
		if g.FlowID != "" {
			fmt.Fprintf(&b, "  %s %s\n", st.DetailKey.Render("flow_id:"), st.DetailValue.Render(g.FlowID))
		}
		fmt.Fprintf(&b, "  %s %d subflow(s)/unit(s)  %s %s\n",
			st.DetailKey.Render("units:  "), g.UnitCount,
			st.DetailKey.Render("state:"), BadgeForState(g.State, st))
		fmt.Fprintf(&b, "  %s %dE %dW  (mod=%d cnf=%d out=%d)\n",
			st.DetailKey.Render("check:  "), g.ErrorCount, g.WarningCount, g.ModifiedCnt, g.ConflictCnt, g.OutdatedCnt)
		b.WriteString("  " + st.ActionBarStyle.Render("Enter open subflows · r rename/alias · e export · E export all · L learn · c check") + "\n")
		return strings.TrimRight(b.String(), "\n")
	}

	row, ok := v.Selected()
	if !ok {
		return st.Muted.Render("  Select a subflow to preview.")
	}
	var b strings.Builder
	heading := row.UnitName + "  (" + Truncate(row.FlowName, max(12, w-len(row.UnitName)-8)) + ")"
	if focused {
		b.WriteString(st.PaneTitle.Render("▸ " + heading))
	} else {
		b.WriteString(st.DetailHeading.Render("  " + heading))
	}
	b.WriteByte('\n')
	fmt.Fprintf(&b, "  %s %s  %s %s  %s %dE %dW\n",
		st.DetailKey.Render("file:"), st.DetailValue.Render(row.RelPath),
		st.DetailKey.Render("state:"), BadgeForState(row.State, st),
		st.DetailKey.Render("check:"), row.ErrorCount, row.WarningCount)
	b.WriteString("  " + st.ActionBarStyle.Render("Esc flows · r rename · yy clip · yb bootstrap · yn next modified · L learn · e export") + "\n")
	b.WriteString(st.Hairline.Render(strings.Repeat("─", max(10, w-2))) + "\n")

	avail := max(1, h-5)
	start := min(v.detailScroll, max(0, len(v.previewLines)-1))
	end := min(len(v.previewLines), start+avail)
	for i := start; i < end; i++ {
		lineNum := st.Muted.Render(fmt.Sprintf("%4d │ ", i+1))
		b.WriteString(lineNum + st.Code.Render(Truncate(v.previewLines[i], max(8, w-9))) + "\n")
	}
	return strings.TrimRight(b.String(), "\n")
}
