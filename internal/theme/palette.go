// Package theme holds the colour tokens the UI draws with.
package theme

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// Palette names every token the UI draws with.
type Palette struct {
	Bg     color.Color
	Bg2    color.Color
	Bg3    color.Color
	Line   color.Color
	FG     color.Color
	FG2    color.Color
	Dim    color.Color
	Red    color.Color
	Orange color.Color
	Yellow color.Color
	Green  color.Color
	Teal   color.Color
	Blue   color.Color
	Purple color.Color
	Pink   color.Color
	SelBg  color.Color
}

// Mocha is the default palette, from the approved mock.
var Mocha = Palette{
	Bg:     lipgloss.Color("#1e1e2e"),
	Bg2:    lipgloss.Color("#181825"),
	Bg3:    lipgloss.Color("#313244"),
	Line:   lipgloss.Color("#45475a"),
	FG:     lipgloss.Color("#cdd6f4"),
	FG2:    lipgloss.Color("#a6adc8"),
	Dim:    lipgloss.Color("#6c7086"),
	Red:    lipgloss.Color("#f38ba8"),
	Orange: lipgloss.Color("#fab387"),
	Yellow: lipgloss.Color("#f9e2af"),
	Green:  lipgloss.Color("#a6e3a1"),
	Teal:   lipgloss.Color("#94e2d5"),
	Blue:   lipgloss.Color("#89b4fa"),
	Purple: lipgloss.Color("#cba6f7"),
	Pink:   lipgloss.Color("#f5c2e7"),
	SelBg:  lipgloss.Color("#313244"),
}
