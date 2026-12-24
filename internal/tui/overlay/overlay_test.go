package overlay

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/Khaym03/padc/internal/tui/theme"
)

func keyPress(text string, code rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Text: text, Code: code}
}

func TestFuzzyMatchOrdering(t *testing.T) {
	start := MatchScore("clip", "Clip selected unit")
	boundary := MatchScore("clip", "Yank to clipboard")
	sub := MatchScore("clip", "Myclipboard")
	seq := MatchScore("csu", "Clip selected unit")
	none := MatchScore("zzz", "Clip selected unit")

	if !(start > boundary && boundary > sub && sub > seq && seq > none && none == 0) {
		t.Fatalf("unexpected score order: start=%d boundary=%d sub=%d seq=%d none=%d", start, boundary, sub, seq, none)
	}
}

func TestPaletteFilterAndGoto(t *testing.T) {
	p := NewPalette([]Command{
		{ID: "clip", Label: "Clip Unit", Shortcut: "yy"},
		{ID: "export", Label: "Export All", Shortcut: "E"},
	})
	st := theme.Build("muted-slate", "normal")

	p.Update(keyPress("1", '1'))
	p.Update(keyPress("2", '2'))
	cmd, closed := p.Update(keyPress("", tea.KeyEnter))
	if !closed || cmd == nil || cmd.ID != "goto:12" {
		t.Fatalf("expected goto:12, got cmd=%+v closed=%v", cmd, closed)
	}

	p.Reset()
	p.Update(keyPress("e", 'e'))
	p.Update(keyPress("x", 'x'))
	if view := p.View(100, 30, st); !strings.Contains(view, "Export All") {
		t.Fatalf("palette view missing Export All:\n%s", view)
	}
	cmd, closed = p.Update(keyPress("", tea.KeyEnter))
	if !closed || cmd == nil || cmd.ID != "export" {
		t.Fatalf("expected export command, got cmd=%+v closed=%v", cmd, closed)
	}
}

func TestThemePickerAndConfirm(t *testing.T) {
	tp := NewThemePicker("muted-slate")
	_, preview, closed := tp.Update(keyPress("", tea.KeyDown))
	if closed || preview != "catppuccin-mocha" {
		t.Fatalf("expected preview catppuccin-mocha, got preview=%q closed=%v", preview, closed)
	}
	chosen, _, closed := tp.Update(keyPress("", tea.KeyEnter))
	if !closed || chosen != "catppuccin-mocha" {
		t.Fatalf("expected chosen catppuccin-mocha, got chosen=%q closed=%v", chosen, closed)
	}

	c := Confirm{ID: "update", Title: "Update KB", Message: "Download latest KB?"}
	ok, closed := c.Update(keyPress("y", 'y'))
	if !ok || !closed {
		t.Fatalf("expected confirm accept, got ok=%v closed=%v", ok, closed)
	}
	ok, closed = c.Update(keyPress("n", 'n'))
	if ok || !closed {
		t.Fatalf("expected confirm cancel, got ok=%v closed=%v", ok, closed)
	}
}

func TestInputOverlay(t *testing.T) {
	in := NewInput("rename_flow", "Rename", "Current: old", "old", "old", "")
	in.Update(tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	if in.Value != "" {
		t.Fatalf("expected Ctrl-U to clear input, got %q", in.Value)
	}
	in.Update(keyPress("D", 'D'))
	in.Update(keyPress("3", '3'))
	in.Update(keyPress("6", '6'))
	in.Update(keyPress("5", '5'))
	val, submitted, closed := in.Update(keyPress("", tea.KeyEnter))
	if !submitted || !closed || val != "D365" {
		t.Fatalf("expected submit D365, got val=%q submitted=%v closed=%v", val, submitted, closed)
	}
}

func TestHelpFitsShowsEveryKeyAndKeepsItsBackground(t *testing.T) {
	ansiSeq := regexp.MustCompile("\x1b\\[[0-9;]*m")
	st := theme.Build("muted-slate", "normal")
	for _, size := range [][2]int{{160, 40}, {100, 27}, {92, 15}, {60, 20}, {40, 9}} {
		w, h := size[0], size[1]
		var help Help
		seen := ""
		for range 60 {
			out := help.View(w, h, st)
			if gw, gh := lipgloss.Width(out), lipgloss.Height(out); gw > w || gh > h {
				t.Fatalf("%dx%d: help is %dx%d", w, h, gw, gh)
			}
			for ln := range strings.SplitSeq(out, "\n") {
				start, end := strings.Index(ln, "│"), strings.LastIndex(ln, "│")
				if start < 0 {
					continue
				}
				// Text right after a reset has lost the background.
				if m := regexp.MustCompile("\x1b\\[0?m[^\x1b]").FindString(ln[start:end]); m != "" {
					t.Fatalf("%dx%d: background broken in %q", w, h, ln)
				}
			}
			seen += ansiSeq.ReplaceAllString(out, "")
			help.Update(tea.KeyPressMsg{Text: "j", Code: 'j'})
		}
		for _, sections := range [][]helpSection{helpLeft, helpRight} {
			for _, sec := range sections {
				for _, r := range sec.rows {
					// Descriptions may only be cut on terminals too narrow for one column.
					if want := fmt.Sprintf("%-*s%s", helpKeyW, r[0], r[1]); w >= helpColW+2 && !strings.Contains(seen, want) {
						t.Fatalf("%dx%d: %q never fully visible", w, h, want)
					}
				}
			}
		}
	}
	for _, sections := range [][]helpSection{helpLeft, helpRight} {
		for _, sec := range sections {
			for _, r := range sec.rows {
				if len(r[0]) > helpKeyW-2 || 4+helpKeyW+len(r[1]) >= helpColW {
					t.Errorf("help row %q / %q is too long for its column", r[0], r[1])
				}
			}
		}
	}
}
