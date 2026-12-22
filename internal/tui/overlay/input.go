package overlay

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/Khaym03/padc/internal/tui/theme"
)

// Input presents a centered single-line text prompt modal (e.g. for renaming/aliasing a flow).
type Input struct {
	ID          string
	Title       string
	Subtitle    string
	Target      string
	Placeholder string
	Value       string
}

// NewInput constructs an Input modal with an optional initial value.
func NewInput(id, title, subtitle, target, initialValue, placeholder string) *Input {
	return &Input{
		ID:          id,
		Title:       title,
		Subtitle:    subtitle,
		Target:      target,
		Value:       initialValue,
		Placeholder: placeholder,
	}
}

// Update handles typing, clearing (Ctrl-U), submitting (Enter), and canceling (Esc).
func (in *Input) Update(msg tea.KeyPressMsg) (value string, submitted, closed bool) {
	switch msg.String() {
	case "esc", "ctrl+c":
		return "", false, true
	case "enter":
		return strings.TrimSpace(in.Value), true, true
	case "ctrl+u":
		in.Value = ""
		return "", false, false
	case "backspace":
		if len(in.Value) > 0 {
			r := []rune(in.Value)
			in.Value = string(r[:len(r)-1])
		}
		return "", false, false
	case "space":
		in.Value += " "
		return "", false, false
	default:
		if msg.Text != "" {
			in.Value += msg.Text
		}
		return "", false, false
	}
}

// View renders the centered Input modal.
func (in *Input) View(width, height int, st theme.Styles) string {
	boxWidth := min(max(width-12, 46), 70)
	var b strings.Builder
	b.WriteString(st.OverlayTitle.Render(in.Title))
	b.WriteByte('\n')
	if in.Subtitle != "" {
		b.WriteString(st.OverlaySubtle.Render(in.Subtitle))
		b.WriteByte('\n')
	}
	b.WriteByte('\n')

	if in.Value == "" && in.Placeholder != "" {
		b.WriteString(st.DetailValue.Render("> ") + st.OverlaySubtle.Render(in.Placeholder) + st.DetailValue.Render("▌"))
	} else {
		b.WriteString(st.DetailValue.Render("> " + in.Value + "▌"))
	}
	b.WriteByte('\n')
	b.WriteString(st.Hairline.Render(strings.Repeat("─", max(20, boxWidth-6))))
	b.WriteByte('\n')
	b.WriteString(st.OverlaySubtle.Render("Enter save · Ctrl-U clear · Esc cancel"))

	box := st.OverlayBox.Width(boxWidth).Render(b.String())
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}
