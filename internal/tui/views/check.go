package views

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Khaym03/padc/internal/robin"
	"github.com/Khaym03/padc/internal/service"
	"github.com/Khaym03/padc/internal/tui/theme"
)

// CheckUnitItem represents one unit sorted by severity in [2] Check.
type CheckUnitItem struct {
	FlowName     string
	UnitName     string
	RelPath      string
	ErrorCount   int
	WarningCount int
	Diagnostics  []robin.Diagnostic
}

// CheckView implements [2] Check.
type CheckView struct {
	items      []CheckUnitItem
	filtered   []CheckUnitItem
	multiFlow  bool
	search     string
	cursor     int
	diagCursor int
}

// NewCheckView constructs an empty CheckView.
func NewCheckView() *CheckView {
	return &CheckView{}
}

// SetReport updates units sorted by severity (errors desc, warnings desc, name asc).
func (v *CheckView) SetReport(rep *service.CheckReport) {
	var items []CheckUnitItem
	if rep != nil {
		for _, f := range rep.Flows {
			if len(f.FlowDiagnostics) > 0 {
				items = append(items, CheckUnitItem{
					FlowName:     f.FlowName,
					UnitName:     "(flow)",
					RelPath:      "flow.meta.json",
					WarningCount: len(f.FlowDiagnostics),
					Diagnostics:  f.FlowDiagnostics,
				})
			}
			for _, u := range f.Units {
				items = append(items, CheckUnitItem{
					FlowName:     f.FlowName,
					UnitName:     u.Name,
					RelPath:      u.RelPath,
					ErrorCount:   u.ErrorCount,
					WarningCount: u.WarningCount,
					Diagnostics:  u.Diagnostics,
				})
			}
		}
	}
	slices.SortFunc(items, func(a, b CheckUnitItem) int {
		if a.ErrorCount != b.ErrorCount {
			return b.ErrorCount - a.ErrorCount
		}
		if a.WarningCount != b.WarningCount {
			return b.WarningCount - a.WarningCount
		}
		return strings.Compare(strings.ToLower(a.FlowName+a.UnitName), strings.ToLower(b.FlowName+b.UnitName))
	})
	v.items = items
	seenFlows := make(map[string]struct{})
	for _, it := range items {
		seenFlows[it.FlowName] = struct{}{}
	}
	v.multiFlow = len(seenFlows) > 1
	v.refilter()
}

// SetSearch filters check units by flow/unit name.
func (v *CheckView) SetSearch(q string) {
	v.search = strings.TrimSpace(strings.ToLower(q))
	v.refilter()
}

// Move moves the unit cursor (left) or diagnostic cursor (right).
func (v *CheckView) Move(delta int, focus FocusPane) {
	if focus == FocusRight {
		if cur, ok := v.Selected(); ok {
			v.diagCursor = ClampCursor(v.diagCursor+delta, len(cur.Diagnostics))
		}
		return
	}
	v.cursor = ClampCursor(v.cursor+delta, len(v.filtered))
	v.diagCursor = 0
}

// GoTop jumps to the first row (or 1-based row n).
func (v *CheckView) GoTop(n int) {
	if n > 0 {
		v.cursor = ClampCursor(n-1, len(v.filtered))
	} else {
		v.cursor = 0
	}
	v.diagCursor = 0
}

// GoBottom jumps to the last unit.
func (v *CheckView) GoBottom() {
	v.cursor = ClampCursor(len(v.filtered)-1, len(v.filtered))
	v.diagCursor = 0
}

// Selected returns the highlighted CheckUnitItem.
func (v *CheckView) Selected() (CheckUnitItem, bool) {
	if len(v.filtered) == 0 {
		return CheckUnitItem{}, false
	}
	v.cursor = ClampCursor(v.cursor, len(v.filtered))
	return v.filtered[v.cursor], true
}

func (v *CheckView) refilter() {
	out := make([]CheckUnitItem, 0, len(v.items))
	for _, it := range v.items {
		if v.search != "" {
			if !strings.Contains(strings.ToLower(it.FlowName+" "+it.UnitName), v.search) {
				continue
			}
		}
		out = append(out, it)
	}
	v.filtered = out
	v.cursor = ClampCursor(v.cursor, len(v.filtered))
	v.diagCursor = 0
}

// View renders the Check split-pane view.
func (v *CheckView) View(width, height int, focus FocusPane, st theme.Styles) string {
	leftW := max(26, (width*42)/100)
	rightW := max(20, width-leftW-1)
	return SplitPane("", v.renderLeft(leftW, height, focus == FocusLeft, st), v.renderRight(rightW, height, focus == FocusRight, st), false, width, height, st)
}

func (v *CheckView) renderLeft(w, h int, focused bool, st theme.Styles) string {
	var b strings.Builder
	title := fmt.Sprintf("Check Units (%d)", len(v.filtered))
	if focused {
		b.WriteString(st.PaneTitle.Render("▸ " + title))
	} else {
		b.WriteString(st.Muted.Render("  " + title))
	}
	b.WriteByte('\n')

	if len(v.filtered) == 0 {
		b.WriteString(st.Muted.Render("  No check results yet. Press c to run 3-layer check."))
		return b.String()
	}

	avail := max(1, h-2)
	start, end := WindowSlice(len(v.filtered), v.cursor, avail)
	for i := start; i < end; i++ {
		it := v.filtered[i]
		badge := st.BadgeSynced.Render("✓     ")
		if it.ErrorCount > 0 || it.WarningCount > 0 {
			badge = fmt.Sprintf("%s %s",
				st.BadgeError.Render(fmt.Sprintf("%dE", it.ErrorCount)),
				st.BadgeWarning.Render(fmt.Sprintf("%dW", it.WarningCount)))
		}
		nameW := max(10, w-12)
		display := it.UnitName
		if v.multiFlow {
			display = it.UnitName + " · " + it.FlowName
		}
		label := fmt.Sprintf(" %-*s %s", nameW, Truncate(display, nameW), badge)
		if i == v.cursor {
			b.WriteString(st.ItemSelected.Width(w).Render(label))
		} else {
			b.WriteString(st.Item.Render(label))
		}
		b.WriteByte('\n')
	}
	return strings.TrimRight(b.String(), "\n")
}

func (v *CheckView) renderRight(w, h int, focused bool, st theme.Styles) string {
	it, ok := v.Selected()
	if !ok {
		return st.Muted.Render("  Select a unit to inspect diagnostics.")
	}
	var b strings.Builder
	heading := fmt.Sprintf("%s / %s (%dE %dW)", it.FlowName, it.UnitName, it.ErrorCount, it.WarningCount)
	if focused {
		b.WriteString(st.PaneTitle.Render("▸ " + heading))
	} else {
		b.WriteString(st.DetailHeading.Render("  " + heading))
	}
	b.WriteByte('\n')
	b.WriteString(st.Hairline.Render(strings.Repeat("─", max(10, w-2))) + "\n")

	if len(it.Diagnostics) == 0 {
		b.WriteString(st.BadgeSynced.Render("  ✓ Clean — zero errors or warnings across all layers."))
		return b.String()
	}

	avail := max(1, (h-3)/3)
	start, end := WindowSlice(len(it.Diagnostics), v.diagCursor, avail)
	for i := start; i < end; i++ {
		d := it.Diagnostics[i]
		prefix := "  "
		if i == v.diagCursor {
			prefix = "› "
		}
		loc := fmt.Sprintf("L%d", d.Line)
		if d.Line <= 0 {
			loc = "flow"
		}
		header := fmt.Sprintf("%s%s %s %s", prefix, BadgeForLayer(d.Layer, st), loc, d.Rule)
		if i == v.diagCursor {
			b.WriteString(st.ItemSelected.Width(w).Render(Truncate(header, w)))
		} else {
			b.WriteString(header)
		}
		b.WriteByte('\n')
		b.WriteString("    " + st.DetailValue.Render(Truncate(d.Message, max(10, w-6))) + "\n")
		if d.Suggestion != "" {
			b.WriteString("    " + st.BadgeModified.Render("hint: "+Truncate(d.Suggestion, max(10, w-12))) + "\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}
