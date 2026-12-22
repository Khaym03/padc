package views

import (
	"fmt"
	"strings"

	"github.com/Khaym03/padc/internal/kb"
	"github.com/Khaym03/padc/internal/tui/theme"
)

// KBView implements [3] Action KB fuzzy search & sibling navigation.
type KBView struct {
	idx             *kb.Index
	modules         []string
	moduleIdx       int // -1 means all modules
	query           string
	results         []kb.SearchResult
	cursor          int
	siblingCursor   int
	selectedModules map[string]bool
}

// NewKBView constructs a KBView (index may be attached later via SetIndex).
func NewKBView() *KBView {
	return &KBView{
		moduleIdx:       -1,
		selectedModules: make(map[string]bool),
	}
}

// SetIndex binds the loaded Action KB index and runs an initial listing.
func (v *KBView) SetIndex(idx *kb.Index) {
	v.idx = idx
	v.modules = nil
	if idx != nil {
		for _, m := range idx.Modules() {
			v.modules = append(v.modules, m.Name)
		}
	}
	v.refresh()
}

// SetSearch updates the fuzzy search query.
func (v *KBView) SetSearch(q string) {
	v.query = q
	v.refresh()
}

// CycleModule cycles the active module filter (`fm` in KB view).
func (v *KBView) CycleModule() string {
	if len(v.modules) == 0 {
		return "ALL"
	}
	v.moduleIdx++
	if v.moduleIdx >= len(v.modules) {
		v.moduleIdx = -1
	}
	v.refresh()
	return v.ActiveModule()
}

// ActiveModule returns the active module filter name or "ALL".
func (v *KBView) ActiveModule() string {
	if v.moduleIdx < 0 || v.moduleIdx >= len(v.modules) {
		return "ALL"
	}
	return v.modules[v.moduleIdx]
}

// ToggleSelectModule marks/unmarks the current action's module for AI Context Pack generation.
func (v *KBView) ToggleSelectModule() (string, bool) {
	act, ok := v.SelectedAction()
	if !ok {
		return "", false
	}
	if v.selectedModules[act.Module] {
		delete(v.selectedModules, act.Module)
		return act.Module, false
	}
	v.selectedModules[act.Module] = true
	return act.Module, true
}

// SelectedModules returns marked modules (or the current action's module if none marked).
func (v *KBView) SelectedModules() []string {
	if len(v.selectedModules) > 0 {
		out := make([]string, 0, len(v.selectedModules))
		for m := range v.selectedModules {
			out = append(out, m)
		}
		return out
	}
	if act, ok := v.SelectedAction(); ok {
		return []string{act.Module}
	}
	return nil
}

// Move moves the action cursor (left) or sibling selector cursor (right).
func (v *KBView) Move(delta int, focus FocusPane) {
	if focus == FocusRight {
		if act, ok := v.SelectedAction(); ok && len(act.SiblingSelectors) > 0 {
			v.siblingCursor = ClampCursor(v.siblingCursor+delta, len(act.SiblingSelectors))
		}
		return
	}
	v.cursor = ClampCursor(v.cursor+delta, len(v.results))
	v.siblingCursor = 0
}

// GoTop jumps to the first action (or 1-based row n).
func (v *KBView) GoTop(n int) {
	if n > 0 {
		v.cursor = ClampCursor(n-1, len(v.results))
	} else {
		v.cursor = 0
	}
	v.siblingCursor = 0
}

// GoBottom jumps to the last visible action.
func (v *KBView) GoBottom() {
	v.cursor = ClampCursor(len(v.results)-1, len(v.results))
	v.siblingCursor = 0
}

// JumpToSibling navigates directly to the highlighted sibling selector.
func (v *KBView) JumpToSibling() bool {
	act, ok := v.SelectedAction()
	if !ok || len(act.SiblingSelectors) == 0 {
		return false
	}
	v.siblingCursor = ClampCursor(v.siblingCursor, len(act.SiblingSelectors))
	target := act.SiblingSelectors[v.siblingCursor]
	v.query = target
	v.moduleIdx = -1
	v.refresh()
	return len(v.results) > 0
}

// SelectedAction returns the full *kb.Action for the highlighted hit.
func (v *KBView) SelectedAction() (*kb.Action, bool) {
	if v.idx == nil || len(v.results) == 0 {
		return nil, false
	}
	v.cursor = ClampCursor(v.cursor, len(v.results))
	return v.idx.Get(v.results[v.cursor].ActionID)
}

func (v *KBView) refresh() {
	if v.idx == nil {
		v.results = nil
		return
	}
	mod := ""
	if v.moduleIdx >= 0 && v.moduleIdx < len(v.modules) {
		mod = v.modules[v.moduleIdx]
	}
	v.results = v.idx.Search(v.query, kb.SearchOptions{Module: mod, Limit: 100})
	v.cursor = ClampCursor(v.cursor, len(v.results))
	v.siblingCursor = 0
}

// View renders the Action KB split-pane view.
func (v *KBView) View(width, height int, focus FocusPane, st theme.Styles) string {
	leftW := max(28, (width*42)/100)
	rightW := max(20, width-leftW-1)
	return SplitPane("", v.renderLeft(leftW, height, focus == FocusLeft, st), v.renderRight(rightW, height, focus == FocusRight, st), false, width, height, st)
}

func (v *KBView) renderLeft(w, h int, focused bool, st theme.Styles) string {
	var b strings.Builder
	title := fmt.Sprintf("Action KB [%s] (%d)", v.ActiveModule(), len(v.results))
	if focused {
		b.WriteString(st.PaneTitle.Render("▸ " + title))
	} else {
		b.WriteString(st.Muted.Render("  " + title))
	}
	b.WriteByte('\n')

	if len(v.results) == 0 {
		b.WriteString(st.Muted.Render("  No matching Classic Robin actions."))
		return b.String()
	}

	avail := max(1, h-2)
	start, end := WindowSlice(len(v.results), v.cursor, avail)
	for i := start; i < end; i++ {
		r := v.results[i]
		mark := " "
		if v.selectedModules[r.Module] {
			mark = "*"
		}
		line := fmt.Sprintf("%s %s", mark, Truncate(r.ActionID, max(10, w-4)))
		if i == v.cursor {
			b.WriteString(st.ItemSelected.Width(w).Render(line))
		} else if v.selectedModules[r.Module] {
			b.WriteString(st.ItemMarked.Render(line))
		} else {
			b.WriteString(st.Item.Render(line))
		}
		b.WriteByte('\n')
	}
	return strings.TrimRight(b.String(), "\n")
}

func (v *KBView) renderRight(w, _ int, focused bool, st theme.Styles) string {
	act, ok := v.SelectedAction()
	if !ok {
		return st.Muted.Render("  Select an action to view its specification.")
	}
	var b strings.Builder
	if focused {
		b.WriteString(st.PaneTitle.Render("▸ " + act.ActionID))
	} else {
		b.WriteString(st.DetailHeading.Render("  " + act.ActionID))
	}
	b.WriteByte('\n')
	fmt.Fprintf(&b, "  %s %s  %s %v\n",
		st.DetailKey.Render("module:"), st.DetailValue.Render(act.Module),
		st.DetailKey.Render("needs_ui:"), act.NeedsUISelector)
	b.WriteString("  " + st.ActionBarStyle.Render("yy copy example · x copy AI context · fm module · Enter sibling") + "\n")
	b.WriteString(st.Hairline.Render(strings.Repeat("─", max(10, w-2))) + "\n")

	b.WriteString(st.DetailKey.Render("  Template:") + "\n")
	b.WriteString("  " + st.Code.Render(Truncate(act.Template, max(10, w-4))) + "\n")
	if act.GoldenExample != "" {
		b.WriteString(st.DetailKey.Render("  Golden Example:") + "\n")
		b.WriteString("  " + st.Code.Render(Truncate(act.GoldenExample, max(10, w-4))) + "\n")
	}

	if len(act.InputParams) > 0 {
		b.WriteString(st.PaneTitle.Render("\n  Inputs") + "\n")
		for i, p := range act.InputParams {
			if i >= 8 {
				fmt.Fprintf(&b, "  %s\n", st.Muted.Render(fmt.Sprintf("... +%d more", len(act.InputParams)-i)))
				break
			}
			extra := ""
			if len(p.EnumValues) > 0 {
				extra = " [" + strings.Join(p.EnumValues[:min(4, len(p.EnumValues))], ", ") + "]"
			}
			fmt.Fprintf(&b, "  - %s (%s)%s\n", p.Name, p.Type, Truncate(extra, max(8, w-24)))
		}
	}

	if len(act.OutputParams) > 0 {
		outs := make([]string, len(act.OutputParams))
		for i, o := range act.OutputParams {
			outs[i] = o.Name + " (" + o.Type + ")"
		}
		b.WriteString(st.PaneTitle.Render("\n  Outputs") + "\n")
		b.WriteString("  " + Truncate(strings.Join(outs, ", "), max(10, w-4)) + "\n")
	}

	if act.ErrorHandling != nil {
		b.WriteString(st.PaneTitle.Render("\n  Error Handling") + "\n")
		if !act.ErrorHandling.OnError {
			b.WriteString("  " + st.BadgeError.Render("ON ERROR unsupported") + "\n")
		} else if len(act.ErrorHandling.Errors) > 0 {
			b.WriteString("  " + Truncate(strings.Join(act.ErrorHandling.Errors, ", "), max(10, w-4)) + "\n")
		} else {
			b.WriteString("  ON ERROR (generic)\n")
		}
	}

	if len(act.SiblingSelectors) > 0 {
		b.WriteString(st.PaneTitle.Render("\n  Sibling Selectors") + "\n")
		for i, sib := range act.SiblingSelectors {
			prefix := "  - "
			if focused && i == v.siblingCursor {
				prefix = "› "
			}
			b.WriteString(prefix + Truncate(sib, max(10, w-6)) + "\n")
		}
	}

	return strings.TrimRight(b.String(), "\n")
}
