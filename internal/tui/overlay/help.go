package overlay

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/Khaym03/padc/internal/tui/theme"
)

// Help displays a centered keybinding reference overlay.
type Help struct{}

// Update handles closing the help overlay.
func (Help) Update(msg tea.KeyPressMsg) (closed bool) {
	switch msg.String() {
	case "esc", "q", "?", "enter":
		return true
	}
	return false
}

// View renders the centered help overlay.
func (Help) View(width, height int, st theme.Styles) string {
	boxWidth := min(max(width-8, 52), 78)
	var b strings.Builder
	b.WriteString(st.OverlayTitle.Render("padc Keybindings"))
	b.WriteString("\n\n")

	sections := []struct {
		title string
		rows  [][2]string
	}{
		{
			title: "Apply a flow in PAD (tab 1)",
			rows: [][2]string{
				{"Enter", "Open project · copy marked value and go on"},
				{"p", "Show only pending steps"},
				{"e", "After saving in PAD: confirm what was applied"},
				{"yy / yd / yv", "Copy code (or name) · description · default"},
			},
		},
		{
			title: "Navigation",
			rows: [][2]string{
				{"j / k, Ctrl-d / u", "Move cursor / half page (supports counts: 5j, 50k)"},
				{"gg / G, 5gg", "Jump to top / bottom / line (:12 for arbitrary row)"},
				{"h / l, Tab", "Switch pane · in Flow, Tab walks the values in order"},
				{"1 2 3 4", "Flow · Check · Action KB · Connections"},
			},
		},
		{
			title: "Sync & Actions",
			rows: [][2]string{
				{"yb / yn", "Clip Day-0 bootstrap · next pending code"},
				{"L / e / E", "Learn from PAD Ctrl+C · Export selected · Export all"},
				{"r", "Rename / alias selected project"},
				{"c / x / u", "Re-run check · Copy AI Context Pack · Update KB"},
				{"v / V", "Toggle visual multi-select"},
			},
		},
		{
			title: "Filters & UI",
			rows: [][2]string{
				{"fe / fm / fc / fa", "Errors · Modified/Module · Conflicts · All"},
				{"ff", "Toggle filter sidebar"},
				{"/  (n / N, Esc)", "Live fuzzy search"},
				{": / Ctrl-P · T · D", "Command Palette · Theme Picker · Cycle density"},
				{"? / q", "Toggle this help · Close overlay / quit"},
			},
		},
	}

	for _, sec := range sections {
		b.WriteString(st.PaneTitle.Render(sec.title))
		b.WriteByte('\n')
		for _, r := range sec.rows {
			b.WriteString(st.DetailKey.Width(20).Render(r[0]))
			b.WriteString(st.DetailValue.Render(r[1]))
			b.WriteByte('\n')
		}
		b.WriteByte('\n')
	}

	b.WriteString(st.OverlaySubtle.Render("Press Esc, ?, or q to close"))
	box := st.OverlayBox.Width(boxWidth).Render(strings.TrimRight(b.String(), "\n"))
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}
