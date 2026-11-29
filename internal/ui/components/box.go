package components

import (
	"image/color"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Border is one box drawing character set.
type Border struct {
	TL, TR, BL, BR, H, V string
}

// Rounded and Heavy are the card borders; selected cards get the heavy one.
var (
	Rounded = Border{TL: "╭", TR: "╮", BL: "╰", BR: "╯", H: "─", V: "│"}
	Heavy   = Border{TL: "┏", TR: "┓", BL: "┗", BR: "┛", H: "━", V: "┃"}
)

// Box draws a bordered box exactly w cells wide. The titles sit in the top
// border, and rows are fitted to w-4 so every line is exactly w cells.
func Box(w int, b Border, edge color.Color, titleLeft, titleRight string, rows []string, bg color.Color) []string {
	if w <= 0 {
		return nil
	}
	if w < 4 {
		return []string{Fit(Span(edge, bg, false, strings.Repeat(b.H, w)), w, bg)}
	}
	left := Span(edge, bg, false, b.TL+b.H+" ") + titleLeft + Gap(1, bg)
	right := Span(edge, bg, false, b.H+b.TR)
	if titleRight != "" {
		right = Gap(1, bg) + titleRight + Gap(1, bg) + Span(edge, bg, false, b.H+b.TR)
	}
	fill := w - ansi.StringWidth(left) - ansi.StringWidth(right)
	if fill < 0 {
		// A title that does not fit loses its right side first.
		right = Gap(1, bg) + Span(edge, bg, false, b.H+b.TR)
		fill = w - ansi.StringWidth(left) - ansi.StringWidth(right)
	}
	if fill < 0 {
		fill = 0
	}
	top := Fit(left+Span(edge, bg, false, strings.Repeat(b.H, max(0, fill)))+right, w, bg)
	iw := w - 4
	out := []string{top}
	for _, r := range rows {
		if iw <= 0 {
			out = append(out, Span(edge, bg, false, b.V)+Gap(w-2, bg)+Span(edge, bg, false, b.V))
			continue
		}
		out = append(out, Span(edge, bg, false, b.V)+Gap(1, bg)+Fit(r, iw, bg)+Gap(1, bg)+Span(edge, bg, false, b.V))
	}
	out = append(out, Fit(Span(edge, bg, false, b.BL+strings.Repeat(b.H, w-2)+b.BR), w, bg))
	return out
}

// Rule draws one horizontal rule of exactly w cells.
func Rule(w int, c color.Color, bg color.Color) string {
	if w <= 0 {
		return ""
	}
	return Span(c, bg, false, strings.Repeat("─", w))
}

// GroupHeading draws a list heading with its count and a rule to fill the width.
func GroupHeading(title string, n, w int, text, rule color.Color, bold bool, bg color.Color) string {
	label := " " + title + " · " + strconv.Itoa(n) + " "
	head := Span(text, bg, bold, label)
	fill := w - ansi.StringWidth(label)
	if fill < 0 {
		fill = 0
	}
	return Fit(head+Span(rule, bg, false, strings.Repeat("─", fill)), w, bg)
}
