package theme

import (
	"slices"
	"testing"

	"github.com/Khaym03/padc/internal/config"
)

func TestAllThemesMatchConfigValidThemes(t *testing.T) {
	all := All()
	if len(all) != len(config.ValidThemes) {
		t.Fatalf("len(All()) = %d, want %d", len(all), len(config.ValidThemes))
	}
	names := make([]string, len(all))
	for i, th := range all {
		names[i] = th.Name
	}
	for _, want := range config.ValidThemes {
		if !slices.Contains(names, want) {
			t.Fatalf("missing theme %q in All(): %v", want, names)
		}
	}
}

func TestByNameFallbackAndBuildAll(t *testing.T) {
	if got := ByName("does-not-exist").Name; got != config.DefaultTheme {
		t.Fatalf("ByName fallback = %q, want %q", got, config.DefaultTheme)
	}
	for _, th := range config.ValidThemes {
		for _, den := range config.ValidDensities {
			st := Build(th, den)
			if st.Theme.Name != th || st.Density.Name != den {
				t.Fatalf("Build(%q, %q) returned (%q, %q)", th, den, st.Theme.Name, st.Density.Name)
			}
			_ = st.Header.Render("padc")
			_ = st.ItemSelected.Render("row")
		}
	}
}

func TestNextDensityCycle(t *testing.T) {
	if got := NextDensity("compact"); got != "normal" {
		t.Fatalf("NextDensity(compact) = %q, want normal", got)
	}
	if got := NextDensity("normal"); got != "comfortable" {
		t.Fatalf("NextDensity(normal) = %q, want comfortable", got)
	}
	if got := NextDensity("comfortable"); got != "compact" {
		t.Fatalf("NextDensity(comfortable) = %q, want compact", got)
	}
}
