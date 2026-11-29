package components

import "image/color"

// Cell fits one table cell to its column width, painting the pad.
func Cell(s string, width int, bg color.Color) string {
	return Fit(s, width, bg)
}
