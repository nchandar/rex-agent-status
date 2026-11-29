package ui

import (
	"github.com/nchandar/rex-agent-status/internal/model"
)

// sideLayout puts the scrolling card list on the left and the selected agent's
// detail on the right, with activity and summary under it in tall panes.
type sideLayout struct{}

func (sideLayout) Name() string { return "side" }

func (sideLayout) Draw(agents []model.Agent, o Options) Frame {
	return renderFrame(agents, o, sideBody)
}

func sideBody(c *frameCtx) []Line {
	leftW := 52
	if ClassOf(c.o.Width) == XL {
		leftW = 62
	}
	rightW := c.w - leftW - 3
	if rightW < 16 {
		leftW = max(12, (c.w-2)/2)
		rightW = c.w - leftW - 3
	}
	if rightW < 8 {
		leftW, rightW = c.w-2, 0
	}
	left, off := listColumn(leftW, c.h, c.list, c.sel, c.o.Scroll, false, nil, c.o)
	c.o.Scroll = off

	var right []Line
	if rightW > 0 {
		a, _ := c.selected()
		if c.o.Height >= tallHeight && c.h >= 25 {
			detailH := min(20, c.h-8)
			activityH := c.h - detailH - 3
			if activityH < 3 {
				detailH = c.h - 6
				activityH = 3
			}
			right = toLines(detailLines(rightW, detailH, a, c.o))
			right = append(right, toLines(activityLines(rightW, activityH, c.list, c.o.Activity, c.o))...)
			right = append(right, toLines(summaryLines(rightW, c.list, c.o))...)
		} else {
			right = toLines(detailLines(rightW, c.h, a, c.o))
		}
	}

	out := make([]Line, c.h)
	for i := range out {
		text := c.d.gap(1) + c.d.fit(lineAt(left, i), leftW) + c.d.gap(1) + c.d.fit(lineAt(right, i), rightW) + c.d.gap(1)
		line := Line{Text: text}
		if i < len(left) {
			for _, h := range left[i].Hits {
				line.Hits = append(line.Hits, Hit{Agent: h.Agent, X0: 1 + h.X0, X1: 1 + h.X1})
			}
		}
		out[i] = line
	}
	return out
}

func lineAt(lines []Line, i int) string {
	if i < len(lines) {
		return lines[i].Text
	}
	return ""
}
