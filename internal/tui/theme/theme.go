// Package theme defines padc's 5 color themes, 3 layout densities, and Lip Gloss v2 style registry.
package theme

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// Palette holds semantic colors for a single TUI theme.
type Palette struct {
	Bg          color.Color
	Surface     color.Color
	Border      color.Color
	Fg          color.Color
	Muted       color.Color
	Accent      color.Color
	AccentFg    color.Color
	Success     color.Color
	Warning     color.Color
	Error       color.Color
	Info        color.Color
	SelectionBg color.Color
	SelectionFg color.Color
}

// Theme pairs a theme identifier with display metadata and a Palette.
type Theme struct {
	Name        string
	Label       string
	Description string
	Palette     Palette
}

// DensitySpec defines horizontal/vertical spacing parameters for a layout density.
type DensitySpec struct {
	Name   string
	PadX   int
	PadY   int
	RowGap int
}

var themes = []Theme{
	{
		Name:        "muted-slate",
		Label:       "Muted Slate",
		Description: "Low-glare slate neutral palette (default)",
		Palette: Palette{
			Bg:          lipgloss.Color("#1a1f29"),
			Surface:     lipgloss.Color("#222836"),
			Border:      lipgloss.Color("#333c4e"),
			Fg:          lipgloss.Color("#d5dde8"),
			Muted:       lipgloss.Color("#7f8ca3"),
			Accent:      lipgloss.Color("#7aa2c9"),
			AccentFg:    lipgloss.Color("#11161f"),
			Success:     lipgloss.Color("#7db89c"),
			Warning:     lipgloss.Color("#d4b47c"),
			Error:       lipgloss.Color("#d47c88"),
			Info:        lipgloss.Color("#7fa8d4"),
			SelectionBg: lipgloss.Color("#2b3446"),
			SelectionFg: lipgloss.Color("#eef3fa"),
		},
	},
	{
		Name:        "catppuccin-mocha",
		Label:       "Catppuccin Mocha",
		Description: "Warm pastel dark theme",
		Palette: Palette{
			Bg:          lipgloss.Color("#1e1e2e"),
			Surface:     lipgloss.Color("#24273a"),
			Border:      lipgloss.Color("#45475a"),
			Fg:          lipgloss.Color("#cdd6f4"),
			Muted:       lipgloss.Color("#7f849c"),
			Accent:      lipgloss.Color("#89b4fa"),
			AccentFg:    lipgloss.Color("#11111b"),
			Success:     lipgloss.Color("#a6e3a1"),
			Warning:     lipgloss.Color("#f9e2af"),
			Error:       lipgloss.Color("#f38ba8"),
			Info:        lipgloss.Color("#89dceb"),
			SelectionBg: lipgloss.Color("#313244"),
			SelectionFg: lipgloss.Color("#f5f7ff"),
		},
	},
	{
		Name:        "tokyo-night",
		Label:       "Tokyo Night",
		Description: "Crisp indigo night theme",
		Palette: Palette{
			Bg:          lipgloss.Color("#1a1b26"),
			Surface:     lipgloss.Color("#1f2335"),
			Border:      lipgloss.Color("#3b4261"),
			Fg:          lipgloss.Color("#c0caf5"),
			Muted:       lipgloss.Color("#737aa2"),
			Accent:      lipgloss.Color("#7aa2f7"),
			AccentFg:    lipgloss.Color("#15161e"),
			Success:     lipgloss.Color("#9ece6a"),
			Warning:     lipgloss.Color("#e0af68"),
			Error:       lipgloss.Color("#f7768e"),
			Info:        lipgloss.Color("#7dcfff"),
			SelectionBg: lipgloss.Color("#283457"),
			SelectionFg: lipgloss.Color("#e0e8ff"),
		},
	},
	{
		Name:        "gruvbox",
		Label:       "Gruvbox",
		Description: "Retro warm earthy dark theme",
		Palette: Palette{
			Bg:          lipgloss.Color("#282828"),
			Surface:     lipgloss.Color("#32302f"),
			Border:      lipgloss.Color("#504945"),
			Fg:          lipgloss.Color("#ebdbb2"),
			Muted:       lipgloss.Color("#928374"),
			Accent:      lipgloss.Color("#fabd2f"),
			AccentFg:    lipgloss.Color("#1d2021"),
			Success:     lipgloss.Color("#b8bb26"),
			Warning:     lipgloss.Color("#fe8019"),
			Error:       lipgloss.Color("#fb4934"),
			Info:        lipgloss.Color("#83a598"),
			SelectionBg: lipgloss.Color("#3c3836"),
			SelectionFg: lipgloss.Color("#fbf1c7"),
		},
	},
	{
		Name:        "terminal",
		Label:       "Terminal",
		Description: "Inherits your terminal's native ANSI palette",
		Palette: Palette{
			Bg:          lipgloss.NoColor{},
			Surface:     lipgloss.NoColor{},
			Border:      lipgloss.Color("8"),
			Fg:          lipgloss.NoColor{},
			Muted:       lipgloss.Color("8"),
			Accent:      lipgloss.Color("4"),
			AccentFg:    lipgloss.Color("0"),
			Success:     lipgloss.Color("2"),
			Warning:     lipgloss.Color("3"),
			Error:       lipgloss.Color("1"),
			Info:        lipgloss.Color("6"),
			SelectionBg: lipgloss.Color("8"),
			SelectionFg: lipgloss.Color("15"),
		},
	},
}

// All returns a copy of the 5 supported TUI themes.
func All() []Theme {
	out := make([]Theme, len(themes))
	copy(out, themes)
	return out
}

// ByName returns the theme with the given name, falling back to muted-slate.
func ByName(name string) Theme {
	for _, t := range themes {
		if t.Name == name {
			return t
		}
	}
	return themes[0]
}

// Density resolves a density name to its spacing spec, falling back to normal.
func Density(name string) DensitySpec {
	switch name {
	case "compact":
		return DensitySpec{Name: "compact", PadX: 0, PadY: 0, RowGap: 0}
	case "comfortable":
		return DensitySpec{Name: "comfortable", PadX: 2, PadY: 1, RowGap: 1}
	default:
		return DensitySpec{Name: "normal", PadX: 1, PadY: 0, RowGap: 0}
	}
}

// NextDensity cycles compact -> normal -> comfortable -> compact.
func NextDensity(cur string) string {
	switch cur {
	case "compact":
		return "normal"
	case "normal":
		return "comfortable"
	default:
		return "compact"
	}
}

// Styles holds precomputed Lip Gloss v2 styles for the active theme and density.
type Styles struct {
	Theme   Theme
	Density DensitySpec
	Palette Palette

	Header         lipgloss.Style
	Brand          lipgloss.Style
	HeaderMeta     lipgloss.Style
	TabActive      lipgloss.Style
	TabInactive    lipgloss.Style
	Hairline       lipgloss.Style
	Sidebar        lipgloss.Style
	PaneTitle      lipgloss.Style
	Item           lipgloss.Style
	ItemSelected   lipgloss.Style
	ItemMarked     lipgloss.Style
	Muted          lipgloss.Style
	DetailHeading  lipgloss.Style
	DetailKey      lipgloss.Style
	DetailValue    lipgloss.Style
	Code           lipgloss.Style
	BadgeSynced    lipgloss.Style
	BadgeModified  lipgloss.Style
	BadgeConflict  lipgloss.Style
	BadgeOutdated  lipgloss.Style
	BadgeNew       lipgloss.Style
	BadgeError     lipgloss.Style
	BadgeWarning   lipgloss.Style
	LayerSyntax    lipgloss.Style
	LayerKB        lipgloss.Style
	LayerRefs      lipgloss.Style
	LayerStatic    lipgloss.Style
	FlashInfo      lipgloss.Style
	FlashSuccess   lipgloss.Style
	FlashError     lipgloss.Style
	HintBar        lipgloss.Style
	HelpBar        lipgloss.Style
	OverlayBox     lipgloss.Style
	OverlayTitle   lipgloss.Style
	OverlaySubtle  lipgloss.Style
	ActionBarStyle lipgloss.Style
}

// Build constructs Styles for the given theme name and density.
func Build(themeName, densityName string) Styles {
	t := ByName(themeName)
	d := Density(densityName)
	p := t.Palette

	return Styles{
		Theme:          t,
		Density:        d,
		Palette:        p,
		Header:         lipgloss.NewStyle().Background(p.Surface).Foreground(p.Fg).Padding(0, 1),
		Brand:          lipgloss.NewStyle().Bold(true).Foreground(p.Accent),
		HeaderMeta:     lipgloss.NewStyle().Foreground(p.Muted),
		TabActive:      lipgloss.NewStyle().Bold(true).Background(p.Accent).Foreground(p.AccentFg).Padding(0, 1),
		TabInactive:    lipgloss.NewStyle().Foreground(p.Muted).Padding(0, 1),
		Hairline:       lipgloss.NewStyle().Foreground(p.Border),
		Sidebar:        lipgloss.NewStyle().Foreground(p.Fg).Padding(0, 1),
		PaneTitle:      lipgloss.NewStyle().Bold(true).Foreground(p.Accent),
		Item:           lipgloss.NewStyle().Foreground(p.Fg).Padding(0, d.PadX),
		ItemSelected:   lipgloss.NewStyle().Bold(true).Background(p.SelectionBg).Foreground(p.SelectionFg).Padding(0, d.PadX),
		ItemMarked:     lipgloss.NewStyle().Foreground(p.Warning).Bold(true).Padding(0, d.PadX),
		Muted:          lipgloss.NewStyle().Foreground(p.Muted),
		DetailHeading:  lipgloss.NewStyle().Bold(true).Foreground(p.Fg),
		DetailKey:      lipgloss.NewStyle().Foreground(p.Muted),
		DetailValue:    lipgloss.NewStyle().Foreground(p.Fg),
		Code:           lipgloss.NewStyle().Foreground(p.Info),
		BadgeSynced:    lipgloss.NewStyle().Foreground(p.Success),
		BadgeModified:  lipgloss.NewStyle().Foreground(p.Warning).Bold(true),
		BadgeConflict:  lipgloss.NewStyle().Foreground(p.Error).Bold(true),
		BadgeOutdated:  lipgloss.NewStyle().Foreground(p.Info).Bold(true),
		BadgeNew:       lipgloss.NewStyle().Foreground(p.Accent).Bold(true),
		BadgeError:     lipgloss.NewStyle().Foreground(p.Error).Bold(true),
		BadgeWarning:   lipgloss.NewStyle().Foreground(p.Warning),
		LayerSyntax:    lipgloss.NewStyle().Foreground(p.Error).Bold(true),
		LayerKB:        lipgloss.NewStyle().Foreground(p.Warning).Bold(true),
		LayerRefs:      lipgloss.NewStyle().Foreground(p.Accent).Bold(true),
		LayerStatic:    lipgloss.NewStyle().Foreground(p.Info),
		FlashInfo:      lipgloss.NewStyle().Foreground(p.Info),
		FlashSuccess:   lipgloss.NewStyle().Foreground(p.Success),
		FlashError:     lipgloss.NewStyle().Foreground(p.Error).Bold(true),
		HintBar:        lipgloss.NewStyle().Foreground(p.Warning),
		HelpBar:        lipgloss.NewStyle().Foreground(p.Muted),
		OverlayBox:     lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(p.Accent).Background(p.Surface).Foreground(p.Fg).Padding(1, 2),
		OverlayTitle:   lipgloss.NewStyle().Bold(true).Foreground(p.Accent),
		OverlaySubtle:  lipgloss.NewStyle().Foreground(p.Muted),
		ActionBarStyle: lipgloss.NewStyle().Foreground(p.Accent),
	}
}
