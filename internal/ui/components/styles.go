// Package components holds the small reusable drawing pieces the layouts share.
package components

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Span paints one styled run of text. A nil colour leaves that channel alone.
func Span(fg, bg color.Color, bold bool, s string) string {
	st := lipgloss.NewStyle()
	if fg != nil {
		st = st.Foreground(fg)
	}
	if bg != nil {
		st = st.Background(bg)
	}
	if bold {
		st = st.Bold(true)
	}
	return st.Render(s)
}

// Fit truncates to w cells and pads with spaces painted in bg.
func Fit(s string, w int, bg color.Color) string {
	if w <= 0 {
		return ""
	}
	s = ansi.Truncate(s, w, "…")
	if n := w - ansi.StringWidth(s); n > 0 {
		s += Span(nil, bg, false, strings.Repeat(" ", n))
	}
	return s
}

// Pad fits text without painting the padding.
func Pad(s string, w int) string { return Fit(s, w, nil) }

// Gap draws n spaces painted in bg so a highlighted row stays solid.
func Gap(n int, bg color.Color) string {
	if n <= 0 {
		return ""
	}
	return Span(nil, bg, false, strings.Repeat(" ", n))
}

// Truncate shortens text to w cells without padding.
func Truncate(s string, w int) string {
	if w <= 0 {
		return ""
	}
	return ansi.Truncate(s, w, "…")
}
