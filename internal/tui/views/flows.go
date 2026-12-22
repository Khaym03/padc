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

// FlowsView implements [1] Flows & Sync.
type FlowsView struct {
	allRows      []FlowRow
	filtered     []FlowRow
	filter       FilterMode
	search       string
	cursor       int
	detailScroll int
	selected     map[string]bool
	showSidebar  bool
	previewPath  string
	previewLines []string
}

// NewFlowsView constructs an empty FlowsView.
func NewFlowsView() *FlowsView {
	return &FlowsView{
		selected: make(map[string]bool),
	}
}

// SetData rebuilds flow rows from the latest status and check reports.
func (v *FlowsView) SetData(status *service.StatusReport, check *service.CheckReport) {
	checkByKey := make(map[string]service.CheckUnitReport)
	if check != nil {
		for _, f := range check.Flows {
			for _, u := range f.Units {
				checkByKey[strings.ToLower(f.FlowName+"/"+u.RelPath)] = u
			}
		}
	}

	var rows []FlowRow
	if status != nil {
		for _, f := range status.Flows {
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
				rows = append(rows, row)
			}
		}
	}
	v.allRows = rows
	v.refilter()
	v.loadPreview()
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

// SetSearch applies a substring filter across flow name and unit name.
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
	v.cursor = ClampCursor(len(v.filtered)-1, len(v.filtered))
	v.detailScroll = 0
	v.loadPreview()
}

// ToggleSelect toggles visual selection on the current row.
func (v *FlowsView) ToggleSelect() {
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

// ClearSelection clears all visual selections.
func (v *FlowsView) ClearSelection() {
	clear(v.selected)
}

// Selected returns the currently highlighted FlowRow.
func (v *FlowsView) Selected() (FlowRow, bool) {
	if len(v.filtered) == 0 {
		return FlowRow{}, false
	}
	v.cursor = ClampCursor(v.cursor, len(v.filtered))
	return v.filtered[v.cursor], true
}

// NextModified locates the next MODIFIED row after the current cursor (wrapping around).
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

// RowCount returns the number of currently visible rows.
func (v *FlowsView) RowCount() int {
	return len(v.filtered)
}

func (v *FlowsView) refilter() {
	out := make([]FlowRow, 0, len(v.allRows))
	for _, r := range v.allRows {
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
			hay := strings.ToLower(r.FlowName + " " + r.UnitName + " " + r.RelPath)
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
	var cMod, cErr, cCnf, cOut int
	for _, r := range v.allRows {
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
	b.WriteString(line("fa ALL", len(v.allRows), v.filter == FilterAll))
	b.WriteString(line("fm MOD", cMod, v.filter == FilterModified))
	b.WriteString(line("fe ERR", cErr, v.filter == FilterErrors))
	b.WriteString(line("fc CNF", cCnf, v.filter == FilterConflicts))
	b.WriteString(st.Muted.Render(fmt.Sprintf("   OUT      %3d", cOut)))
	return b.String()
}

func (v *FlowsView) renderLeft(w, h int, focused bool, st theme.Styles) string {
	var b strings.Builder
	title := fmt.Sprintf("Flows & Sync [%s] (%d)", v.filter.Label(), len(v.filtered))
	if focused {
		b.WriteString(st.PaneTitle.Render("▸ " + title))
	} else {
		b.WriteString(st.Muted.Render("  " + title))
	}
	b.WriteByte('\n')

	avail := max(1, h-2)
	if len(v.filtered) == 0 {
		b.WriteString(st.Muted.Render("  No matching units. Press e/E to export or fa to reset filter."))
		return b.String()
	}

	start, end := WindowSlice(len(v.filtered), v.cursor, avail)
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
		name := Truncate(r.FlowName+" / "+r.UnitName, max(10, w-15))
		rowText := fmt.Sprintf("%s %s %-*s %s", mark, BadgeForState(r.State, st), max(10, w-15), name, diag)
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

func (v *FlowsView) renderRight(w, h int, focused bool, st theme.Styles) string {
	row, ok := v.Selected()
	if !ok {
		return st.Muted.Render("  Select a flow unit to preview.")
	}
	var b strings.Builder
	heading := row.FlowName + " / " + row.UnitName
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
	b.WriteString("  " + st.ActionBarStyle.Render("yy clip · yb bootstrap · yn next modified · L learn · e export") + "\n")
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
