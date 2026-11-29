package theme_test

import (
	"image/color"
	"math"
	"testing"

	"github.com/nchandar/rex-agent-status/internal/theme"
)

// contrastRatio is the WCAG 2.x ratio between two opaque colours.
func contrastRatio(a, b color.Color) float64 {
	la, lb := luminance(a), luminance(b)
	hi, lo := math.Max(la, lb), math.Min(la, lb)
	return (hi + 0.05) / (lo + 0.05)
}

func luminance(c color.Color) float64 {
	r, g, b, _ := c.RGBA()
	channel := func(v uint32) float64 {
		s := float64(v) / 0xffff
		if s <= 0.04045 {
			return s / 12.92
		}
		return math.Pow((s+0.055)/1.055, 2.4)
	}
	return 0.2126*channel(r) + 0.7152*channel(g) + 0.0722*channel(b)
}

func TestBuiltinContrast(t *testing.T) {
	for _, name := range theme.Names() {
		p, _ := theme.ByName(name)
		if got := contrastRatio(p.FG, p.Bg); got < 4.5 {
			t.Errorf("%s: fg on bg contrast %.2f, want >= 4.5", name, got)
		}
		if got := contrastRatio(p.Dim, p.Bg); got < 3.0 {
			t.Errorf("%s: dim on bg contrast %.2f, want >= 3.0", name, got)
		}
	}
}
