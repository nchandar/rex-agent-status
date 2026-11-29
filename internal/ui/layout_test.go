package ui

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/theme"
)

func manyAgents(n int) []model.Agent {
	base := fixtureAgents()
	states := []model.State{model.Blocked, model.Error, model.Done, model.Working, model.Idle}
	out := make([]model.Agent, 0, n)
	for i := 0; i < n; i++ {
		a := base[i%len(base)]
		a.ID = fmt.Sprintf("agent-%02d", i)
		a.State = states[i%len(states)]
		a.Tab = fmt.Sprintf("task %02d", i)
		a.Age = time.Duration(i+1) * time.Minute
		out = append(out, a)
	}
	return out
}

type frameCase struct {
	w, h    int
	count   int
	layout  LayoutMode
	outline Outline
	sel     int
	scroll  int
}

// TestCardRowCountMatchesRender keeps the planning height and the drawn card
// in step: listColumn windows with the count, so a mismatch would clip a card.
func TestCardRowCountMatchesRender(t *testing.T) {
	titled := fixtureAgents()[0]
	titled.WindowLabel = "Window 6cf52bdf"
	titled.Tab = "Window 6cf52bdf"
	titled.Title = "Herder plugin research"
	quiet := titled
	quiet.Doing = ""
	for _, a := range []model.Agent{fixtureAgents()[0], titled, quiet} {
		for _, w := range []int{1, 3, 4, 8, 12, 16, 20, 40, 80} {
			for _, mini := range []bool{false, true} {
				for _, compact := range []bool{false, true} {
					if mini && compact {
						continue
					}
					for _, expand := range []bool{false, true} {
						got := len(cardLines(w, a, false, expand, compact, mini, Options{Palette: theme.Mocha}))
						if want := cardRowCount(a, w, expand, compact, mini); got != want {
							t.Fatalf("w=%d expand=%v compact=%v mini=%v: cardLines drew %d rows, cardRowCount plans %d", w, expand, compact, mini, got, want)
						}
					}
				}
			}
		}
	}
}

func TestFrameMatrix(t *testing.T) {
	sizes := [][2]int{{28, 10}, {34, 24}, {34, 34}, {44, 60}, {48, 36}, {59, 30}, {80, 24}, {100, 30}, {110, 64}, {120, 40}, {140, 42}, {160, 50}, {200, 60}}
	counts := []int{0, 1, 3, 6, 12}
	layouts := []LayoutMode{LayoutAuto, LayoutSide, LayoutStack, LayoutBoard}
	for _, size := range sizes {
		for _, count := range counts {
			for _, layout := range layouts {
				for _, outline := range []Outline{OutlineNeutral, OutlineState} {
					sels := []int{0}
					if count > 1 {
						sels = append(sels, count-1)
					}
					for _, sel := range sels {
						for _, scroll := range []int{0, 7, 999} {
							c := frameCase{size[0], size[1], count, layout, outline, sel, scroll}
							t.Run(fmt.Sprintf("%dx%d/%d/%d/%d/%d/%d", c.w, c.h, c.count, c.layout, c.outline, c.sel, c.scroll), func(t *testing.T) {
								t.Parallel()
								checkFrame(t, c, manyAgents(c.count))
							})
						}
					}
				}
			}
		}
	}
}

func checkFrame(t *testing.T, c frameCase, agents []model.Agent) {
	t.Helper()
	o := Options{
		Width: c.w, Height: c.h, Scope: model.ScopeAll,
		CurrentSession: "s-dev", CurrentSessionLabel: "dev-kit",
		Palette: theme.Mocha, Layout: c.layout, Outline: c.outline,
		Selected: c.sel, Scroll: c.scroll, Spinner: 3,
	}
	f := Render(agents, o)
	if len(f.Lines) != c.h {
		t.Fatalf("%+v: %d lines, want %d", c, len(f.Lines), c.h)
	}
	header := 0
	for i, l := range f.Lines {
		if got := ansi.StringWidth(l.Text); got != c.w {
			t.Fatalf("%+v: line %d is %d cells, want %d: %q", c, i, got, c.w, ansi.Strip(l.Text))
		}
		header += strings.Count(ansi.Strip(l.Text), "╭─ agent-status")
	}
	if header != 1 {
		t.Fatalf("%+v: header drawn %d times", c, header)
	}
	bottom := ansi.Strip(f.Lines[c.h-1].Text)
	if !strings.Contains(bottom, "╰") || !strings.Contains(bottom, "╯") {
		t.Fatalf("%+v: last row is not the card bottom: %q", c, bottom)
	}
	rule := ansi.Strip(f.Lines[c.h-3].Text)
	if strings.Trim(rule, "│─ ") != "" {
		t.Fatalf("%+v: footer rule row is %q", c, rule)
	}
	footer := ansi.Strip(f.Lines[c.h-2].Text)
	if !strings.Contains(footer, "q") {
		t.Fatalf("%+v: footer row has no q hint: %q", c, footer)
	}
	if c.count == 0 {
		if c.h >= 16 && !strings.Contains(ansi.Strip(f.String()), "No agents in this session") {
			t.Fatalf("%+v: empty state missing", c)
		}
		return
	}
	sel := min(max(c.sel, 0), c.count-1)
	visible := false
	for _, l := range f.Lines {
		if lineHasAgent(l, sel) {
			visible = true
		}
	}
	if !visible {
		t.Fatalf("%+v: selected agent %d is off-screen", c, sel)
	}
}

func TestFooterRuleAndPinnedRow(t *testing.T) {
	for _, size := range [][2]int{{28, 10}, {64, 24}, {140, 42}} {
		o := Options{Width: size[0], Height: size[1], Scope: model.ScopeAll, Palette: theme.Mocha}
		f := Render(manyAgents(6), o)
		if !strings.Contains(ansi.Strip(f.Lines[size[1]-2].Text), "q") {
			t.Fatalf("%dx%d: footer is not on row Height-2", size[0], size[1])
		}
		if !strings.Contains(ansi.Strip(f.Lines[size[1]-3].Text), "─") {
			t.Fatalf("%dx%d: no rule above the footer", size[0], size[1])
		}
	}
}

func TestNothingDrawnWithoutSize(t *testing.T) {
	if f := Render(fixtureAgents(), Options{Palette: theme.Mocha}); len(f.Lines) != 0 {
		t.Fatalf("zero-size render drew %d lines", len(f.Lines))
	}
}

func TestAutoRule(t *testing.T) {
	cases := []struct {
		o    Options
		n    int
		want string
	}{
		{Options{Width: 80, Height: 24}, 12, "stack"},
		{Options{Width: 100, Height: 30}, 3, "side"},
		{Options{Width: 120, Height: 40}, 6, "stack"},
		{Options{Width: 120, Height: 40}, 12, "board"},
		{Options{Width: 100, Height: 30, Layout: LayoutBoard}, 3, "board"},
		{Options{Width: 100, Height: 30, Layout: LayoutStack}, 3, "stack"},
		{Options{Width: 100, Height: 30, Layout: LayoutSide}, 3, "side"},
		{Options{Width: 140, Height: 42, Layout: LayoutSide}, 12, "side"},
	}
	for _, c := range cases {
		if got := LayoutFor(c.o, c.n).Name(); got != c.want {
			t.Fatalf("%dx%d count %d layout %v: got %s, want %s", c.o.Width, c.o.Height, c.n, c.o.Layout, got, c.want)
		}
	}
}

func TestGroupHeadingsOnlyWhenBusy(t *testing.T) {
	six := Options{Width: 80, Height: 70, Scope: model.ScopeAll, Palette: theme.Mocha}
	text := ansi.Strip(Render(manyAgents(6), six).String())
	for _, want := range []string{"NEEDS YOU", "DONE", "WORKING", "IDLE"} {
		if !strings.Contains(text, want) {
			t.Fatalf("6 agents missing group %q: %q", want, text)
		}
	}
	three := six
	text = ansi.Strip(Render(manyAgents(3), three).String())
	if strings.Contains(text, "NEEDS YOU") {
		t.Fatalf("3 agents drew group headings: %q", text)
	}
}

func TestScrollKeepsSelectionAndShowsIndicators(t *testing.T) {
	o := Options{Width: 34, Height: 24, Scope: model.ScopeAll, Palette: theme.Mocha, Selected: 11, Scroll: 999}
	f := Render(manyAgents(12), o)
	if !strings.Contains(ansi.Strip(f.String()), "more") {
		t.Fatalf("scrolled list has no indicator: %q", ansi.Strip(f.String()))
	}
	visible := false
	for _, l := range f.Lines {
		if lineHasAgent(l, 11) {
			visible = true
		}
	}
	if !visible {
		t.Fatal("scrolled list hid the selected agent")
	}
}

func TestBoardClickUsesXRanges(t *testing.T) {
	o := Options{Width: 140, Height: 42, Scope: model.ScopeAll, Palette: theme.Mocha, Layout: LayoutBoard, Selected: 0}
	f := Render(manyAgents(12), o)
	rowY, second := -1, (Hit{})
	for i, l := range f.Lines {
		if len(l.Hits) >= 2 {
			rowY, second = i, l.Hits[1]
			break
		}
	}
	if rowY < 0 {
		t.Fatal("board has no row with two agent ranges")
	}
	m := NewLive(Config{Agents: manyAgents(12), CurrentSession: "s-dev", Scope: model.ScopeAll, Palette: theme.Mocha})
	m.SetChrome(LayoutBoard, OutlineNeutral, SurfaceTransparent)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 140, Height: 42})
	m = next.(Model)
	x := second.X0 + 1
	if x >= second.X1 {
		t.Fatalf("bad hit range %+v", second)
	}
	var cmd tea.Cmd
	m, cmd = doubleClickAt(m, x, rowY, tea.MouseLeft)
	if cmd == nil {
		t.Fatal("double click emitted no jump")
	}
	jumped, ok := cmd().(JumpMsg)
	if !ok || jumped.Agent.ID != Visible(m.agents, m.options())[second.Agent].ID {
		t.Fatalf("click on x=%d jumped to %#v, want agent %d", x, cmd(), second.Agent)
	}
	if m.sel != second.Agent {
		t.Fatalf("click on x=%d selected %d, want %d", x, m.sel, second.Agent)
	}
	prev := m.sel
	gapX := second.X0 - 1
	m, cmd = clickAt(m, gapX, rowY, tea.MouseLeft)
	if cmd != nil {
		t.Fatalf("click in the column gap jumped")
	}
	if m.sel != prev {
		t.Fatalf("click in the column gap moved the selection to %d", m.sel)
	}
}

func TestViewDrawsNothingBeforeFirstSize(t *testing.T) {
	m := New(fixtureAgents(), "s-dev", theme.Mocha)
	if got := m.View().Content; got != "" {
		t.Fatalf("unsized model drew %q", got)
	}
	if len(m.frame.Lines) != 0 {
		t.Fatalf("unsized model built %d frame lines", len(m.frame.Lines))
	}
	m = press(m, 'j', "j")
	if got := m.View().Content; got != "" {
		t.Fatalf("unsized model drew after a key: %q", got)
	}
	next, _ := m.Update(tea.WindowSizeMsg{Width: 64, Height: 24})
	m = next.(Model)
	if len(m.frame.Lines) != 24 {
		t.Fatalf("first size produced %d lines, want 24", len(m.frame.Lines))
	}
}

func TestRapidResizeLeavesNoStaleLine(t *testing.T) {
	m := New(manyAgents(12), "s-dev", theme.Mocha)
	if got := m.View().Content; got != "" {
		t.Fatalf("model drew before the first size: %q", got)
	}
	sizes := [][2]int{{34, 24}, {140, 42}, {80, 24}, {120, 40}, {28, 10}, {160, 50}, {48, 36}, {100, 30}, {34, 34}}
	previous := ""
	for _, s := range sizes {
		next, _ := m.Update(tea.WindowSizeMsg{Width: s[0], Height: s[1]})
		m = next.(Model)
		if len(m.frame.Lines) != s[1] {
			t.Fatalf("%dx%d frame has %d lines", s[0], s[1], len(m.frame.Lines))
		}
		for i, l := range m.frame.Lines {
			if got := ansi.StringWidth(l.Text); got != s[0] {
				t.Fatalf("%dx%d line %d is %d cells: %q", s[0], s[1], i, got, ansi.Strip(l.Text))
			}
		}
		// A full rebuild equals a fresh render at this size; any row kept from
		// the previous frame would survive here.
		if got, want := m.frame.String(), Render(m.agents, m.options()).String(); got != want {
			t.Fatalf("%dx%d frame differs from a fresh render", s[0], s[1])
		}
		if n := strings.Count(ansi.Strip(m.View().Content), "╭─ agent-status"); n != 1 {
			t.Fatalf("%dx%d view drew %d headers", s[0], s[1], n)
		}
		for _, line := range strings.Split(previous, "\n") {
			if line != "" && ansi.StringWidth(line) != s[0] && strings.Contains(m.View().Content, line) {
				t.Fatalf("%dx%d kept a line from the previous frame: %q", s[0], s[1], ansi.Strip(line))
			}
		}
		previous = m.View().Content
	}
}

func TestWheelAndPageKeysMoveScroll(t *testing.T) {
	m := New(manyAgents(12), "s-dev", theme.Mocha)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 60, Height: 24})
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnd})
	m = next.(Model)
	before := m.frame.Offset
	next, _ = m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	m = next.(Model)
	if m.frame.Offset > before {
		t.Fatalf("wheel up moved the offset down: %d -> %d", before, m.frame.Offset)
	}
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyHome})
	m = next.(Model)
	if m.sel != 0 {
		t.Fatalf("home left sel=%d", m.sel)
	}
	visible := false
	for _, l := range m.frame.Lines {
		if lineHasAgent(l, 0) {
			visible = true
		}
	}
	if !visible {
		t.Fatal("home scrolled the selected agent off-screen")
	}
	_, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyPgDown})
}

func TestSurfaceIsTransparentByDefault(t *testing.T) {
	const mochaBase = "48;2;30;30;46"
	o := Options{Width: 80, Height: 24, Scope: model.ScopeAll, Palette: theme.Mocha}
	if raw := Render(manyAgents(3), o).String(); strings.Contains(raw, mochaBase) {
		t.Fatal("transparent surface painted the base background")
	}
	o.Surface = SurfaceSolid
	f := Render(manyAgents(3), o)
	for i, l := range f.Lines {
		if ansi.StringWidth(l.Text) != 80 {
			t.Fatalf("solid line %d is %d cells", i, ansi.StringWidth(l.Text))
		}
		if !strings.Contains(l.Text, mochaBase) {
			t.Fatalf("solid line %d leaves cells unpainted: %q", i, ansi.Strip(l.Text))
		}
	}
}

func TestOutlineNeutralVersusState(t *testing.T) {
	agents := manyAgents(2)
	base := Options{Width: 100, Height: 30, Scope: model.ScopeAll, Palette: theme.Mocha, Selected: 1}
	if got := cardEdge(agents[0], false, base); got != theme.Mocha.Line {
		t.Fatalf("neutral outline is %v, want the rule colour %v", got, theme.Mocha.Line)
	}
	stateOpt := base
	stateOpt.Outline = OutlineState
	if got := cardEdge(agents[0], false, stateOpt); got != theme.Mocha.Red {
		t.Fatalf("state outline is %v, want the state colour %v", got, theme.Mocha.Red)
	}
	sel := base
	if got := cardEdge(agents[0], true, sel); got != theme.Mocha.Purple {
		t.Fatalf("selected neutral card is %v, want the accent", got)
	}
	if got := cardEdge(agents[0], true, stateOpt); got != theme.Mocha.Red {
		t.Fatalf("selected state card is %v, want the state colour", got)
	}
}

func TestEmptyStateExplainsHowToStart(t *testing.T) {
	o := Options{Width: 80, Height: 24, Scope: model.ScopeAll, Palette: theme.Mocha}
	text := ansi.Strip(Render(nil, o).String())
	for _, want := range []string{"No agents in this session", "Start claude"} {
		if !strings.Contains(text, want) {
			t.Fatalf("empty state missing %q: %q", want, text)
		}
	}
}

func TestFuzzSizesStayExact(t *testing.T) {
	t.Parallel()
	// Four independent chunks so the race detector can use all cores.
	for chunk := 0; chunk < 4; chunk++ {
		t.Run(fmt.Sprintf("chunk%d", chunk), func(t *testing.T) {
			t.Parallel()
			r := rand.New(rand.NewSource(int64(7 + chunk)))
			for i := 0; i < 125; i++ {
				w := r.Intn(300) + 1
				h := r.Intn(100) + 1
				count := r.Intn(13)
				o := Options{Width: w, Height: h, Scope: model.ScopeAll, Palette: theme.Mocha, Selected: r.Intn(12), Scroll: r.Intn(100), Spinner: r.Intn(10)}
				o.Layout = LayoutMode(r.Intn(4))
				o.Outline = Outline(r.Intn(2))
				o.Surface = Surface(r.Intn(2))
				f := Render(manyAgents(count), o)
				if len(f.Lines) != h {
					t.Fatalf("%dx%d count %d: %d lines", w, h, count, len(f.Lines))
				}
				for j, l := range f.Lines {
					if got := ansi.StringWidth(l.Text); got != w {
						t.Fatalf("%dx%d line %d is %d cells", w, h, j, got)
					}
				}
			}
		})
	}
}

func FuzzRender(f *testing.F) {
	f.Add(80, 24, 3, 0, 0)
	f.Add(28, 10, 12, 3, 1)
	f.Add(140, 42, 6, 2, 0)
	f.Fuzz(func(t *testing.T, w, h, count, layout, outline int) {
		w = ((w % 300) + 300) % 300
		h = ((h % 120) + 120) % 120
		count = ((count % 13) + 13) % 13
		o := Options{Width: w, Height: h, Scope: model.ScopeAll, Palette: theme.Mocha, Selected: count / 2, Scroll: 3, Spinner: 1}
		o.Layout = LayoutMode(((layout % 4) + 4) % 4)
		o.Outline = Outline(((outline % 2) + 2) % 2)
		fr := Render(manyAgents(count), o)
		if w <= 0 || h <= 0 {
			if len(fr.Lines) != 0 {
				t.Fatalf("zero size drew %d lines", len(fr.Lines))
			}
			return
		}
		if len(fr.Lines) != h {
			t.Fatalf("%dx%d count %d: %d lines", w, h, count, len(fr.Lines))
		}
		for i, l := range fr.Lines {
			if got := ansi.StringWidth(l.Text); got != w {
				t.Fatalf("%dx%d line %d is %d cells", w, h, i, got)
			}
		}
	})
}

func modelFor(t *testing.T, layout LayoutMode, w, h, count int) Model {
	t.Helper()
	m := NewLive(Config{Agents: manyAgents(count), CurrentSession: "s-dev", Scope: model.ScopeAll, Palette: theme.Mocha})
	m.SetChrome(layout, OutlineNeutral, SurfaceTransparent)
	next, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return next.(Model)
}

// TestClickJumpsInEveryLayout covers R17: two clicks on one card jump, and the
// x-range decides which card on a multi-agent row.
func TestClickJumpsInEveryLayout(t *testing.T) {
	cases := []struct {
		name   string
		layout LayoutMode
		w, h   int
	}{
		{"cards", LayoutStack, 34, 34},
		{"medium", LayoutStack, 80, 24},
		{"stacked", LayoutStack, 110, 64},
		{"side", LayoutSide, 100, 30},
		{"board", LayoutBoard, 140, 42},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			m := modelFor(t, c.layout, c.w, c.h, 6)
			// Click the middle of the card, not its top edge: selecting it
			// expands the card and can shift the rows around it between clicks.
			type point struct{ x, y int }
			var pts []point
			agent := -1
			for i, l := range m.frame.Lines {
				for _, hit := range l.Hits {
					if hit.Agent == m.sel {
						continue
					}
					if agent < 0 {
						agent = hit.Agent
					}
					if hit.Agent == agent {
						pts = append(pts, point{hit.X0, i})
						break
					}
				}
			}
			if len(pts) == 0 {
				t.Fatal("no non-selected card to click")
			}
			at := pts[len(pts)/2]
			x, y := at.x, at.y
			next, cmd := doubleClickAt(m, x, y, tea.MouseLeft)
			m = next
			if cmd == nil {
				t.Fatal("double click emitted no jump")
			}
			jumped, ok := cmd().(JumpMsg)
			want := Visible(m.agents, m.options())[agent].ID
			if !ok || jumped.Agent.ID != want {
				t.Fatalf("click jumped to %#v, want %s", cmd(), want)
			}
			if m.sel != agent {
				t.Fatalf("click selected %d, want %d", m.sel, agent)
			}

			before := m.sel
			m, cmd = clickAt(m, 2, 1, tea.MouseLeft)
			if cmd != nil || m.sel != before {
				t.Fatalf("click on the header jumped or moved the selection")
			}
			_, cmd = m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
			if cmd != nil {
				t.Fatal("wheel emitted a jump")
			}
		})
	}
}

func TestWheelNeverJumps(t *testing.T) {
	m := modelFor(t, LayoutStack, 34, 24, 12)
	_, cmd := m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	if cmd != nil {
		t.Fatal("wheel down jumped")
	}
	_, cmd = m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	if cmd != nil {
		t.Fatal("wheel up jumped")
	}
}

func TestSetActivityFeedsTheCard(t *testing.T) {
	m := modelFor(t, LayoutStack, 110, 64, 6)
	m.SetActivity([]model.Activity{{
		AgentID: "agent-01", Tab: "finished-task", Harness: "pi",
		From: model.Working, To: model.Done,
		Time: time.Date(2026, 11, 29, 23, 41, 0, 0, time.UTC),
	}})
	text := ansi.Strip(m.View().Content)
	for _, want := range []string{"23:41", "finished-task", "done"} {
		if !strings.Contains(text, want) {
			t.Fatalf("activity card missing %q: %q", want, text)
		}
	}
}

func TestWheelScrollsEvenWhenTheSelectionIsAtTheTop(t *testing.T) {
	m := modelFor(t, LayoutAuto, 80, 24, 3)
	before := m.frame.Offset
	next, cmd := m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
	m = next.(Model)
	if cmd != nil {
		t.Fatal("wheel jumped")
	}
	if m.frame.Offset <= before {
		t.Fatalf("wheel did not scroll: offset %d -> %d", before, m.frame.Offset)
	}
	if !strings.Contains(ansi.Strip(m.View().Content), "task 00") {
		t.Fatal("wheel scrolled the selected card out of view")
	}
	next, _ = m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	m = next.(Model)
	if m.frame.Offset != 0 {
		t.Fatalf("wheel up did not return to the top: %d", m.frame.Offset)
	}
}

// The scroll offset is an internal number; drawing it as "scroll 3" confused users.
func TestWheelScrollDrawsNoOffsetLabel(t *testing.T) {
	m := New(manyAgents(12), "s-dev", theme.Mocha)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 60, Height: 24})
	m = next.(Model)
	for range 3 {
		next, _ = m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelDown})
		m = next.(Model)
	}
	if !m.partial {
		t.Fatal("wheel did not leave the viewport partial; the test no longer covers the old label")
	}
	if got := ansi.Strip(m.View().Content); strings.Contains(got, "scroll ") {
		t.Fatalf("view draws a scroll offset label:\n%s", got)
	}
}

// A tall medium-width pane has room under the list; it must show activity and
// the summary instead of leaving the rest of the pane empty.
func TestTallMediumPaneShowsActivityAndSummary(t *testing.T) {
	for _, w := range []int{60, 82, 99} {
		m := modelFor(t, LayoutAuto, w, 60, 4)
		text := ansi.Strip(m.View().Content)
		for _, want := range []string{"activity", "summary"} {
			if !strings.Contains(text, want) {
				t.Errorf("width %d: tall pane missing %q box", w, want)
			}
		}
	}
}

// A short medium pane has no room for extras; the selected card keeps expanding inline.
func TestShortMediumPaneStillExpandsSelectedCard(t *testing.T) {
	m := modelFor(t, LayoutStack, 80, 24, 3)
	text := ansi.Strip(m.View().Content)
	if !strings.Contains(text, "tokens") || strings.Contains(text, "summary") {
		t.Fatalf("short medium pane should expand the card and skip extras: %q", text)
	}
}
