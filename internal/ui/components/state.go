package components

import (
	"image/color"
	"strings"

	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/theme"
)

var spinnerFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// HasSpinner reports whether s contains a spinner glyph, so a caller can tell
// whether a drawn frame changes on the next tick.
func HasSpinner(s string) bool {
	for _, f := range spinnerFrames {
		if strings.Contains(s, f) {
			return true
		}
	}
	return false
}

// StateDot draws the state glyph; working cycles the spinner.
func StateDot(s model.State, spinner int, p theme.Palette, bg color.Color) string {
	switch s {
	case model.Working:
		return Span(p.Blue, bg, false, spinnerFrames[((spinner%len(spinnerFrames))+len(spinnerFrames))%len(spinnerFrames)])
	case model.Blocked:
		return Span(p.Red, bg, true, "●")
	case model.Error:
		return Span(p.Red, bg, false, "✖")
	case model.Done:
		return Span(p.Green, bg, false, "✔")
	case model.Idle:
		return Span(p.Dim, bg, false, "○")
	default:
		return Span(p.Dim, bg, false, "?")
	}
}

// StateWord draws the state name in its state colour.
func StateWord(s model.State, p theme.Palette, bg color.Color) string {
	c, bold := p.Dim, false
	switch s {
	case model.Blocked:
		c, bold = p.Red, true
	case model.Error:
		c = p.Red
	case model.Working:
		c = p.Blue
	case model.Done:
		c = p.Green
	}
	return Span(c, bg, bold, s.String())
}

// StateBadge draws dot, gap and word as one cell-safe run.
func StateBadge(s model.State, spinner int, p theme.Palette, bg color.Color) string {
	return StateDot(s, spinner, p, bg) + Gap(1, bg) + StateWord(s, p, bg)
}
