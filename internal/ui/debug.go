package ui

import (
	"fmt"

	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/obs"
)

// debugBody draws the D overlay: build, pane shape, counters, the newest
// warnings and the log path. Panel() is only called while the panel is open.
func debugBody(c *frameCtx) []Line {
	lines := []string{
		fmt.Sprintf("debug: pane %dx%d class %s layout %s outline %s surface %s",
			c.o.Width, c.o.Height, ClassOf(c.o.Width), c.o.Layout, c.o.Outline, c.o.Surface),
		fmt.Sprintf("agents visible %d, scope %s, log level %s",
			len(c.list), scopeName(c.o.Scope), obs.CurrentLevel()),
	}
	lines = append(lines, obs.Panel()...)
	lines = append(lines, "press D to close")
	return panelLines(c, lines)
}

// panelLines fits plain text into the body region: exact width and at most h
// rows, so the debug panel cannot break the frame invariants.
func panelLines(c *frameCtx, lines []string) []Line {
	out := make([]Line, 0, len(lines))
	for _, s := range lines {
		if len(out) >= c.h {
			break
		}
		out = append(out, Line{Text: c.d.fit(" "+model.Sanitize(s), c.w)})
	}
	for len(out) < c.h {
		out = append(out, Line{Text: c.d.fit("", c.w)})
	}
	return out
}

func scopeName(s model.Scope) string {
	if s == model.ScopeAll {
		return "all"
	}
	return "session"
}
