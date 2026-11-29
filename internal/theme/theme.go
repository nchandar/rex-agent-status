package theme

import "charm.land/lipgloss/v2"

// DefaultName is the theme used when config names none.
const DefaultName = "catppuccin-mocha"

// Builtin is one named palette.
type Builtin struct {
	Name    string
	Palette Palette
}

// builtins is ordered dark to light for the themes subcommand.
var builtins = []Builtin{
	{"catppuccin-mocha", Mocha},
	{"tokyo-night", TokyoNight},
	{"catppuccin-latte", Latte},
	{"tokyo-night-day", TokyoNightDay},
}

// Names lists the built-in theme names in display order.
func Names() []string {
	out := make([]string, len(builtins))
	for i, b := range builtins {
		out[i] = b.Name
	}
	return out
}

// ByName returns a built-in palette by exact name.
func ByName(name string) (Palette, bool) {
	for _, b := range builtins {
		if b.Name == name {
			return b.Palette, true
		}
	}
	return Palette{}, false
}

// Default returns the fallback palette.
func Default() Palette {
	return Mocha
}

// TokyoNight is Tokyo Night from the approved mock.
var TokyoNight = Palette{
	Bg:     lipgloss.Color("#1a1b26"),
	Bg2:    lipgloss.Color("#16161e"),
	Bg3:    lipgloss.Color("#292e42"),
	Line:   lipgloss.Color("#3b4261"),
	FG:     lipgloss.Color("#c0caf5"),
	FG2:    lipgloss.Color("#a9b1d6"),
	Dim:    lipgloss.Color("#616a95"),
	Red:    lipgloss.Color("#f7768e"),
	Orange: lipgloss.Color("#ff9e64"),
	Yellow: lipgloss.Color("#e0af68"),
	Green:  lipgloss.Color("#9ece6a"),
	Teal:   lipgloss.Color("#73daca"),
	Blue:   lipgloss.Color("#7aa2f7"),
	Purple: lipgloss.Color("#bb9af7"),
	Pink:   lipgloss.Color("#ff007c"),
	SelBg:  lipgloss.Color("#292e42"),
}

// Latte is Catppuccin Latte from the approved mock.
var Latte = Palette{
	Bg:     lipgloss.Color("#eff1f5"),
	Bg2:    lipgloss.Color("#e6e9ef"),
	Bg3:    lipgloss.Color("#ccd0da"),
	Line:   lipgloss.Color("#bcc0cc"),
	FG:     lipgloss.Color("#4c4f69"),
	FG2:    lipgloss.Color("#6c6f85"),
	Dim:    lipgloss.Color("#84879a"),
	Red:    lipgloss.Color("#d20f39"),
	Orange: lipgloss.Color("#fe640b"),
	Yellow: lipgloss.Color("#df8e1d"),
	Green:  lipgloss.Color("#40a02b"),
	Teal:   lipgloss.Color("#179299"),
	Blue:   lipgloss.Color("#1e66f5"),
	Purple: lipgloss.Color("#8839ef"),
	Pink:   lipgloss.Color("#ea76cb"),
	SelBg:  lipgloss.Color("#ccd0da"),
}

// TokyoNightDay is Tokyo Night Day from the approved mock.
var TokyoNightDay = Palette{
	Bg:     lipgloss.Color("#e1e2e7"),
	Bg2:    lipgloss.Color("#d0d5e3"),
	Bg3:    lipgloss.Color("#c4c8da"),
	Line:   lipgloss.Color("#a8aecb"),
	FG:     lipgloss.Color("#3760bf"),
	FG2:    lipgloss.Color("#6172b0"),
	Dim:    lipgloss.Color("#7078a1"),
	Red:    lipgloss.Color("#f52a65"),
	Orange: lipgloss.Color("#b15c00"),
	Yellow: lipgloss.Color("#8c6c3e"),
	Green:  lipgloss.Color("#587539"),
	Teal:   lipgloss.Color("#387068"),
	Blue:   lipgloss.Color("#2e7de9"),
	Purple: lipgloss.Color("#9854f1"),
	Pink:   lipgloss.Color("#d20065"),
	SelBg:  lipgloss.Color("#c4c8da"),
}
