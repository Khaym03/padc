package overlay

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/Khaym03/padc/internal/tui/theme"
)

// Confirm presents a lightweight yes/no confirmation modal.
type Confirm struct {
	ID      string
	Title   string
	Message string
}

// Update handles confirmation or cancellation.
func (c Confirm) Update(msg tea.KeyPressMsg) (confirmed, closed bool) {
	switch msg.String() {
	case "y", "Y", "enter":
		return true, true
	case "n", "N", "esc", "q":
		return false, true
	}
	return false, false
}

// View renders the centered confirmation modal.
func (c Confirm) View(width, height int, st theme.Styles) string {
	boxWidth := min(max(width-16, 40), 64)
	var b strings.Builder
	b.WriteString(st.OverlayTitle.Render(c.Title))
	b.WriteString("\n\n")
	b.WriteString(st.DetailValue.Render(c.Message))
	b.WriteString("\n\n")
	b.WriteString(st.OverlaySubtle.Render("[y / Enter] Confirm   [n / Esc] Cancel"))
	box := st.OverlayBox.Width(boxWidth).Render(strings.TrimRight(b.String(), "\n"))
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}
