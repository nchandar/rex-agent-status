package ui

import (
	"image/color"
	"sort"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/ui/components"
)

// cardEdge is the border colour: the rule colour by default, the state colour
// when the user asks for state outlines, and the accent for the selection.
func cardEdge(a model.Agent, sel bool, o Options) color.Color {
	p := o.Palette
	if o.Outline == OutlineState {
		switch a.State {
		case model.Blocked, model.Error:
			return p.Red
		case model.Working:
			return p.Blue
		case model.Done:
			return p.Green
		default:
			return p.Dim
		}
	}
	if sel {
		return p.Purple
	}
	return p.Line
}

// doingText is the agent's own activity line. It never falls back to cwd or
// kind: both are detail fields, and repeating them here doubled the cwd.
func doingText(a model.Agent) string {
	return model.Sanitize(a.Doing)
}

// cardSecond is the dim line under the name: the agent's own activity text,
// and no row at all when it has none, so short cards stay short.
func cardSecond(a model.Agent) string {
	return doingText(a)
}

// cardName is the plain "<session> · <title>" name, dropping either half when
// it is empty so a meaningless title never leaves a floating separator.
func cardName(a model.Agent, o Options) string {
	session := model.Sanitize(a.Session)
	title := AgentTitle(a, o.Home)
	switch {
	case session == "":
		return title
	case title == "":
		return session
	default:
		return session + " · " + title
	}
}

// cardLines draws one bordered agent card. mini fits a one-row body, compact
// drops the doing line, and expand adds the accordion detail.
func cardLines(w int, a model.Agent, sel bool, expand, compact, mini bool, o Options) []string {
	d := newDrawer(o)
	edge := cardEdge(a, sel, o)
	border := components.Rounded
	if sel {
		border = components.Heavy
	}
	iw := w - 4
	if iw < 1 {
		return components.Box(w, border, edge, "", "", nil, d.bg)
	}
	word := components.StateWord(a.State, o.Palette, d.bg)
	dot := components.StateDot(a.State, o.Spinner, o.Palette, d.bg)
	left := dot + d.gap(1) + word
	right := ""
	chip := components.Chip(a.Harness, o.Palette)
	// A chip that does not fit would push the card over its own width.
	base := 6 + ansi.StringWidth(a.State.String())
	if w >= base+ansi.StringWidth(chip)+4 {
		right = chip
	}
	rows := []string{cardHead(d, a, iw, o)}
	if !mini {
		if !compact {
			if doing := cardSecond(a); doing != "" {
				rows = append(rows, d.fit(d.s(d.p.Dim, false, doing), iw))
			}
		}
		rows = append(rows, cardStats(d, a, iw, o))
	}
	if expand && !compact && !mini && iw >= 12 {
		rows = append(rows, d.rule(iw))
		rows = append(rows,
			cardKV(d, "tokens", components.Count(a.TokensIn)+" in · "+components.Count(a.TokensOut)+" out", d.p.FG, iw),
			cardKV(d, "cwd", components.Dash(displayPath(a.Cwd, o.Home)), d.p.FG, iw),
			cardKV(d, "branch", components.Dash(a.Branch), d.p.Teal, iw),
		)
	}
	return components.Box(w, border, edge, left, right, rows, d.bg)
}

// cardHead draws the name with the age right-aligned: the session first, dim,
// then the pane title, bold. A meaningless title leaves only the session.
func cardHead(d drawer, a model.Agent, iw int, o Options) string {
	age := components.Age(a.Age)
	maxName := iw - ansi.StringWidth(age) - 1
	if maxName < 3 {
		return d.fit(d.s(d.p.Dim, false, age), iw)
	}
	name := cardNameStyled(d, a, maxName, o)
	return name + d.gap(max(1, maxName-ansi.StringWidth(name))) + d.s(d.p.Dim, false, age)
}

func cardNameStyled(d drawer, a model.Agent, maxW int, o Options) string {
	session := model.Sanitize(a.Session)
	title := AgentTitle(a, o.Home)
	switch {
	case session == "" && title == "":
		return ""
	case title == "":
		return d.s(d.p.Dim, false, components.Truncate(session, maxW))
	case session == "":
		return d.s(d.p.FG, true, components.Truncate(title, maxW))
	}
	sep := " · "
	room := maxW - ansi.StringWidth(session) - ansi.StringWidth(sep)
	if room < 1 {
		// No room for a title: keep the session so the card is still named.
		return d.s(d.p.Dim, false, components.Truncate(session, maxW))
	}
	return d.s(d.p.Dim, false, session) + d.s(d.p.Dim, false, sep) +
		d.s(d.p.FG, true, components.Truncate(title, room))
}

func cardStats(d drawer, a model.Agent, iw int, o Options) string {
	barN := 8
	if iw < 18 {
		barN = 4
	}
	line := ""
	if a.CtxPct == model.NA {
		line = d.s(d.p.Dim, false, "no usage yet")
	} else {
		line = components.ContextBar(a.CtxPct, barN, o.Palette, d.bg) + d.gap(1) +
			d.s(d.p.FG, false, components.Percent(a.CtxPct, a.Approx))
	}
	if iw >= 34 && a.Model != "" {
		line += d.gap(2) + d.s(d.p.Dim, false, components.Dash(a.Model))
	}
	if iw >= 20 && a.Turns > 0 {
		line += d.gap(2) + d.s(d.p.Dim, false, components.Int(a.Turns)+"t")
	}
	return d.fit(line, iw)
}

func cardKV(d drawer, label, value string, c color.Color, iw int) string {
	label = components.Pad(label, 8)
	return d.s(d.p.Dim, false, label) + d.fit(d.s(c, false, value), iw-8)
}

// displayPath abbreviates the home directory as "~" for drawing only; the raw
// path stays in CwdRaw for stat and git.
func displayPath(p, home string) string {
	p = strings.TrimSpace(p)
	home = strings.TrimSuffix(strings.TrimSpace(home), "/")
	if p == "" || home == "" || home == "/" {
		return p
	}
	if p == home {
		return "~"
	}
	if strings.HasPrefix(p, home+"/") {
		return "~" + p[len(home):]
	}
	return p
}

// plannedRow is one list row before its text is drawn. Windowing plans at this
// cheap level so only rows on screen pay for a card render.
type plannedRow struct {
	agent   int // -1 for a heading, a gap or an extra line
	line    int // row inside the agent's card
	heading int // index in plannedRows.headings, -1 when not a heading
	extra   int // index in the extra lines, -1 when not an extra
	gap     bool
}

type rowPlan struct {
	rows     []plannedRow
	headings []heading
}

// heading is a group title and its member count, both computed once.
type heading struct {
	name  string
	need  bool
	count int
}

func groupHeading(h heading, w int, o Options, d drawer) string {
	tc, bold := o.Palette.Dim, true
	if h.need {
		tc = o.Palette.Red
	}
	return components.GroupHeading(h.name, h.count, w, tc, o.Palette.Line, bold, d.bg)
}

func groupOf(st model.State) (string, bool) {
	switch st {
	case model.Blocked, model.Error:
		return "NEEDS YOU", true
	case model.Done:
		return "DONE", false
	case model.Working:
		return "WORKING", false
	default:
		return "IDLE", false
	}
}

// planList sizes every row without drawing it: card heights are fixed by the
// mode, so a long list costs one pass, not one render per agent.
func planList(w int, list []model.Agent, sel int, expand bool, extra int, compact, mini, selectedGap bool) rowPlan {
	plan := rowPlan{rows: make([]plannedRow, 0, len(list)*5+extra)}
	lastGroup := ""
	for i, a := range list {
		if selectedGap && i == sel && i > 0 {
			plan.rows = append(plan.rows, plannedRow{agent: -1, heading: -1, extra: -1, gap: true})
		}
		if len(list) > 5 {
			if name, need := groupOf(a.State); name != lastGroup {
				lastGroup = name
				n := 0
				for _, x := range list {
					if g, _ := groupOf(x.State); g == name {
						n++
					}
				}
				plan.headings = append(plan.headings, heading{name: name, need: need, count: n})
				plan.rows = append(plan.rows, plannedRow{agent: -1, heading: len(plan.headings) - 1, extra: -1})
			}
		}
		n := cardRowCount(a, w, expand && i == sel, compact, mini)
		for row := 0; row < n; row++ {
			plan.rows = append(plan.rows, plannedRow{agent: i, line: row, heading: -1, extra: -1})
		}
	}
	for i := range extra {
		plan.rows = append(plan.rows, plannedRow{agent: -1, heading: -1, extra: i})
	}
	return plan
}

// planOffset is windowRows' scroll rule over planned rows: keep the selected
// card whole when it fits, and its title row visible when the wheel scrolls
// inside a taller one.
func planOffset(plan rowPlan, h, sel int, o Options) int {
	if len(plan.rows) == 0 {
		return 0
	}
	off := max(0, min(o.Scroll, max(0, len(plan.rows)-h)))
	s, e := -1, -1
	for i, r := range plan.rows {
		if r.agent == sel && (r.heading < 0 && r.extra < 0) {
			if s < 0 {
				s = i
			}
			e = i + 1
		}
	}
	if s >= 0 {
		switch {
		case o.Partial:
			if off > s+1 {
				off = s + 1
			}
			if off+h <= s {
				off = s
			}
		case e-s >= h:
			off = s
		case s < off:
			off = s
		case e > off+h:
			off = e - h
		}
	}
	return max(0, min(off, max(0, len(plan.rows)-h)))
}

// listColumn stacks cards into h rows, with group headings and scroll indicators.
// It plans first and draws only the rows inside the window.
func listColumn(w, h int, list []model.Agent, sel, scroll int, expand bool, extra []Line, o Options) ([]Line, int) {
	if h <= 0 || w <= 0 {
		return nil, 0
	}
	d := newDrawer(o)
	mini := h < 4
	compact := !mini && h < 5
	limit := h - len(extra)
	if limit < 1 {
		limit = h
	}
	gaps := listFitsWithSelectedGap(w, list, expand, sel, h, limit)
	plan := planList(w, list, sel, expand, len(extra), compact, mini, gaps)
	if len(plan.rows) == 0 {
		out := make([]Line, h)
		for i := range out {
			out[i] = Line{Text: d.fit("", w)}
		}
		return out, 0
	}
	o.Scroll = scroll
	off := planOffset(plan, h, sel, o)

	above := map[int]bool{}
	for _, r := range plan.rows[:min(off, len(plan.rows))] {
		if r.agent >= 0 {
			above[r.agent] = true
		}
	}
	below := map[int]bool{}
	for _, r := range plan.rows[min(off+h, len(plan.rows)):] {
		if r.agent >= 0 {
			below[r.agent] = true
		}
	}
	cards := map[int][]string{}
	out := make([]Line, h)
	for i := range out {
		j := off + i
		if j >= len(plan.rows) {
			out[i] = Line{Text: d.fit("", w)}
			continue
		}
		r := plan.rows[j]
		switch {
		case r.gap:
			out[i] = Line{Text: d.fit("", w)}
		case r.agent >= 0:
			lines, ok := cards[r.agent]
			if !ok {
				lines = cardLines(w, list[r.agent], r.agent == sel, expand && r.agent == sel, compact, mini, o)
				cards[r.agent] = lines
			}
			text := ""
			if r.line < len(lines) {
				text = lines[r.line]
			}
			out[i] = Line{Text: d.fit(text, w), Hits: []Hit{{Agent: r.agent, X0: 0, X1: w}}}
		case r.heading >= 0:
			out[i] = Line{Text: d.fit(groupHeading(plan.headings[r.heading], w, o, d), w)}
		case r.extra >= 0:
			out[i] = Line{Text: d.fit(extra[r.extra].Text, w)}
		}
	}
	na, nb := len(above), len(below)
	if na == 0 && off > 0 {
		na = off
	}
	if nb == 0 && off+h < len(plan.rows) {
		nb = len(plan.rows) - (off + h)
	}
	if off > 0 && h > 1 && out[0].AgentAt(0) != sel {
		out[0] = Line{Text: d.fit(d.s(d.p.Dim, false, " ▲ "+strconv.Itoa(na)+" more"), w)}
	}
	if off+h < len(plan.rows) && h > 1 && out[h-1].AgentAt(0) != sel {
		// Never leave a card's top border orphaned above the indicator.
		if r := plan.rows[off+h-2]; r.agent >= 0 && r.line == 0 {
			out[h-2] = Line{Text: d.fit("", w)}
		}
		out[h-1] = Line{Text: d.fit(d.s(d.p.Dim, false, " ▼ "+strconv.Itoa(nb)+" more"), w)}
	}
	return out, off
}

// detailLines draws the full selected-agent card at exactly h rows.
func detailLines(w, h int, a model.Agent, o Options) []string {
	if w <= 0 || h <= 0 {
		return nil
	}
	d := newDrawer(o)
	stateRow := d.s(d.p.Dim, false, components.Pad("state", 8)) + components.StateDot(a.State, o.Spinner, o.Palette, d.bg) + d.gap(1) + components.StateWord(a.State, o.Palette, d.bg) + d.s(d.p.Dim, false, stateKind(a))
	ctxRow := d.s(d.p.Dim, false, components.Pad("context", 8)) + d.s(d.p.Dim, false, "no usage yet")
	if a.CtxPct != model.NA {
		ctxRow = d.s(d.p.Dim, false, components.Pad("context", 8)) + components.ContextBar(a.CtxPct, 12, o.Palette, d.bg) + d.gap(1) + d.s(d.p.FG, false, components.Percent(a.CtxPct, a.Approx))
	}
	rows := []string{
		cardKV(d, "tool", components.Chip(a.Harness, o.Palette)+" "+components.Dash(a.Model), d.p.FG, w-4),
		cardKV(d, "effort", components.Dash(a.Effort), d.p.FG, w-4),
		d.fit(stateRow, w-4),
		d.fit(ctxRow, w-4),
		cardKV(d, "tokens", components.Count(a.TokensIn)+" in · "+components.Count(a.TokensOut)+" out", d.p.FG, w-4),
		cardKV(d, "cache", components.Count(a.Cache), d.p.FG, w-4),
		cardKV(d, "turns", components.Int(a.Turns)+" · age "+components.Age(a.Age), d.p.FG, w-4),
		cardKV(d, "cwd", components.Dash(displayPath(a.Cwd, o.Home)), d.p.FG, w-4),
		cardKV(d, "branch", components.Dash(a.Branch), d.p.Teal, w-4),
		cardKV(d, "block", components.Dash(a.ID), d.p.Dim, w-4),
	}
	// Only a real doing line earns the accent block; an empty one would read as
	// content and repeat the cwd-shaped placeholder the first capture showed.
	if doing := doingText(a); doing != "" {
		rows = append(rows,
			d.fit("", w-4),
			d.s(d.p.Orange, false, "▌ ")+d.fit(d.s(d.p.FG, false, doing), w-6),
		)
	}
	rows = append(rows,
		d.fit("", w-4),
		d.s(d.p.Dim, true, "HISTORY"),
	)
	for _, tr := range a.History {
		ago := "now"
		if tr.Ago > 0 {
			ago = components.Age(tr.Ago) + " ago"
		}
		word := components.StateWord(tr.State, o.Palette, d.bg)
		pad := max(1, w-4-ansi.StringWidth(word)-ansi.StringWidth(ago))
		rows = append(rows, word+d.gap(pad)+d.s(d.p.Dim, false, ago))
	}
	inner := h - 2
	if inner < 0 {
		inner = 0
	}
	if inner < 10 {
		// Short detail cards keep identity and location before counters.
		compact := []string{rows[0], rows[1], rows[2], rows[3], rows[4], rows[7], rows[8], rows[5], rows[6]}
		if inner < len(compact) {
			compact = compact[:inner]
		}
		rows = compact
	} else if len(rows) > inner {
		rows = rows[:inner]
	}
	for len(rows) < inner {
		rows = append(rows, d.fit("", w-4))
	}
	title := d.s(d.p.Purple, true, components.Truncate(cardName(a, o), max(1, w-8)))
	return components.Box(w, components.Rounded, o.Palette.Line, title, "", rows, d.bg)
}

func stateKind(a model.Agent) string {
	if a.Kind == "" {
		return ""
	}
	return " (" + model.Sanitize(a.Kind) + ")"
}

type feedRow struct {
	when    string
	sortKey int64
	state   model.State
	tab     string
	har     string
}

// activityLines draws the cross-agent feed; without one it falls back to the
// visible agents' history so a direct Render still has something to show.
func activityLines(w, h int, list []model.Agent, events []model.Activity, o Options) []string {
	d := newDrawer(o)
	rows := make([]feedRow, 0, len(events))
	if len(events) > 0 {
		for _, ev := range events {
			when := "--:--"
			if !ev.Time.IsZero() {
				when = ev.Time.Format("15:04")
			}
			rows = append(rows, feedRow{
				when: when, sortKey: ev.Time.UnixNano(),
				state: ev.To, tab: model.Sanitize(ev.Tab), har: model.Sanitize(ev.Harness),
			})
		}
	} else {
		for _, a := range list {
			for _, tr := range a.History {
				when := "now"
				if tr.Ago > 0 {
					when = components.Age(tr.Ago) + " ago"
				}
				rows = append(rows, feedRow{
					when: when, sortKey: -int64(tr.Ago),
					state: tr.State, tab: AgentName(a, o.Home), har: a.Harness,
				})
			}
		}
	}
	sort.SliceStable(rows, func(i, j int) bool { return rows[i].sortKey > rows[j].sortKey })
	out := make([]string, 0, len(rows))
	for _, f := range rows {
		line := d.s(d.p.Dim, false, components.Pad(f.when, 9)) + d.s(d.colorFor(f.state), false, components.Pad(f.state.String(), 8)) + components.Chip(f.har, o.Palette) + d.gap(1) + d.s(d.p.FG, false, f.tab)
		out = append(out, d.fit(line, w-4))
	}
	if len(out) == 0 {
		out = append(out, d.s(d.p.Dim, false, "no recent activity"))
	}
	inner := max(0, h-2)
	if len(out) > inner {
		out = out[:inner]
	}
	for len(out) < inner {
		out = append(out, "")
	}
	return components.Box(w, components.Rounded, o.Palette.Line, d.s(d.p.Purple, true, "activity"), d.s(d.p.Dim, false, strconv.Itoa(len(rows))+" events"), out, d.bg)
}

// summaryLines draws the counts and average context strip.
func summaryLines(w int, list []model.Agent, o Options) []string {
	d := newDrawer(o)
	counts := map[model.State]int{}
	sum, known := 0, 0
	for _, a := range list {
		counts[a.State]++
		if a.CtxPct != model.NA {
			sum += a.CtxPct
			known++
		}
	}
	var parts []string
	for _, st := range []model.State{model.Blocked, model.Error, model.Working, model.Done, model.Idle} {
		if counts[st] == 0 {
			continue
		}
		icon := map[model.State]string{model.Blocked: "●", model.Error: "✖", model.Working: "⠙", model.Done: "✔", model.Idle: "○"}[st]
		parts = append(parts, d.s(d.colorFor(st), false, icon+" "+strconv.Itoa(counts[st])+"  "))
	}
	if len(parts) > 0 {
		parts = append(parts, d.s(d.p.Dim, false, "│  "))
	}
	avg := 0
	if known > 0 {
		avg = int(float64(sum)/float64(known) + 0.5)
	}
	c := d.p.Green
	if avg >= 85 {
		c = d.p.Red
	} else if avg >= 60 {
		c = d.p.Yellow
	}
	row := strings.Join(parts, "")
	if len(list) == 0 {
		row = d.s(d.p.Dim, false, "no agents")
	} else {
		row += d.s(d.p.Dim, false, "ctx avg ") + d.s(c, false, strconv.Itoa(avg)+"%")
	}
	return components.Box(w, components.Rounded, o.Palette.Line, d.s(d.p.Purple, true, "summary"), "", []string{d.fit(row, w-4)}, d.bg)
}

// emptyBody centers the how-to-start card in the body.
func emptyBody(c *frameCtx) []Line {
	d := c.d
	cw := min(c.w-2, 40)
	if cw < 10 {
		return nil
	}
	lines := []string{
		d.s(d.p.FG, true, "No agents in this session"),
		"",
		d.s(d.p.Dim, false, "Start claude, codex, opencode or pi"),
		d.s(d.p.Dim, false, "in a tab and it appears here."),
		"",
		d.s(d.p.Dim, false, "a  shows every session"),
	}
	card := components.Box(cw, components.Rounded, c.d.p.Line, d.s(d.p.Purple, true, "agents"), "", lines, c.d.bg)
	top := max(0, (c.h-len(card))/2)
	left := max(0, (c.w-cw)/2)
	out := make([]Line, c.h)
	for i := range out {
		out[i] = Line{Text: c.d.fit("", c.w)}
	}
	for i, l := range card {
		if top+i >= c.h {
			break
		}
		out[top+i] = Line{Text: d.fit(d.gap(left)+l, c.w)}
	}
	return out
}
