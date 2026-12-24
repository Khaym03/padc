package overlay

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/Khaym03/padc/internal/tui/theme"
)

type helpSection struct {
	title string
	rows  [][2]string // Key and what it does. Opposed keys share a row; keep descriptions short.
}

var helpLeft = []helpSection{
	{"APPLY IN PAD", [][2]string{
		{"Enter", "copy & next"},
		{"Tab", "next value"},
		{"p", "only pending"},
		{"e", "confirm after saving"},
		{"yy", "copy code / name"},
		{"yd / yv", "description / default"},
		{"yn", "next pending code"},
		{"yb", "Day-0 bootstrap"},
	}},
	{"NAVIGATION", [][2]string{
		{"j / k", "down / up"},
		{"h / l", "left / right pane"},
		{"Ctrl-d / Ctrl-u", "half page down / up"},
		{"gg / G", "first / last"},
		{"6j / 6gg", "down 6 / go to #6"},
		{"Esc", "back to projects"},
	}},
	{"VIEWS", [][2]string{
		{"1 / 2", "flow / check"},
		{"3 / 4", "KB / connections"},
	}},
}

var helpRight = []helpSection{
	{"PROJECT", [][2]string{
		{"e / E", "export this / all"},
		{"r", "rename"},
		{"L", "learn from PAD Ctrl+C"},
		{"c", "run check"},
		{"x", "copy AI context pack"},
		{"u", "update action KB"},
	}},
	{"FILTER", [][2]string{
		{"/", "search"},
		{"fe / fm", "errors / modified"},
		{"fc / fa", "conflicts / all"},
		{"fm", "next module (in KB)"},
		{"ff", "filter sidebar"},
		{"v", "mark row"},
	}},
	{"SYSTEM", [][2]string{
		{": / Ctrl-p", "command palette"},
		{"T / D", "theme / density"},
		{"? / q", "help / quit"},
	}},
}

const (
	helpKeyW = 17 // Widest key label plus two spaces.
	helpColW = 45 // Indent, key, and the widest description, plus a gutter.
)

// Help displays a centered keybinding reference overlay.
type Help struct {
	scroll int
}

// Reset scrolls back to the top; call it when opening the overlay.
func (h *Help) Reset() {
	h.scroll = 0
}

// Update scrolls or closes the help overlay.
func (h *Help) Update(msg tea.KeyPressMsg) (closed bool) {
	switch msg.String() {
	case "esc", "q", "?", "enter":
		return true
	case "j", "down":
		h.scroll++
	case "k", "up":
		h.scroll--
	case "ctrl+d", "pgdown":
		h.scroll += 10
	case "ctrl+u", "pgup":
		h.scroll -= 10
	}
	return false
}

// View renders the centered help overlay: two columns, or one when the terminal is narrow.
func (h *Help) View(width, height int, st theme.Styles) string {
	// Every span carries the background itself; otherwise it breaks after each styled word.
	bg := lipgloss.NewStyle().Background(st.Palette.Surface)
	lines := helpLines(helpLeft, bg, st)
	inner := helpColW
	if right := helpLines(helpRight, bg, st); width >= 2*helpColW+2 {
		inner = 2 * helpColW
		lines = joinColumns(lines, right, bg)
	} else {
		lines = append(append(lines, ""), right...)
	}
	inner = min(inner, max(1, width-2))

	visible := min(len(lines), max(1, height-2))
	h.scroll = max(0, min(h.scroll, len(lines)-visible))

	border := bg.Foreground(st.Palette.Border)
	title := bg.Inherit(st.OverlayTitle).Render("padc") + bg.Foreground(st.Palette.Muted).Render(" · help")
	hint := "Esc close"
	if visible < len(lines) {
		hint = fmt.Sprintf("j/k scroll · %d-%d of %d · Esc close", h.scroll+1, h.scroll+visible, len(lines))
		if lipgloss.Width(hint)+4 > inner {
			hint = fmt.Sprintf("j/k scroll · %d-%d of %d", h.scroll+1, h.scroll+visible, len(lines))
		}
	}
	hint = bg.Foreground(st.Palette.Muted).Render(hint)

	box := make([]string, 0, visible+2)
	box = append(box, border.Render("╭─ ")+title+border.Render(" "+rule(inner-lipgloss.Width(title)-3)+"╮"))
	for _, ln := range lines[h.scroll : h.scroll+visible] {
		ln = lipgloss.NewStyle().MaxWidth(inner).Render(ln)
		box = append(box, border.Render("│")+padTo(ln, inner, bg)+border.Render("│"))
	}
	box = append(box, border.Render("╰"+rule(inner-lipgloss.Width(hint)-3)+" ")+hint+border.Render(" ─╯"))
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, strings.Join(box, "\n"))
}

func helpLines(sections []helpSection, bg lipgloss.Style, st theme.Styles) []string {
	titleStyle := bg.Inherit(st.PaneTitle)
	keyStyle := bg.Bold(true).Foreground(st.Palette.Warning)
	descStyle := bg.Foreground(st.Palette.Fg)

	var lines []string
	for i, sec := range sections {
		if i > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, bg.Render("  ")+titleStyle.Render(sec.title))
		for _, r := range sec.rows {
			lines = append(lines, bg.Render("    ")+keyStyle.Render(fmt.Sprintf("%-*s", helpKeyW, r[0]))+descStyle.Render(r[1]))
		}
	}
	return lines
}

func joinColumns(left, right []string, bg lipgloss.Style) []string {
	out := make([]string, max(len(left), len(right)))
	for i := range out {
		var l, r string
		if i < len(left) {
			l = left[i]
		}
		if i < len(right) {
			r = right[i]
		}
		out[i] = padTo(l, helpColW, bg) + r
	}
	return out
}

func padTo(s string, width int, style lipgloss.Style) string {
	if gap := width - lipgloss.Width(s); gap > 0 {
		return s + style.Render(strings.Repeat(" ", gap))
	}
	return s
}

func rule(n int) string {
	return strings.Repeat("─", max(0, n))
}
