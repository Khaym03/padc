package views

import (
	"fmt"
	"strings"

	"github.com/Khaym03/padc/internal/clippack"
	"github.com/Khaym03/padc/internal/kb"
	"github.com/Khaym03/padc/internal/service"
	"github.com/Khaym03/padc/internal/tui/theme"
)

// ConnectionsView implements [4] Connections & KB status.
type ConnectionsView struct {
	conns   []clippack.ConnectionRef
	aliases []service.AliasEntry
	kbInfo  kb.SourceInfo
	cursor  int
}

// NewConnectionsView constructs an empty ConnectionsView.
func NewConnectionsView() *ConnectionsView {
	return &ConnectionsView{}
}

// SetData updates displayed connections, aliases, and KB metadata.
func (v *ConnectionsView) SetData(conns []clippack.ConnectionRef, aliases []service.AliasEntry, info kb.SourceInfo) {
	v.conns = conns
	v.aliases = aliases
	v.kbInfo = info
	v.cursor = ClampCursor(v.cursor, len(v.conns))
}

// Move shifts selection across the connections table.
func (v *ConnectionsView) Move(delta int) {
	v.cursor = ClampCursor(v.cursor+delta, len(v.conns))
}

// GoTop jumps to the first connection (or 1-based row n).
func (v *ConnectionsView) GoTop(n int) {
	if n > 0 {
		v.cursor = ClampCursor(n-1, len(v.conns))
		return
	}
	v.cursor = 0
}

// GoBottom jumps to the last connection.
func (v *ConnectionsView) GoBottom() {
	v.cursor = ClampCursor(len(v.conns)-1, len(v.conns))
}

// View renders the Connections & KB split-pane view.
func (v *ConnectionsView) View(width, height int, focus FocusPane, st theme.Styles) string {
	leftW := max(28, (width*52)/100)
	rightW := max(20, width-leftW-1)
	return SplitPane("", v.renderLeft(leftW, height, focus == FocusLeft, st), v.renderRight(rightW, height, focus == FocusRight, st), false, width, height, st)
}

func (v *ConnectionsView) renderLeft(w, h int, focused bool, st theme.Styles) string {
	var b strings.Builder
	title := fmt.Sprintf("Connections (%d)", len(v.conns))
	if focused {
		b.WriteString(st.PaneTitle.Render("▸ " + title))
	} else {
		b.WriteString(st.Muted.Render("  " + title))
	}
	b.WriteByte('\n')

	if len(v.conns) == 0 {
		b.WriteString(st.Muted.Render("  No connections yet. Copy a cloud action in PAD and press L."))
	} else {
		avail := max(1, (h/2)-1)
		start, end := WindowSlice(len(v.conns), v.cursor, avail)
		for i := start; i < end; i++ {
			c := v.conns[i]
			short := strings.TrimPrefix(c.ConnectorID, "/providers/Microsoft.PowerApps/apis/")
			line := fmt.Sprintf(" %-16s %s", Truncate(short, 16), Truncate(c.DisplayName, max(8, w-20)))
			if i == v.cursor {
				b.WriteString(st.ItemSelected.Width(w).Render(line))
			} else {
				b.WriteString(st.Item.Render(line))
			}
			b.WriteByte('\n')
		}
	}

	b.WriteString("\n" + st.PaneTitle.Render(fmt.Sprintf("  Flow Aliases (%d)", len(v.aliases))) + "\n")
	if len(v.aliases) == 0 {
		b.WriteString(st.Muted.Render("  (none — use 'padc alias <guid> <name>')"))
	} else {
		for i, a := range v.aliases {
			if i >= max(3, h/3) {
				break
			}
			fmt.Fprintf(&b, "  %s → %s\n", Truncate(a.GUID, 14), a.Name)
		}
	}
	return strings.TrimRight(b.String(), "\n")
}

func (v *ConnectionsView) renderRight(w, _ int, focused bool, st theme.Styles) string {
	var b strings.Builder
	title := "Action KB Status"
	if focused {
		b.WriteString(st.PaneTitle.Render("▸ " + title))
	} else {
		b.WriteString(st.DetailHeading.Render("  " + title))
	}
	b.WriteByte('\n')
	b.WriteString(st.Hairline.Render(strings.Repeat("─", max(10, w-2))) + "\n")
	fmt.Fprintf(&b, "  %s %s\n", st.DetailKey.Render("source:  "), st.DetailValue.Render(v.kbInfo.Source))
	fmt.Fprintf(&b, "  %s v%s\n", st.DetailKey.Render("version: "), v.kbInfo.Version)
	fmt.Fprintf(&b, "  %s %s\n", st.DetailKey.Render("PAD:     "), v.kbInfo.PADBuild)
	fmt.Fprintf(&b, "  %s %d actions · %d modules · %d types\n", st.DetailKey.Render("contents:"), v.kbInfo.ActionCount, v.kbInfo.ModuleCount, v.kbInfo.TypeCount)
	if v.kbInfo.CacheDir != "" {
		fmt.Fprintf(&b, "  %s %s\n", st.DetailKey.Render("cache:   "), Truncate(v.kbInfo.CacheDir, max(10, w-14)))
	}
	b.WriteString("  " + st.ActionBarStyle.Render("u update Action KB from GitHub") + "\n")

	if len(v.conns) > 0 {
		c := v.conns[ClampCursor(v.cursor, len(v.conns))]
		b.WriteString("\n" + st.PaneTitle.Render("  Selected Connection") + "\n")
		fmt.Fprintf(&b, "  %s %s\n", st.DetailKey.Render("display: "), c.DisplayName)
		fmt.Fprintf(&b, "  %s %s\n", st.DetailKey.Render("id:      "), c.InternalID)
		fmt.Fprintf(&b, "  %s %s\n", st.DetailKey.Render("logical: "), c.LogicalName)
		fmt.Fprintf(&b, "  %s %s\n", st.DetailKey.Render("api:     "), Truncate(c.ConnectorID, max(10, w-14)))
	}
	return strings.TrimRight(b.String(), "\n")
}
