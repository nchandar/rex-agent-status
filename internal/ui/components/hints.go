package components

import (
	"image/color"
	"strings"

	"github.com/nchandar/rex-agent-status/internal/theme"
)

// Hint is one key binding in the footer.
type Hint struct {
	Keys  string
	Label string
}

// Hints draws key hints with blue keys and dim labels.
func Hints(hints []Hint, p theme.Palette, bg color.Color) string {
	parts := make([]string, len(hints))
	for i, h := range hints {
		parts[i] = Span(p.Blue, bg, false, h.Keys) + Span(p.Dim, bg, false, " "+h.Label)
	}
	return strings.Join(parts, Gap(2, bg))
}
