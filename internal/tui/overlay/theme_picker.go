package overlay

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/Khaym03/padc/internal/tui/theme"
)

// ThemePicker lets users preview and select one of the 5 built-in themes.
type ThemePicker struct {
	themes  []theme.Theme
	cursor  int
	current string
}

// NewThemePicker constructs a ThemePicker positioned on currentTheme.
func NewThemePicker(currentTheme string) *ThemePicker {
	all := theme.All()
	curIdx := 0
	for i, th := range all {
		if th.Name == currentTheme {
			curIdx = i
			break
		}
	}
	return &ThemePicker{
		themes:  all,
		cursor:  curIdx,
		current: currentTheme,
	}
}

// Update handles navigation and confirmation inside the Theme Picker.
// When closed is true and chosen != "", the caller should persist chosen.
// When preview != "", the caller may apply preview live.
func (tp *ThemePicker) Update(msg tea.KeyPressMsg) (chosen, preview string, closed bool) {
	switch msg.String() {
	case "esc", "q", "T":
		return "", tp.current, true
	case "j", "down":
		if tp.cursor < len(tp.themes)-1 {
			tp.cursor++
			return "", tp.themes[tp.cursor].Name, false
		}
	case "k", "up":
		if tp.cursor > 0 {
			tp.cursor--
			return "", tp.themes[tp.cursor].Name, false
		}
	case "enter":
		name := tp.themes[tp.cursor].Name
		tp.current = name
		return name, name, true
	}
	return "", "", false
}

// View renders the centered Theme Picker overlay.
func (tp *ThemePicker) View(width, height int, st theme.Styles) string {
	boxWidth := min(max(width-12, 44), 60)
	var b strings.Builder
	b.WriteString(st.OverlayTitle.Render("Select Theme"))
	b.WriteString("\n\n")
	for i, th := range tp.themes {
		marker := " "
		if th.Name == tp.current {
			marker = "●"
		}
		line := fmt.Sprintf("%s %-18s %s", marker, th.Label, th.Description)
		if i == tp.cursor {
			b.WriteString(st.ItemSelected.Width(max(20, boxWidth-6)).Render("› " + line))
		} else {
			b.WriteString(st.Item.Render("  " + line))
		}
		b.WriteByte('\n')
	}
	b.WriteByte('\n')
	b.WriteString(st.OverlaySubtle.Render("j/k preview · Enter save · Esc cancel"))
	box := st.OverlayBox.Width(boxWidth).Render(b.String())
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}
