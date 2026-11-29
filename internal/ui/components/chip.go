package components

import (
	"strings"

	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/theme"
)

// Chip draws the solid harness tag: Claude orange, Codex green, OpenCode blue, Pi purple.
func Chip(harness string, p theme.Palette) string {
	// Sanitize first: lowercasing an untrusted multi-megabyte harness would
	// cost a copy on every frame.
	text := model.Sanitize(harness)
	bg, fg := p.Bg3, p.FG2
	switch strings.ToLower(text) {
	case "claude":
		bg, fg = p.Orange, p.Bg2
	case "codex":
		bg, fg = p.Green, p.Bg2
	case "opencode":
		bg, fg = p.Blue, p.Bg2
	case "pi":
		bg, fg = p.Purple, p.Bg2
	}
	if text == "" {
		text = "-"
	}
	return Span(fg, bg, true, " "+Truncate(text, 8)+" ")
}
