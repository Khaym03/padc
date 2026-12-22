package keymap

import (
	"strings"
	"testing"
)

func TestCountsAndMotions(t *testing.T) {
	e := New()

	if r := e.Handle("5"); r.Action != ActionNone {
		t.Fatalf("expected ActionNone after digit 5, got %v", r)
	}
	if !strings.Contains(e.PendingHint(), "5") {
		t.Fatalf("expected count hint containing 5, got %q", e.PendingHint())
	}
	if r := e.Handle("0"); r.Action != ActionNone {
		t.Fatalf("expected ActionNone after digit 0, got %v", r)
	}
	r := e.Handle("j")
	if r.Action != ActionMoveDown || r.Count != 50 || !r.HasCount || r.EffectiveCount() != 50 {
		t.Fatalf("expected 50j, got %+v", r)
	}
	if e.PendingHint() != "" {
		t.Fatalf("expected empty hint after motion, got %q", e.PendingHint())
	}

	e.Handle("5")
	e.Handle("g")
	if !strings.Contains(e.PendingHint(), "g") {
		t.Fatalf("expected g chord hint, got %q", e.PendingHint())
	}
	r = e.Handle("g")
	if r.Action != ActionGoTop || r.Count != 5 || !r.HasCount {
		t.Fatalf("expected 5gg -> ActionGoTop count 5, got %+v", r)
	}
}

func TestChordsAndViews(t *testing.T) {
	e := New()

	cases := []struct {
		keys []string
		want Action
	}{
		{[]string{"1"}, ActionViewFlows},
		{[]string{"2"}, ActionViewCheck},
		{[]string{"3"}, ActionViewKB},
		{[]string{"4"}, ActionViewConnections},
		{[]string{"g", "g"}, ActionGoTop},
		{[]string{"G"}, ActionGoBottom},
		{[]string{"y", "y"}, ActionYankClip},
		{[]string{"y", "b"}, ActionYankBootstrap},
		{[]string{"y", "n"}, ActionYankNextModified},
		{[]string{"f", "e"}, ActionFilterErrors},
		{[]string{"f", "m"}, ActionFilterModified},
		{[]string{"f", "c"}, ActionFilterConflicts},
		{[]string{"f", "a"}, ActionFilterAll},
		{[]string{"f", "f"}, ActionToggleSidebar},
		{[]string{":"}, ActionOpenPalette},
		{[]string{"ctrl+p"}, ActionOpenPalette},
		{[]string{"?"}, ActionOpenHelp},
		{[]string{"T"}, ActionOpenThemePicker},
		{[]string{"D"}, ActionCycleDensity},
		{[]string{"L"}, ActionLearnClip},
	}

	for _, tc := range cases {
		var got Result
		for _, k := range tc.keys {
			got = e.Handle(k)
		}
		if got.Action != tc.want {
			t.Errorf("keys %v: got %v, want %v", tc.keys, got.Action, tc.want)
		}
	}
}

func TestVisualModeAndEscape(t *testing.T) {
	e := New()
	e.Handle("y")
	if e.PendingHint() == "" {
		t.Fatal("expected y chord hint")
	}
	if r := e.Handle("esc"); r.Action != ActionNone || e.PendingHint() != "" {
		t.Fatalf("esc should cancel pending chord, got %+v hint=%q", r, e.PendingHint())
	}

	e.Handle("v")
	if e.Mode() != ModeVisual {
		t.Fatal("expected ModeVisual after v")
	}
	e.Handle("esc")
	if e.Mode() != ModeNormal {
		t.Fatal("expected ModeNormal after esc in visual mode")
	}
}
