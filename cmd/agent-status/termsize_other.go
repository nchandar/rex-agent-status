//go:build !unix

package main

import "strconv"

// terminalSize falls back to COLUMNS and LINES on platforms without ioctl.
func terminalSize(getenv func(string) string) (int, int) {
	w, _ := strconv.Atoi(getenv("COLUMNS"))
	h, _ := strconv.Atoi(getenv("LINES"))
	if w > 0 && h > 0 {
		return w, h
	}
	return 0, 0
}
