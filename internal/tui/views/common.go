// Package views implements padc's 4 split-pane TUI views:
// Flows & Sync, Check, Action KB, and Connections & KB.
package views

import (
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/Khaym03/padc/internal/robin"
	"github.com/Khaym03/padc/internal/service"
	"github.com/Khaym03/padc/internal/tui/theme"
)

// FocusPane tracks which pane currently receives navigation keys.
type FocusPane int

const (
	FocusLeft FocusPane = iota
	FocusRight
)

// FilterMode selects the active list filter in Flows & Sync.
type FilterMode int

const (
	FilterAll FilterMode = iota
	FilterErrors
	FilterModified
	FilterConflicts
	FilterPending
)

// Label returns a concise display label for f.
func (f FilterMode) Label() string {
	switch f {
	case FilterErrors:
		return "ERRORS"
	case FilterModified:
		return "MODIFIED"
	case FilterConflicts:
		return "CONFLICT"
	case FilterPending:
		return "PENDING"
	default:
		return "ALL"
	}
}

// matches reports whether s is visible under f.
func (f FilterMode) matches(s Step) bool {
	switch f {
	case FilterErrors:
		return s.Unit.ErrorCount > 0
	case FilterModified:
		return s.State == service.StateModified
	case FilterConflicts:
		return s.State == service.StateConflict
	case FilterPending:
		return s.Pending()
	default:
		return true
	}
}

// ClampCursor keeps cursor inside [0, total-1].
func ClampCursor(cursor, total int) int {
	if total <= 0 {
		return 0
	}
	if cursor < 0 {
		return 0
	}
	if cursor >= total {
		return total - 1
	}
	return cursor
}

// WindowSlice returns [start, end) bounds keeping cursor visible inside a viewport of visible rows.
func WindowSlice(total, cursor, visible int) (int, int) {
	if total <= 0 || visible <= 0 {
		return 0, 0
	}
	cursor = ClampCursor(cursor, total)
	if total <= visible {
		return 0, total
	}
	start := max(cursor-visible/2, 0)
	end := start + visible
	if end > total {
		end = total
		start = max(0, end-visible)
	}
	return start, end
}

// Truncate trims s to at most maxWidth runes, appending "…" when truncated.
func Truncate(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= maxWidth {
		return s
	}
	if maxWidth == 1 {
		return "…"
	}
	return string(r[:maxWidth-1]) + "…"
}

// SplitPane joins an optional sidebar, left pane, and right pane with subtle hairline dividers.
func SplitPane(sidebar, left, right string, showSidebar bool, width, height int, st theme.Styles) string {
	divider := st.Hairline.Render(strings.TrimRight(strings.Repeat("│\n", max(1, height)), "\n"))

	parts := make([]string, 0, 5)
	if showSidebar && sidebar != "" {
		sideW := 20
		parts = append(parts,
			lipgloss.NewStyle().Width(sideW).Height(height).MaxHeight(height).Render(sidebar),
			divider,
		)
		width = max(20, width-sideW-1)
	}

	leftW := max(26, (width*42)/100)
	rightW := max(20, width-leftW-1)

	parts = append(parts,
		lipgloss.NewStyle().Width(leftW).Height(height).MaxHeight(height).Render(left),
		divider,
		lipgloss.NewStyle().Width(rightW).Height(height).MaxHeight(height).Render(right),
	)
	return lipgloss.JoinHorizontal(lipgloss.Top, parts...)
}

// BadgeForState renders a compact colored badge for a unit sync state.
func BadgeForState(state service.UnitState, st theme.Styles) string {
	switch state {
	case service.StateModified:
		return st.BadgeModified.Render("MOD")
	case service.StateConflict:
		return st.BadgeConflict.Render("CNF")
	case service.StateOutdated:
		return st.BadgeOutdated.Render("OUT")
	case service.StateNew:
		return st.BadgeNew.Render("NEW")
	default:
		return st.BadgeSynced.Render("SYN")
	}
}

// stateLabel returns the icon, plain-word label, and style describing a sync state.
func stateLabel(state service.UnitState, st theme.Styles) (icon, label string, style lipgloss.Style) {
	switch state {
	case service.StateModified:
		return "●", "modified", st.BadgeModified
	case service.StateConflict:
		return "!", "conflict", st.BadgeConflict
	case service.StateOutdated:
		return "↓", "outdated", st.BadgeOutdated
	case service.StateNew:
		return "●", "new", st.BadgeNew
	default:
		return "✓", "", st.BadgeSynced
	}
}

// BadgeForLayer renders a compact colored badge for a validation layer.
func BadgeForLayer(layer robin.Layer, st theme.Styles) string {
	switch layer {
	case robin.LayerSyntax:
		return st.LayerSyntax.Render("[SYNTAX]")
	case robin.LayerKB:
		return st.LayerKB.Render("[KB]")
	case robin.LayerRefs:
		return st.LayerRefs.Render("[REFS]")
	default:
		return st.LayerStatic.Render("[STATIC]")
	}
}
