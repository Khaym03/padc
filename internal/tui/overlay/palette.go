package overlay

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/Khaym03/padc/internal/tui/theme"
)

// Command describes one executable action in the Command Palette.
type Command struct {
	ID          string
	Label       string
	Shortcut    string
	Category    string
	Description string
}

// Palette implements a fuzzy Command Palette (`:` / `Ctrl-P`) with `:N` jump-to-row support.
type Palette struct {
	commands []Command
	query    string
	filtered []Command
	cursor   int
}

// NewPalette constructs a Palette seeded with commands.
func NewPalette(commands []Command) *Palette {
	p := &Palette{
		commands: slices.Clone(commands),
	}
	p.refilter()
	return p
}

// Reset clears the query and resets selection.
func (p *Palette) Reset() {
	p.query = ""
	p.cursor = 0
	p.refilter()
}

// Update handles a key press while the Command Palette is open.
func (p *Palette) Update(msg tea.KeyPressMsg) (selected *Command, closed bool) {
	key := msg.String()
	switch key {
	case "esc", "ctrl+c":
		return nil, true
	case "enter":
		// Support :12 to jump directly to row 12.
		if n, err := strconv.Atoi(strings.TrimSpace(p.query)); err == nil && n > 0 {
			cmd := Command{
				ID:    fmt.Sprintf("goto:%d", n),
				Label: fmt.Sprintf("Go to row %d", n),
			}
			return &cmd, true
		}
		if len(p.filtered) == 0 {
			return nil, true
		}
		chosen := p.filtered[p.cursor]
		return &chosen, true
	case "up", "ctrl+k", "ctrl+p":
		if p.cursor > 0 {
			p.cursor--
		}
		return nil, false
	case "down", "ctrl+j", "ctrl+n":
		if p.cursor < len(p.filtered)-1 {
			p.cursor++
		}
		return nil, false
	case "backspace":
		if len(p.query) > 0 {
			r := []rune(p.query)
			p.query = string(r[:len(r)-1])
			p.refilter()
		}
		return nil, false
	case "space":
		p.query += " "
		p.refilter()
		return nil, false
	default:
		if msg.Text != "" {
			p.query += msg.Text
			p.refilter()
		}
		return nil, false
	}
}

func (p *Palette) refilter() {
	type scored struct {
		cmd   Command
		score int
	}
	items := make([]scored, 0, len(p.commands))
	for _, c := range p.commands {
		s := MatchScore(p.query, c.Label)
		if cs := MatchScore(p.query, c.Category+" "+c.Description); cs/2 > s {
			s = cs / 2
		}
		if s > 0 {
			items = append(items, scored{cmd: c, score: s})
		}
	}
	slices.SortFunc(items, func(a, b scored) int {
		if a.score != b.score {
			return b.score - a.score
		}
		return strings.Compare(strings.ToLower(a.cmd.Label), strings.ToLower(b.cmd.Label))
	})
	p.filtered = make([]Command, len(items))
	for i, it := range items {
		p.filtered[i] = it.cmd
	}
	if p.cursor >= len(p.filtered) {
		p.cursor = max(0, len(p.filtered)-1)
	}
}

// View renders the centered Command Palette overlay.
func (p *Palette) View(width, height int, st theme.Styles) string {
	boxWidth := min(max(width-8, 44), 76)
	var b strings.Builder
	b.WriteString(st.OverlayTitle.Render("Command Palette"))
	b.WriteString("\n")
	prompt := "> " + p.query + "▌"
	b.WriteString(st.DetailValue.Render(prompt))
	b.WriteString("\n")
	b.WriteString(st.Hairline.Render(strings.Repeat("─", max(20, boxWidth-6))))
	b.WriteString("\n")

	if n, err := strconv.Atoi(strings.TrimSpace(p.query)); err == nil && n > 0 {
		b.WriteString(st.ItemSelected.Render(fmt.Sprintf("  Jump to row %d", n)))
		b.WriteString("\n")
	} else if len(p.filtered) == 0 {
		b.WriteString(st.OverlaySubtle.Render("  No matching commands"))
		b.WriteString("\n")
	} else {
		maxRows := min(12, len(p.filtered))
		start := 0
		if p.cursor >= maxRows {
			start = p.cursor - maxRows + 1
		}
		end := min(start+maxRows, len(p.filtered))
		for i := start; i < end; i++ {
			c := p.filtered[i]
			shortcut := ""
			if c.Shortcut != "" {
				shortcut = "  [" + c.Shortcut + "]"
			}
			line := fmt.Sprintf("%-30s%s", c.Label, shortcut)
			if i == p.cursor {
				b.WriteString(st.ItemSelected.Width(max(20, boxWidth-6)).Render("› " + line))
			} else {
				b.WriteString(st.Item.Render("  " + line))
			}
			b.WriteByte('\n')
		}
	}

	b.WriteString(st.OverlaySubtle.Render("Enter run · :N goto row · Esc close"))
	box := st.OverlayBox.Width(boxWidth).Render(b.String())
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, box)
}
