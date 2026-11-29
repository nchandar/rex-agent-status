package components

import (
	"image/color"
	"math"
	"strings"

	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/theme"
)

// Level is a context bar severity.
type Level int

const (
	LevelNone Level = iota
	LevelOK
	LevelWarn
	LevelHot
)

// ContextLevel maps a percentage to the green, yellow, red thresholds.
func ContextLevel(pct int) Level {
	switch {
	case pct == model.NA:
		return LevelNone
	case pct < 60:
		return LevelOK
	case pct < 85:
		return LevelWarn
	default:
		return LevelHot
	}
}

// ContextBar draws n cells filled to pct, coloured by severity.
func ContextBar(pct, n int, p theme.Palette, bg color.Color) string {
	if pct == model.NA {
		return Span(p.Dim, bg, false, "-")
	}
	on := int(math.Round(float64(pct) / 100 * float64(n)))
	on = max(0, min(on, n))
	c := p.Green
	switch ContextLevel(pct) {
	case LevelWarn:
		c = p.Yellow
	case LevelHot:
		c = p.Red
	}
	return Span(c, bg, false, strings.Repeat("█", on)) + Span(p.Line, bg, false, strings.Repeat("░", n-on))
}
