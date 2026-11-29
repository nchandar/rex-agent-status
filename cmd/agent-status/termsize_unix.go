//go:build unix

package main

import (
	"os"
	"strconv"
	"syscall"
	"unsafe"
)

// terminalSize reports the controlling terminal's cell size, falling back to
// COLUMNS and LINES when stdout is not a terminal (as under Rex capture).
func terminalSize(getenv func(string) string) (int, int) {
	type winsize struct {
		Row, Col, Xpixel, Ypixel uint16
	}
	ws := winsize{}
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, os.Stdout.Fd(),
		uintptr(syscall.TIOCGWINSZ), uintptr(unsafe.Pointer(&ws)))
	if errno == 0 && ws.Col > 0 && ws.Row > 0 {
		return int(ws.Col), int(ws.Row)
	}
	w, _ := strconv.Atoi(getenv("COLUMNS"))
	h, _ := strconv.Atoi(getenv("LINES"))
	if w > 0 && h > 0 {
		return w, h
	}
	return 0, 0
}
