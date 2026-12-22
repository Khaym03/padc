package overlay

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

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
