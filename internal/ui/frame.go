package ui

import (
	"image/color"
	"strconv"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/theme"
	"github.com/nchandar/rex-agent-status/internal/ui/components"
)

// drawer paints runs against one surface. A nil bg keeps the terminal background.
type drawer struct {
	p  theme.Palette
	bg color.Color
}

func newDrawer(o Options) drawer {
	if o.Surface == SurfaceSolid {
		return drawer{p: o.Palette, bg: o.Palette.Bg}
	}
	return drawer{p: o.Palette}
}

func (d drawer) s(c color.Color, bold bool, text string) string {
	return components.Span(c, d.bg, bold, text)
}

func (d drawer) fit(s string, w int) string { return components.Fit(s, w, d.bg) }

func (d drawer) gap(n int) string { return components.Gap(n, d.bg) }

func (d drawer) rule(w int) string { return components.Rule(w, d.p.Line, d.bg) }

// frameCtx is the shared inner region one layout fills.
type frameCtx struct {
	o    Options
	d    drawer
	w, h int
	list []model.Agent
	sel  int
}

func (c *frameCtx) selected() (model.Agent, bool) {
	if c.sel < 0 || c.sel >= len(c.list) {
		return model.Agent{}, false
	}
	return c.list[c.sel], true
}

func sessionName(o Options) string {
	if o.CurrentSessionLabel != "" {
		return model.Sanitize(o.CurrentSessionLabel)
	}
	if o.CurrentSession != "" {
		return model.Sanitize(o.CurrentSession)
	}
	return "all sessions"
}

// countsLine draws the live state counts, words only when there is room.
func (d drawer) countsLine(list []model.Agent, o Options, words bool) string {
	counts := map[model.State]int{}
	for _, a := range list {
		counts[a.State]++
	}
	var parts []string
	for _, st := range []model.State{model.Blocked, model.Error, model.Working, model.Done, model.Idle} {
		n := counts[st]
		if n == 0 {
			continue
		}
		var icon string
		switch st {
		case model.Blocked:
			icon = d.s(d.p.Red, true, "●")
		case model.Error:
			icon = d.s(d.p.Red, false, "✖")
		case model.Working:
			icon = d.s(d.p.Blue, false, components.StateDot(model.Working, o.Spinner, d.p, d.bg))
		case model.Done:
			icon = d.s(d.p.Green, false, "✔")
		default:
			icon = d.s(d.p.Dim, false, "○")
		}
		text := icon + d.s(d.colorFor(st), false, " "+strconv.Itoa(n))
		if words {
			text += d.s(d.p.Dim, false, " "+st.String())
		}
		parts = append(parts, text)
	}
	if len(parts) == 0 {
		return d.s(d.p.Dim, false, "no agents")
	}
	return strings.Join(parts, d.gap(2))
}

func (d drawer) colorFor(st model.State) color.Color {
	switch st {
	case model.Blocked, model.Error:
		return d.p.Red
	case model.Working:
		return d.p.Blue
	case model.Done:
		return d.p.Green
	default:
		return d.p.Dim
	}
}

// frameMargin keeps chrome text one column off the outer border.
const frameMargin = 1

// chromeRow pads one row of chrome so it is exactly w cells with a blank
// column inside each border.
func chromeRow(d drawer, content string, w int) Line {
	inner := w - 2*frameMargin
	if inner < 1 {
		inner = 1
	}
	return Line{Text: d.fit(d.gap(frameMargin)+d.fit(content, inner)+d.gap(frameMargin), w)}
}

// countsFor picks the widest counts rendering that fits maxW: symbol and
// number first, words only when they fit.
func (d drawer) countsFor(list []model.Agent, o Options, maxW int) (string, bool) {
	if words := d.countsLine(list, o, true); ansi.StringWidth(words) <= maxW {
		return words, true
	}
	if symbols := d.countsLine(list, o, false); ansi.StringWidth(symbols) <= maxW {
		return symbols, true
	}
	return "", false
}

// headerLines draws the brand, session and counts, then the rule under them.
// Counts share the title row when they fit; otherwise they get their own row
// with the same single-column margin.
func headerLines(w int, list []model.Agent, o Options, innerH int, d drawer) []Line {
	title := d.s(d.p.Purple, true, "agents") + d.s(d.p.Dim, false, " · ") + d.s(d.p.FG, false, "session: "+sessionName(o))
	iw := w - 2*frameMargin
	out := []Line{}
	room := iw - ansi.StringWidth(title) - 1
	if innerH < 6 {
		line := title
		if extra, ok := d.countsFor(list, o, room); ok {
			line += d.gap(iw-ansi.StringWidth(title)-ansi.StringWidth(extra)) + extra
		}
		out = append(out, chromeRow(d, line, w))
		return out
	}
	if extra, ok := d.countsFor(list, o, room); ok {
		out = append(out, chromeRow(d, title+d.gap(iw-ansi.StringWidth(title)-ansi.StringWidth(extra))+extra, w))
	} else {
		out = append(out, chromeRow(d, title, w))
		if extra, ok := d.countsFor(list, o, iw); ok {
			out = append(out, chromeRow(d, extra, w))
		}
	}
	out = append(out, chromeRow(d, d.rule(iw), w))
	return out
}

type hint struct {
	keys, label string
}

// hintLine keeps the essential keys, q last, and never truncates a key.
func (d drawer) hintLine(hints []hint, w int) string {
	width := func(h hint) int {
		n := ansi.StringWidth(h.keys)
		if h.label != "" {
			n += 1 + ansi.StringWidth(h.label)
		}
		return n
	}
	draw := func(h hint) string {
		s := d.s(d.p.Blue, false, h.keys)
		if h.label != "" {
			s += d.s(d.p.Dim, false, " "+h.label)
		}
		return s
	}
	if len(hints) == 0 {
		return d.fit("", w)
	}
	last := hints[len(hints)-1]
	remaining := w - width(last) - 1
	var parts []string
	for _, h := range hints[:len(hints)-1] {
		cost := width(h) + 2
		if cost > remaining {
			continue
		}
		parts = append(parts, draw(h))
		remaining -= cost
	}
	parts = append(parts, draw(last))
	return strings.Join(parts, d.gap(2))
}

func footerHints(width int, dev bool) []hint {
	// The longer hint fits from 80 columns; narrower panes keep the short one.
	jump := hint{"enter", "jump"}
	if width >= 80 {
		jump = hint{"dbl-click or enter", "jump"}
	}
	switch ClassOf(width) {
	case XS:
		return []hint{jump, {"j/k", ""}, {"/", ""}, {"q", ""}}
	case S:
		return []hint{jump, {"j/k", ""}, {"/", "filter"}, {"q", "quit"}}
	default:
		hints := []hint{jump, {"j/k", "move"}, {"a", "scope"}, {"f", "state"}, {"/", "filter"}}
		if dev {
			hints = append(hints, hint{"D", "debug"})
		}
		return append(hints, hint{"q", "quit"})
	}
}

// minScopeGap keeps the scope note from reading as part of the last key hint.
const minScopeGap = 3

// footerLines draws the rule and the pinned hint row.
func footerLines(w int, o Options, d drawer) []Line {
	cls := ClassOf(o.Width)
	iw := w - 2*frameMargin
	line := d.hintLine(footerHints(o.Width, o.Dev), iw)
	if cls != XS && cls != S {
		scope := "scope: this session"
		if o.Scope == model.ScopeAll {
			scope = "scope: all sessions"
		}
		right := d.s(d.p.Dim, false, scope)
		leftW, rightW := ansi.StringWidth(line), ansi.StringWidth(right)
		if leftW+rightW+minScopeGap <= iw {
			line = line + d.gap(iw-leftW-rightW) + right
		}
	}
	return []Line{
		chromeRow(d, d.rule(iw), w),
		chromeRow(d, line, w),
	}
}

// statusLines draws the notice, open filter and active state above the footer.
func statusLines(w int, o Options, d drawer) []Line {
	var out []Line
	if o.Notice != "" {
		out = append(out, Line{Text: d.fit(d.s(d.p.Orange, false, " "+model.Sanitize(o.Notice)), w)})
	}
	var parts []string
	if o.Query != "" {
		q := "/ " + model.Sanitize(o.Query)
		if o.Filtering {
			q += "▏"
		}
		parts = append(parts, d.s(d.p.Blue, false, " "+q))
	}
	if o.StateOn {
		parts = append(parts, d.s(d.p.Dim, false, "state: "+o.StateFilter.String()))
	}
	if len(parts) > 0 {
		out = append(out, Line{Text: d.fit(strings.Join(parts, d.gap(2)), w)})
	}
	return out
}

// bannerLines keeps a connection failure above the body where it cannot be missed.
func bannerLines(w int, o Options, d drawer) []Line {
	if o.Unreachable == "" {
		return nil
	}
	return []Line{{Text: d.fit(d.s(d.p.Red, true, " "+model.Sanitize(o.Unreachable)+" "), w)}}
}

// renderFrame draws the outer card, header, status, body and pinned footer.
func renderFrame(agents []model.Agent, o Options, body func(*frameCtx) []Line) Frame {
	W, H := o.Width, o.Height
	if W <= 0 || H <= 0 {
		return Frame{}
	}
	d := newDrawer(o)
	if W < 10 || H < 6 {
		return blankFrame(W, H, d)
	}
	list := Visible(agents, o)
	if o.Selected < 0 {
		o.Selected = 0
	}
	if o.Selected >= len(list) {
		o.Selected = max(0, len(list)-1)
	}
	innerW, innerH := W-2, H-2

	header := headerLines(innerW, list, o, innerH, d)
	footer := footerLines(innerW, o, d)
	status := statusLines(innerW, o, d)
	banner := bannerLines(innerW, o, d)
	spacer := 0
	if innerH >= 14 {
		spacer = 1
	}
	bodyH := innerH - len(header) - len(banner) - spacer - len(status) - len(footer)
	if bodyH < 1 {
		spacer = 0
		bodyH = innerH - len(header) - len(banner) - len(status) - len(footer)
	}
	if bodyH < 1 {
		status = nil
		bodyH = innerH - len(header) - len(banner) - len(footer)
	}
	if bodyH < 1 {
		banner = nil
		bodyH = innerH - len(header) - len(footer)
	}
	if bodyH < 1 {
		return blankFrame(W, H, d)
	}

	c := &frameCtx{o: o, d: d, w: innerW, h: bodyH, list: list, sel: o.Selected}
	var bodyLines []Line
	switch {
	case o.Dev && o.Debug:
		bodyLines = debugBody(c)
	case len(list) == 0:
		bodyLines = emptyBody(c)
	default:
		bodyLines = body(c)
	}
	for len(bodyLines) < bodyH {
		bodyLines = append(bodyLines, Line{Text: d.fit("", innerW)})
	}
	bodyLines = bodyLines[:bodyH]

	inner := make([]Line, 0, innerH)
	inner = append(inner, header...)
	inner = append(inner, banner...)
	if spacer == 1 {
		inner = append(inner, Line{Text: d.fit("", innerW)})
	}
	inner = append(inner, bodyLines...)
	inner = append(inner, status...)
	inner = append(inner, footer...)
	for len(inner) < innerH {
		inner = append(inner, Line{Text: d.fit("", innerW)})
	}
	inner = inner[:innerH]

	return Frame{Lines: outerFrame(inner, W, H, d), Offset: c.o.Scroll}
}

// outerFrame wraps the inner region in the accent card with the app name.
func outerFrame(inner []Line, W, H int, d drawer) []Line {
	title := d.s(d.p.Purple, true, "agent-status")
	prefix := d.s(d.p.Purple, false, "╭─ ") + title + d.s(d.p.Purple, false, " ")
	fill := W - ansi.StringWidth(prefix) - 1
	if fill < 0 {
		fill = 0
	}
	top := d.fit(prefix+d.s(d.p.Purple, false, strings.Repeat("─", fill))+"╮", W)
	out := make([]Line, 0, H)
	out = append(out, Line{Text: top})
	for _, l := range inner {
		text := d.fit(l.Text, W-2)
		hits := make([]Hit, 0, len(l.Hits))
		for _, h := range l.Hits {
			x0, x1 := h.X0+1, h.X1+1
			x0 = min(max(x0, 1), W-1)
			x1 = min(max(x1, 1), W-1)
			if x1 > x0 {
				hits = append(hits, Hit{Agent: h.Agent, X0: x0, X1: x1})
			}
		}
		out = append(out, Line{Text: d.s(d.p.Purple, false, "│") + text + d.s(d.p.Purple, false, "│"), Hits: hits})
	}
	out = append(out, Line{Text: d.fit(d.s(d.p.Purple, false, "╰"+strings.Repeat("─", W-2)+"╯"), W)})
	for len(out) < H {
		out = append(out, Line{Text: d.fit("", W)})
	}
	return out[:H]
}
