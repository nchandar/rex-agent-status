package ui

import (
	"github.com/nchandar/rex-agent-status/internal/model"
)

// boardLayout shows whole-card columns by group, with the selected agent's
// detail and the activity feed underneath when the pane is tall.
type boardLayout struct{}

func (boardLayout) Name() string { return "board" }

func (boardLayout) Draw(agents []model.Agent, o Options) Frame {
	return renderFrame(agents, o, boardBody)
}

func boardBody(c *frameCtx) []Line {
	const margin, gap = 1, 1
	if c.w < 40 {
		return stackBody(c)
	}
	cw := (c.w - 2*margin - 2*gap) / 3
	if cw < 12 {
		return stackBody(c)
	}
	widths := []int{cw, cw, cw}
	if rem := c.w - 2*margin - 3*cw - 2*gap; rem > 0 {
		widths[2] += rem
	}
	boardH := c.h
	tall := false
	if c.o.Height >= tallHeight && c.h >= 28 {
		boardH = c.h - 22
		tall = boardH >= 6
		if !tall {
			boardH = c.h
		}
	}

	groups := []struct {
		name   string
		states []model.State
	}{
		{"NEEDS YOU", []model.State{model.Blocked, model.Error}},
		{"DONE", []model.State{model.Done}},
		{"WORKING", []model.State{model.Working, model.Idle, model.Unknown}},
	}
	cols := make([][]Line, len(groups))
	for gi, g := range groups {
		colW := widths[gi]
		need := g.name == "NEEDS YOU"
		members := make([]int, 0, len(c.list))
		for i, a := range c.list {
			for _, st := range g.states {
				if a.State == st {
					members = append(members, i)
					break
				}
			}
		}
		base := 1 // the group heading
		lastState := model.Unknown
		for _, i := range members {
			a := c.list[i]
			if g.name == "WORKING" && a.State == model.Idle && lastState != model.Idle {
				base++
			}
			lastState = a.State
			base += cardRowCount(a, colW, false, true, false)
		}
		// One breathing row above the selected card when the column has room.
		selectedGap := false
		for k, i := range members {
			if i == c.sel && k > 0 && base+1 <= boardH {
				selectedGap = true
				break
			}
		}
		rows := []boardRow{{agent: -1, heading: &heading{name: g.name, need: need, count: len(members)}}}
		lastState = model.Unknown
		for k, i := range members {
			a := c.list[i]
			separated := false
			if g.name == "WORKING" && a.State == model.Idle && lastState != model.Idle {
				rows = append(rows, boardRow{agent: -1, separator: true})
				separated = true
			}
			lastState = a.State
			if selectedGap && i == c.sel && k > 0 && !separated {
				rows = append(rows, boardRow{agent: -1, gap: true})
			}
			n := cardRowCount(a, colW, false, true, false)
			for row := 0; row < n; row++ {
				rows = append(rows, boardRow{agent: i, member: i, line: row})
			}
		}
		if len(members) == 0 {
			rows = append(rows, boardRow{agent: -1, none: true})
		}
		cols[gi] = boardColumn(rows, colW, boardH, c.sel, c.list, c.o)
	}

	out := make([]Line, 0, c.h)
	for k := 0; k < boardH; k++ {
		line := c.d.gap(margin)
		var hits []Hit
		x := margin
		for ci := range cols {
			text := ""
			if k < len(cols[ci]) {
				text = cols[ci][k].Text
			}
			line += c.d.fit(text, widths[ci])
			if k < len(cols[ci]) {
				for _, h := range cols[ci][k].Hits {
					hits = append(hits, Hit{Agent: h.Agent, X0: x, X1: x + widths[ci]})
				}
			}
			x += widths[ci]
			if ci < len(cols)-1 {
				line += c.d.gap(gap)
				x += gap
			}
		}
		out = append(out, Line{Text: c.d.fit(line, c.w), Hits: hits})
	}

	if tall {
		out = append(out, Line{Text: c.d.fit("", c.w)})
		dh := c.h - boardH - 1
		half := (c.w - 2*margin - gap) / 2
		if dh > 0 && half >= 12 {
			a, _ := c.selected()
			det := detailLines(half, dh, a, c.o)
			act := activityLines(c.w-2*margin-gap-half, dh, c.list, c.o.Activity, c.o)
			for q := 0; q < dh; q++ {
				d, s := "", ""
				if q < len(det) {
					d = det[q]
				}
				if q < len(act) {
					s = act[q]
				}
				out = append(out, Line{Text: c.d.gap(margin) + c.d.fit(d, half) + c.d.gap(gap) + c.d.fit(s, c.w-2*margin-gap-half)})
			}
		}
	}
	return out
}

// boardRow is one planned board line; card text is drawn only when it lands
// inside the visible window.
type boardRow struct {
	agent     int // -1 for chrome
	member    int // index into the visible list for a card row
	line      int // row inside the card
	heading   *heading
	separator bool
	none      bool
	gap       bool
}

func boardColumn(rows []boardRow, w, h, sel int, list []model.Agent, o Options) []Line {
	d := newDrawer(o)
	if h <= 0 {
		return nil
	}
	type span struct{ start, end int }
	blocks := make([]span, 0, len(rows))
	for i, r := range rows {
		if n := len(blocks); n > 0 && rows[i-1].agent == r.agent {
			blocks[n-1].end = i + 1
			continue
		}
		blocks = append(blocks, span{start: i, end: i + 1})
	}
	selBlock := -1
	for i, b := range blocks {
		if rows[b.start].agent == sel {
			selBlock = i
			break
		}
	}
	fitEnd := func(start int) int {
		used, end := 0, start
		for end < len(blocks) {
			reserve := 0
			if end+1 < len(blocks) {
				reserve = 1
			}
			n := blocks[end].end - blocks[end].start
			if used+n+reserve > h && end > start {
				break
			}
			used += n
			end++
		}
		return end
	}
	start, end := 0, fitEnd(0)
	if selBlock >= 0 {
		for start < len(blocks) && (selBlock < start || selBlock >= end) {
			start++
			end = fitEnd(start)
		}
	}
	out := make([]Line, 0, h)
	if start < len(blocks) {
		first, last := blocks[start].start, blocks[min(end, len(blocks))-1].end
		cards := map[int][]string{}
		for _, r := range rows[first:last] {
			switch {
			case r.gap:
				out = append(out, Line{Text: d.fit("", w)})
			case r.agent >= 0:
				lines, ok := cards[r.member]
				if !ok {
					lines = cardLines(w, list[r.member], r.member == sel, false, true, false, o)
					cards[r.member] = lines
				}
				text := ""
				if r.line < len(lines) {
					text = lines[r.line]
				}
				line := Line{Text: d.fit(text, w), Hits: []Hit{{Agent: r.member, X0: 0, X1: w}}}
				out = append(out, line)
			case r.heading != nil:
				out = append(out, Line{Text: d.fit(groupHeading(*r.heading, w, o, d), w)})
			case r.separator:
				label := " IDLE "
				fill := w - len(label) - 1
				if fill < 0 {
					fill = 0
				}
				out = append(out, Line{Text: d.fit(d.s(d.p.Dim, true, label)+d.rule(fill), w)})
			case r.none:
				out = append(out, Line{Text: d.fit(d.s(d.p.Dim, false, "  none"), w)})
			}
		}
	}
	for len(out) < h {
		out = append(out, Line{Text: d.fit("", w)})
	}
	out = out[:h]
	if end < len(blocks) && h > 1 && out[h-1].AgentAt(0) != sel {
		out[h-1] = Line{Text: d.fit(d.s(d.p.Dim, false, " ▼ more"), w)}
	}
	if start > 0 && h > 1 && out[0].AgentAt(0) != sel {
		out[0] = Line{Text: d.fit(d.s(d.p.Dim, false, " ▲ more"), w)}
	}
	return out
}
