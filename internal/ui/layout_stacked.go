package ui

import (
	"github.com/charmbracelet/x/ansi"

	"github.com/nchandar/rex-agent-status/internal/model"
)

// stackLayout stacks cards in one scrolling column on narrow panes, and puts
// detail, activity and the summary under the list on tall wide ones.
type stackLayout struct{}

func (stackLayout) Name() string { return "stack" }

func (stackLayout) Draw(agents []model.Agent, o Options) Frame {
	return renderFrame(agents, o, stackBody)
}

func stackBody(c *frameCtx) []Line {
	cls := ClassOf(c.o.Width)
	narrow := cls == XS || cls == S
	// A medium pane only takes the wide path when the extras fit; otherwise the
	// selected card keeps expanding inline.
	if !narrow && cls == M && !mediumFitsExtras(c) {
		narrow = true
	}
	if narrow {
		w := c.w - 2
		if w < 8 {
			w = c.w
		}
		margin := max(0, (c.w-w)/2)
		lines, off := listColumn(w, c.h, c.list, c.sel, c.o.Scroll, true, nil, c.o)
		c.o.Scroll = off
		return shiftLines(lines, margin, c.w, c.d)
	}
	cw := min(c.w-2, 110)
	if cw < 20 {
		cw = c.w
	}
	margin := max(0, (c.w-cw)/2)
	gaps := listFitsWithSelectedGap(cw, c.list, false, c.sel, c.h, c.h)
	lines, off := listColumn(cw, c.h, c.list, c.sel, c.o.Scroll, false, stackExtras(c, cw, gaps), c.o)
	c.o.Scroll = off
	return shiftLines(lines, margin, c.w, c.d)
}

// mediumFitsExtras reports whether a medium pane has room under its list for
// the detail, activity and summary cards.
func mediumFitsExtras(c *frameCtx) bool {
	cw := min(c.w-2, 110)
	gaps := listFitsWithSelectedGap(cw, c.list, false, c.sel, c.h, c.h)
	return stackExtras(c, cw, gaps) != nil
}

// cardRowCount is the drawn height of one card at width w. It must mirror
// cardLines: a narrow card, or one in compact/mini mode, drops the detail rows.
func cardRowCount(a model.Agent, w int, expand, compact, mini bool) int {
	if w < 4 {
		return 1
	}
	if w == 4 {
		// cardLines falls back to a bare box when no inner column is left.
		return 2
	}
	n := 3 // top and bottom borders plus one content row
	if !mini {
		if !compact && doingText(a) != "" {
			n++ // doing line, drawn only when there is one
		}
		n++ // stats line
	}
	if expand && !compact && !mini && w-4 >= 12 {
		n += 4 // rule, tokens, cwd, branch
	}
	return n
}

// listHeight is the row count of the cards and group headings before extras.
func listHeight(w int, list []model.Agent, expand bool, sel, bodyH int, o Options) int {
	mini := bodyH < 4
	compact := !mini && bodyH < 5
	n := 0
	last := ""
	for i, a := range list {
		if len(list) > 5 {
			if name, _ := groupOf(a.State); name != last {
				last = name
				n++
			}
		}
		n += cardRowCount(a, w, expand && i == sel, compact, mini)
	}
	return n
}

// listFitsWithSelectedGap reports whether one breathing row above the selected
// card still fits limit; a short pane drops it so no card leaves the view.
func listFitsWithSelectedGap(w int, list []model.Agent, expand bool, sel, bodyH, limit int) bool {
	if sel < 1 || sel >= len(list) || limit < 1 {
		return false
	}
	return listHeight(w, list, expand, sel, bodyH, Options{})+1 <= limit
}

// stackExtras sizes the under-list cards so the summary stays on screen.
func stackExtras(c *frameCtx, cw int, gaps bool) []Line {
	a, ok := c.selected()
	if !ok {
		return nil
	}
	available := c.h - listHeight(cw, c.list, false, c.sel, c.h, c.o)
	if gaps {
		available--
	}
	if available < 16 {
		return nil
	}
	remaining := available - 3 // three gaps between the four sections
	summaryH := 3
	detailH := min(19, max(8, remaining-summaryH-8))
	activityH := remaining - summaryH - detailH
	if activityH > 12 {
		detailH = min(19, detailH+activityH-12)
		activityH = 12
	}
	if activityH < 4 {
		activityH = 4
		detailH = remaining - summaryH - activityH
	}
	if detailH < 4 {
		return nil
	}
	var extra []Line
	extra = append(extra, Line{Text: c.d.fit("", cw)})
	extra = append(extra, toLines(detailLines(cw, detailH, a, c.o))...)
	extra = append(extra, Line{Text: c.d.fit("", cw)})
	extra = append(extra, toLines(activityLines(cw, activityH, c.list, c.o.Activity, c.o))...)
	extra = append(extra, Line{Text: c.d.fit("", cw)})
	extra = append(extra, toLines(summaryLines(cw, c.list, c.o))...)
	return extra
}

// shiftLines indents a body to its centered column and widens hits with it.
func shiftLines(lines []Line, margin, w int, d drawer) []Line {
	out := make([]Line, len(lines))
	for i, l := range lines {
		hits := make([]Hit, 0, len(l.Hits))
		for _, h := range l.Hits {
			hits = append(hits, Hit{Agent: h.Agent, X0: margin + h.X0, X1: margin + h.X1})
		}
		text := d.gap(margin) + l.Text
		out[i] = Line{Text: ansi.Truncate(text, w, "…"), Hits: hits}
	}
	return out
}

// toLines adapts component strings to frame lines with no hits.
func toLines(in []string) []Line {
	out := make([]Line, len(in))
	for i, s := range in {
		out[i] = Line{Text: s}
	}
	return out
}
