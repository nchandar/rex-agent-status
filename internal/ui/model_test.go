package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/theme"
	"github.com/nchandar/rex-agent-status/internal/ui/components"
)

func newTestModel(t *testing.T, agents []model.Agent, width int) Model {
	t.Helper()
	m := New(agents, "s-dev", theme.Mocha)
	next, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 24})
	return next.(Model)
}

func press(m Model, code rune, text string) Model {
	next, _ := m.Update(tea.KeyPressMsg{Code: code, Text: text})
	return next.(Model)
}

// clickAt sends one full click. A click lands on the release so a drag can be
// told apart from a click.
func clickAt(m Model, x, y int, button tea.MouseButton) (Model, tea.Cmd) {
	next, _ := m.Update(tea.MouseClickMsg{X: x, Y: y, Button: button})
	next, cmd := next.(Model).Update(tea.MouseReleaseMsg{X: x, Y: y, Button: button})
	return next.(Model), cmd
}

// doubleClickAt sends two full clicks, the gesture that jumps.
func doubleClickAt(m Model, x, y int, button tea.MouseButton) (Model, tea.Cmd) {
	next, _ := clickAt(m, x, y, button)
	return clickAt(next, x, y, button)
}

func TestNavigationKeys(t *testing.T) {
	m := newTestModel(t, fixtureAgents(), 64)
	m = press(m, 'a', "a")
	if _, ok := m.Selected(); !ok || m.sel != 0 {
		t.Fatalf("initial selection is %d", m.sel)
	}
	for want, key := range []struct {
		code rune
		text string
	}{{'j', "j"}, {tea.KeyDown, ""}, {'j', "j"}} {
		m = press(m, key.code, key.text)
		if m.sel != want+1 {
			t.Fatalf("after %v selection is %d, want %d", key.code, m.sel, want+1)
		}
	}
	m = press(m, 'k', "k")
	if m.sel != 2 {
		t.Fatalf("k did not move up: %d", m.sel)
	}
	m = press(m, tea.KeyUp, "")
	if m.sel != 1 {
		t.Fatalf("up did not move up: %d", m.sel)
	}
	m = press(m, tea.KeyUp, "")
	m = press(m, tea.KeyUp, "")
	if m.sel != 0 {
		t.Fatalf("selection escaped the top: %d", m.sel)
	}
	for i := 0; i < 10; i++ {
		m = press(m, 'j', "j")
	}
	if m.sel != 5 {
		t.Fatalf("selection escaped the bottom: %d", m.sel)
	}
	sel, ok := m.Selected()
	if !ok || sel.Tab != "try layout" {
		t.Fatalf("selected the wrong agent: %+v", sel)
	}
}

func TestScopeToggle(t *testing.T) {
	m := newTestModel(t, fixtureAgents(), 64)
	m = press(m, 'j', "j")
	m = press(m, 'j', "j")
	if got, _ := m.Selected(); got.ID != "01a2243c-75bd" {
		t.Fatalf("third session row is %q", got.ID)
	}
	m = press(m, 'a', "a")
	if m.scope != model.ScopeAll {
		t.Fatal("a did not switch to all sessions")
	}
	if n := len(Visible(m.agents, m.options())); n != 6 {
		t.Fatalf("all scope shows %d agents", n)
	}
	if got, _ := m.Selected(); got.ID != "01a2243c-75bd" {
		t.Fatalf("scope toggle moved the selection to %q", got.ID)
	}
	m = press(m, 'j', "j")
	m = press(m, 'a', "a")
	if m.scope != model.ScopeSession {
		t.Fatal("a did not switch back to this session")
	}
	if m.sel != 2 {
		t.Fatalf("selection did not fall to the nearest row 2: %d", m.sel)
	}
}

func TestUnknownSessionShowsAll(t *testing.T) {
	m := NewLive(Config{Agents: fixtureAgents(), Palette: theme.Mocha, Scope: model.ScopeSession})
	if n := len(Visible(m.agents, m.options())); n != 6 {
		t.Fatalf("unknown session shows %d agents, want all 6", n)
	}
	m = press(m, 'a', "a")
	if m.scope != model.ScopeAll {
		t.Fatal("a dropped out of all sessions without a current session")
	}
}

func TestWindowSizeDrivesLayout(t *testing.T) {
	m := newTestModel(t, fixtureAgents(), 34)
	for _, l := range strings.Split(ansi.Strip(m.View().Content), "\n") {
		if ansi.StringWidth(l) != 34 {
			t.Fatalf("34 column view has a %d cell line: %q", ansi.StringWidth(l), l)
		}
	}
	if strings.Contains(ansi.Strip(m.View().Content), "HISTORY") {
		t.Fatal("narrow view drew the detail card")
	}
	m = newTestModel(t, m.agents, 132)
	for _, l := range strings.Split(ansi.Strip(m.View().Content), "\n") {
		if ansi.StringWidth(l) != 132 {
			t.Fatalf("132 column view has a %d cell line: %q", ansi.StringWidth(l), l)
		}
	}
	if !strings.Contains(ansi.Strip(m.View().Content), "HISTORY") {
		t.Fatal("wide view has no detail card")
	}
}

func TestMouseClickSelectsRow(t *testing.T) {
	m := newTestModel(t, fixtureAgents(), 64)
	y := -1
	for i, l := range m.frame.Lines {
		if lineHasAgent(l, 1) && strings.Contains(ansi.Strip(l.Text), "spawn rex backend") {
			y = i
		}
	}
	if y < 0 {
		t.Fatal("could not find the codex row")
	}
	next, cmd := clickAt(m, 3, y, tea.MouseLeft)
	m = next
	if cmd != nil {
		t.Fatalf("single click jumped to %#v, want selection only", cmd())
	}
	if m.sel != 1 {
		t.Fatalf("click selected %d, want 1", m.sel)
	}
	next, cmd = clickAt(m, 3, y, tea.MouseLeft)
	m = next
	jumped, ok := cmd().(JumpMsg)
	if !ok || jumped.Agent.ID != "01a2247b-1c74" {
		t.Fatalf("double click jumped to %#v, want the codex block", cmd())
	}
	next, cmd = clickAt(m, 3, 0, tea.MouseLeft)
	m = next
	if cmd != nil {
		t.Fatal("click on the outer frame jumped")
	}
	if m.sel != 1 {
		t.Fatalf("click on the title moved the selection to %d", m.sel)
	}
	next, cmd = clickAt(m, 3, y, tea.MouseRight)
	m = next
	if cmd != nil {
		t.Fatal("right click jumped")
	}
	if m.sel != 1 {
		t.Fatalf("right click moved the selection to %d", m.sel)
	}
}

func TestTextFilter(t *testing.T) {
	m := newTestModel(t, fixtureAgents(), 64)
	m = press(m, '/', "/")
	if !m.filtering {
		t.Fatal("/ did not start the filter")
	}
	m = press(m, 'c', "c")
	m = press(m, 'o', "o")
	m = press(m, 'd', "d")
	m = press(m, 'e', "e")
	m = press(m, 'x', "x")
	if n := len(Visible(m.agents, m.options())); n != 1 {
		t.Fatalf("query codex shows %d agents, want 1", n)
	}
	if got, ok := m.Selected(); !ok || got.Harness != "codex" {
		t.Fatalf("filter selected %+v", got)
	}
	if !strings.Contains(ansi.Strip(m.View().Content), "/ codex") {
		t.Fatalf("footer does not show the query: %q", ansi.Strip(m.View().Content))
	}

	m = press(m, tea.KeyEnter, "")
	if m.filtering {
		t.Fatal("enter did not close the filter")
	}
	if n := len(Visible(m.agents, m.options())); n != 1 {
		t.Fatalf("filter was dropped on enter: %d agents", n)
	}
	m = press(m, '/', "/")
	m = press(m, tea.KeyEscape, "")
	if m.filtering || m.query != "" {
		t.Fatalf("esc left query %q filtering %v", m.query, m.filtering)
	}
}

func TestTextFilterMatchesTabAndDoing(t *testing.T) {
	o := opts(64)
	o.Query = "approval"
	got := Visible(fixtureAgents(), o)
	if len(got) != 1 || got[0].ID != "01a2248b-0507" {
		t.Fatalf("doing match returned %+v", got)
	}
	o.Query = "spawn rex"
	if got := Visible(fixtureAgents(), o); len(got) != 1 || got[0].Tab != "spawn rex backend" {
		t.Fatalf("tab match returned %+v", got)
	}
	o.Query = "CLAUDE"
	if got := Visible(fixtureAgents(), o); len(got) != 1 {
		t.Fatalf("case-insensitive harness match returned %d rows", len(got))
	}
}

func TestStateFilter(t *testing.T) {
	m := newTestModel(t, fixtureAgents(), 64)
	m = press(m, 'a', "a")
	m = press(m, 'f', "f")
	if !m.stateOn || m.stateFilter != model.Blocked {
		t.Fatalf("first f is %v/%v", m.stateOn, m.stateFilter)
	}
	if n := len(Visible(m.agents, m.options())); n != 1 {
		t.Fatalf("blocked filter shows %d agents", n)
	}
	if !strings.Contains(ansi.Strip(m.View().Content), "state: blocked") {
		t.Fatal("footer does not show the state filter")
	}
	for i := 0; i < 6; i++ {
		m = press(m, 'f', "f")
	}
	if m.stateOn {
		t.Fatal("f did not cycle back to every state")
	}
}

func TestEnterEmitsJump(t *testing.T) {
	m := newTestModel(t, fixtureAgents(), 64)
	m = press(m, 'j', "j")
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("enter returned no command")
	}
	msg, ok := cmd().(JumpMsg)
	if !ok {
		t.Fatalf("enter produced %T", cmd())
	}
	if msg.Agent.ID != "01a2247b-1c74" {
		t.Fatalf("jump target is %q", msg.Agent.ID)
	}
}

func TestDoubleClickJumps(t *testing.T) {
	m := newTestModel(t, fixtureAgents(), 64)
	y := rowY(t, m, "spawn rex backend")
	next, cmd := m.Update(tea.MouseClickMsg{X: 3, Y: y, Button: tea.MouseLeft})
	m = next.(Model)
	if cmd != nil {
		t.Fatal("press alone jumped before the release")
	}
	next, cmd = m.Update(tea.MouseReleaseMsg{X: 3, Y: y, Button: tea.MouseLeft})
	m = next.(Model)
	if cmd != nil {
		t.Fatalf("first click jumped: %#v", cmd())
	}
	// The second click within the window jumps on its release.
	next, cmd = m.Update(tea.MouseClickMsg{X: 3, Y: y, Button: tea.MouseLeft})
	m = next.(Model)
	if cmd != nil {
		t.Fatal("second press jumped before the release")
	}
	_, cmd = m.Update(tea.MouseReleaseMsg{X: 3, Y: y, Button: tea.MouseLeft})
	if cmd == nil {
		t.Fatal("second click returned no jump")
	}
	msg, ok := cmd().(JumpMsg)
	if !ok || msg.Agent.ID != "01a2247b-1c74" {
		t.Fatalf("double click produced %#v", cmd())
	}
}

// Rex consumes the press of the first click on an unfocused pane, so the pane
// sees motion and a release with no press. That release counts as the first
// click of the pair, and a normal click within the window jumps.
func TestMouseReleaseOnlyClicks(t *testing.T) {
	m := newTestModel(t, fixtureAgents(), 64)
	y := rowY(t, m, "spawn rex backend")
	next, cmd := m.Update(tea.MouseMotionMsg{X: 4, Y: y, Button: tea.MouseLeft})
	m = next.(Model)
	if cmd != nil {
		t.Fatal("motion without a press jumped")
	}
	next, cmd = m.Update(tea.MouseReleaseMsg{X: 5, Y: y, Button: tea.MouseLeft})
	m = next.(Model)
	if cmd != nil {
		t.Fatalf("release-only click jumped: %#v", cmd())
	}
	if m.sel != 1 {
		t.Fatalf("release-only click selected %d, want 1", m.sel)
	}
	m, cmd = clickAt(m, 5, y, tea.MouseLeft)
	if cmd == nil {
		t.Fatal("click after the release-only click returned no jump")
	}
}

func TestMouseDragDoesNotJump(t *testing.T) {
	m := newTestModel(t, fixtureAgents(), 64)
	y := rowY(t, m, "spawn rex backend")
	next, cmd := m.Update(tea.MouseClickMsg{X: 3, Y: y, Button: tea.MouseLeft})
	m = next.(Model)
	if cmd != nil {
		t.Fatal("press alone jumped")
	}
	next, cmd = m.Update(tea.MouseMotionMsg{X: 9, Y: y, Button: tea.MouseLeft})
	m = next.(Model)
	if cmd != nil {
		t.Fatal("motion jumped")
	}
	next, cmd = m.Update(tea.MouseReleaseMsg{X: 12, Y: y, Button: tea.MouseLeft})
	m = next.(Model)
	if cmd != nil {
		t.Fatalf("drag produced a jump: %#v", cmd())
	}
	// The next plain click only selects: the drag left no pending click.
	next, cmd = m.Update(tea.MouseClickMsg{X: 3, Y: y, Button: tea.MouseLeft})
	m = next.(Model)
	if cmd != nil {
		t.Fatal("press after a drag jumped")
	}
	_, cmd = m.Update(tea.MouseReleaseMsg{X: 3, Y: y, Button: tea.MouseLeft})
	if cmd != nil {
		t.Fatalf("click after a drag jumped: %#v", cmd())
	}
}

func TestRepeatedReleasesAlternate(t *testing.T) {
	m, _ := modelWithClock(t)
	y := rowY(t, m, "spawn rex backend")
	next, cmd := m.Update(tea.MouseReleaseMsg{X: 3, Y: y, Button: tea.MouseLeft})
	m = next.(Model)
	if cmd != nil {
		t.Fatalf("first release jumped: %#v", cmd())
	}
	next, cmd = m.Update(tea.MouseReleaseMsg{X: 3, Y: y, Button: tea.MouseLeft})
	m = next.(Model)
	if cmd == nil {
		t.Fatal("second release returned no jump")
	}
	_, cmd = m.Update(tea.MouseReleaseMsg{X: 3, Y: y, Button: tea.MouseLeft})
	if cmd != nil {
		t.Fatalf("third release jumped again: %#v", cmd())
	}
}

func TestSetAgentsKeepsWindowForJump(t *testing.T) {
	agents := []model.Agent{{ID: "block:1", SessionID: "s-dev", Tab: "tab", Harness: "claude", State: model.Idle, WindowID: "window:w1"}}
	m := newTestModel(t, agents, 64)
	next := append([]model.Agent(nil), agents...)
	next[0].WindowID = "window:w2"
	m.SetAgents(next)
	got, ok := m.Selected()
	if !ok || got.WindowID != "window:w2" {
		t.Fatalf("selected agent window = %q, want the new window", got.WindowID)
	}
}

func TestNoticeClipsToPaneWidth(t *testing.T) {
	m := newTestModel(t, fixtureAgents(), 34)
	m.SetNotice("jump failed: rex returned an error with a very long explanation that cannot fit")
	view := ansi.Strip(m.View().Content)
	for i, line := range strings.Split(view, "\n") {
		if ansi.StringWidth(line) > m.width {
			t.Fatalf("line %d is %d cells, pane is %d: %q", i, ansi.StringWidth(line), m.width, line)
		}
	}
	if !strings.Contains(view, "…") {
		t.Fatalf("long notice was not clipped with an ellipsis: %q", view)
	}
}

func TestFooterHints(t *testing.T) {
	m := newTestModel(t, fixtureAgents(), 64)
	text := ansi.Strip(m.View().Content)
	for _, want := range []string{"enter jump", "/ filter", "f state", "q quit"} {
		if !strings.Contains(text, want) {
			t.Fatalf("footer missing %q: %q", want, text)
		}
	}
	narrow := newTestModel(t, fixtureAgents(), 34)
	if got := ansi.Strip(narrow.View().Content); !strings.Contains(got, "enter jump") || !strings.Contains(got, "j/k") || !strings.Contains(got, "q") {
		t.Fatalf("narrow footer missing hints: %q", got)
	}
}

func TestLiveState(t *testing.T) {
	m := newTestModel(t, fixtureAgents(), 64)
	m.SetUnreachable("rex unreachable")
	if !strings.Contains(ansi.Strip(m.View().Content), "rex unreachable") {
		t.Fatal("unreachable banner is missing")
	}
	m.SetUnreachable("")
	m.SetNotice("switch to session viewy")
	lines := strings.Split(ansi.Strip(m.View().Content), "\n")
	tail := strings.Join(lines[max(0, len(lines)-5):], "\n")
	if !strings.Contains(tail, "switch to session viewy") {
		t.Fatalf("notice is not in the footer area: %q", lines)
	}
	long := model.Sanitize("switch to session " + strings.Repeat("x", 200) + "\x1b[31m")
	m.SetNotice(long)
	for _, line := range strings.Split(m.View().Content, "\n") {
		if ansi.StringWidth(line) > 64 {
			t.Fatalf("long notice overflowed: %q", ansi.Strip(line))
		}
	}
}

func TestQuitKeys(t *testing.T) {
	for _, key := range []tea.KeyPressMsg{{Code: 'q', Text: "q"}, {Code: 'c', Mod: tea.ModCtrl}} {
		m := newTestModel(t, fixtureAgents(), 64)
		_, cmd := m.Update(key)
		if cmd == nil {
			t.Fatalf("%v returned no command", key)
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Fatalf("%v did not quit", key)
		}
	}
}

func TestTickRunsOnlyWhileWorking(t *testing.T) {
	m := newTestModel(t, fixtureAgents(), 64)
	if m.Init() == nil {
		t.Fatal("working agents must start the spinner tick")
	}
	next, cmd := m.Update(tickMsg{})
	m = next.(Model)
	if m.spinner != 1 || cmd == nil {
		t.Fatalf("tick did not advance the spinner: %d", m.spinner)
	}

	idle := []model.Agent{{SessionID: "s-dev", Tab: "idle", State: model.Idle}, {SessionID: "s-dev", Tab: "done", State: model.Done}}
	m = newTestModel(t, idle, 64)
	if m.Init() != nil {
		t.Fatal("idle agents started a tick loop")
	}
	next, cmd = m.Update(tickMsg{})
	m = next.(Model)
	if cmd != nil {
		t.Fatal("idle tick scheduled another tick")
	}
}

func TestViewEnablesMouse(t *testing.T) {
	m := newTestModel(t, fixtureAgents(), 64)
	if m.View().MouseMode != tea.MouseModeCellMotion {
		t.Fatalf("mouse mode is %v", m.View().MouseMode)
	}
}

func TestTickSkipsTheFrameWhenNoSpinnerIsVisible(t *testing.T) {
	m := benchModel(100)
	// The header counts row draws a spinner whenever a working agent is listed,
	// so the frame is replaced by one that draws none to reach the skip path.
	if !m.visibleWorking() {
		t.Fatal("fixture draws no spinner anywhere; the header should show one")
	}
	plain := make([]Line, len(m.frame.Lines))
	for i, l := range m.frame.Lines {
		plain[i] = Line{Text: strings.Map(func(r rune) rune {
			if components.HasSpinner(string(r)) {
				return '-'
			}
			return r
		}, l.Text)}
	}
	m.frame.Lines = plain
	if m.visibleWorking() {
		t.Fatal("stripped frame still reports a spinner")
	}
	before := m.renders
	m.ticking = true
	next, cmd := m.Update(tickMsg{})
	m = next.(Model)
	if m.renders != before {
		t.Fatalf("tick rebuilt the frame %d times with no spinner on screen", m.renders-before)
	}
	if cmd == nil || !m.ticking {
		t.Fatal("tick stopped the spinner timer")
	}

	visible := newTestModel(t, []model.Agent{
		{ID: "W1", SessionID: "s-dev", Tab: "w1", State: model.Working, CtxPct: model.NA},
		{ID: "W2", SessionID: "s-dev", Tab: "w2", State: model.Working, CtxPct: model.NA},
	}, 64)
	before = visible.renders
	visible.ticking = true
	next, _ = visible.Update(tickMsg{})
	visible = next.(Model)
	if visible.renders != before+1 {
		t.Fatalf("tick drew %d frames with a working card on screen, want 1", visible.renders-before)
	}
}

func TestSetAgentsUnchangedKeepsTheFrame(t *testing.T) {
	m := newTestModel(t, fixtureAgents(), 64)
	m.renders = 0
	same := append([]model.Agent(nil), m.agents...)
	m.SetAgents(same)
	if m.renders != 0 {
		t.Fatalf("identical agents rebuilt the frame %d times", m.renders)
	}
	changed := append([]model.Agent(nil), m.agents...)
	changed[0].State = model.Done
	m.SetAgents(changed)
	if m.renders != 1 {
		t.Fatalf("changed agents drew %d frames, want 1", m.renders)
	}
}

func TestSetAgentsRedrawsOnATitleChange(t *testing.T) {
	m := newTestModel(t, fixtureAgents(), 64)
	m.renders = 0
	titled := append([]model.Agent(nil), m.agents...)
	titled[0].Title = "Herder plugin research"
	m.SetAgents(titled)
	if m.renders != 1 {
		t.Fatalf("a title-only change drew %d frames, want 1", m.renders)
	}
	relabelled := append([]model.Agent(nil), m.agents...)
	relabelled[0].WindowLabel = "Window 1234abcd"
	m.SetAgents(relabelled)
	if m.renders != 2 {
		t.Fatalf("a window label change drew %d frames, want 2", m.renders)
	}
}

func TestSetDataBuildsOneFrame(t *testing.T) {
	m := newTestModel(t, fixtureAgents(), 64)
	m.renders = 0
	agents := []model.Agent{{SessionID: "s-dev", Tab: "only", State: model.Working, CtxPct: 10}}
	activity := []model.Activity{{Tab: "only", From: model.Idle, To: model.Working, Time: time.Unix(1, 0)}}
	m.SetData(agents, activity)
	if m.renders != 1 {
		t.Fatalf("SetData built the frame %d times, want 1", m.renders)
	}
	if text := ansi.Strip(m.View().Content); !strings.Contains(text, "only") {
		t.Fatalf("SetData did not paint the new agents: %q", text)
	}
}

func TestSetAgentsKeepsSelectionInRange(t *testing.T) {
	m := newTestModel(t, fixtureAgents(), 64)
	m = press(m, 'j', "j")
	m = press(m, 'j', "j")
	m.SetAgents([]model.Agent{{SessionID: "s-dev", Tab: "only", State: model.Working, Age: time.Minute, CtxPct: 10}})
	if m.sel != 0 {
		t.Fatalf("selection is %d after shrinking the list", m.sel)
	}
	if m.frame.Lines == nil {
		t.Fatal("frame was not refreshed")
	}
}

// rowY finds the first drawn line belonging to the agent with the given tab.
func rowY(t *testing.T, m Model, tab string) int {
	t.Helper()
	for i, l := range m.frame.Lines {
		if len(l.Hits) > 0 && strings.Contains(ansi.Strip(l.Text), tab) {
			return i
		}
	}
	t.Fatalf("no row for %q", tab)
	return -1
}

func TestSelectionStaysOnAgentWhenRowsReorder(t *testing.T) {
	agents := []model.Agent{
		{ID: "X", SessionID: "s-dev", Tab: "x-tab", Harness: "claude", State: model.Working, CtxPct: model.NA},
		{ID: "Y", SessionID: "s-dev", Tab: "y-tab", Harness: "codex", State: model.Idle, CtxPct: model.NA},
		{ID: "Z", SessionID: "s-dev", Tab: "z-tab", Harness: "pi", State: model.Idle, CtxPct: model.NA},
	}
	m := newTestModel(t, agents, 64)
	if got, ok := m.Selected(); !ok || got.ID != "X" {
		t.Fatalf("selected %+v, want X", got)
	}

	next := append([]model.Agent(nil), agents...)
	next[1].State = model.Blocked
	m.SetAgents(next)
	got, ok := m.Selected()
	if !ok || got.ID != "X" {
		t.Fatalf("reorder moved the selection to %+v, want X", got)
	}
	_, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("enter returned no command")
	}
	jumped, ok := cmd().(JumpMsg)
	if !ok || jumped.Agent.ID != "X" {
		t.Fatalf("enter jumped to %#v, want X", cmd())
	}
}

func TestSelectionFallsToNearestRowWhenAgentDisappears(t *testing.T) {
	agents := []model.Agent{
		{ID: "A", SessionID: "s-dev", Tab: "a-tab", Harness: "claude", State: model.Working},
		{ID: "B", SessionID: "s-dev", Tab: "b-tab", Harness: "codex", State: model.Working},
		{ID: "C", SessionID: "s-dev", Tab: "c-tab", Harness: "pi", State: model.Working},
	}
	m := newTestModel(t, agents, 64)
	m = press(m, 'j', "j")
	m = press(m, 'j', "j")
	if got, _ := m.Selected(); got.ID != "C" {
		t.Fatalf("selected %q, want C", got.ID)
	}
	m.SetAgents(agents[:2])
	if got, _ := m.Selected(); got.ID != "B" {
		t.Fatalf("selection fell to %q, want the nearest row B", got.ID)
	}
}

func TestClickJumpsByAgentWhenRowsReorder(t *testing.T) {
	agents := []model.Agent{
		{ID: "X", SessionID: "s-dev", Tab: "x-tab", Harness: "claude", State: model.Working},
		{ID: "Y", SessionID: "s-dev", Tab: "y-tab", Harness: "codex", State: model.Idle},
		{ID: "Z", SessionID: "s-dev", Tab: "z-tab", Harness: "pi", State: model.Idle},
	}
	m := newTestModel(t, agents, 64)

	reordered := append([]model.Agent(nil), agents...)
	reordered[1].State = model.Blocked
	m.SetAgents(reordered)
	if got, _ := m.Selected(); got.ID != "X" {
		t.Fatalf("reorder moved the selection to %q", got.ID)
	}
	next, cmd := doubleClickAt(m, 3, rowY(t, m, "x-tab"), tea.MouseLeft)
	m = next
	if cmd == nil {
		t.Fatal("double click on the same agent emitted no jump")
	}
	jumped, ok := cmd().(JumpMsg)
	if !ok || jumped.Agent.ID != "X" {
		t.Fatalf("double click jumped to %#v, want X", cmd())
	}
}

func TestHeightKeepsSelectionVisible(t *testing.T) {
	agents := make([]model.Agent, 12)
	for i := range agents {
		agents[i] = model.Agent{
			ID: fmt.Sprintf("id-%02d", i), SessionID: "s-dev", Tab: fmt.Sprintf("tab-%02d", i),
			Harness: "claude", State: model.Working, CtxPct: model.NA,
		}
	}
	m := New(agents, "s-dev", theme.Mocha)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 64, Height: 6})
	m = next.(Model)
	if got := strings.Count(ansi.Strip(m.View().Content), "\n") + 1; got != 6 {
		t.Fatalf("view has %d lines, want 6", got)
	}
	if lines := strings.Split(ansi.Strip(m.View().Content), "\n"); !strings.Contains(lines[1], "agents") {
		t.Fatalf("header scrolled away: %q", lines[0])
	}

	for i := 0; i < len(agents)-1; i++ {
		m = press(m, 'j', "j")
	}
	lines := strings.Split(ansi.Strip(m.View().Content), "\n")
	if len(lines) != 6 {
		t.Fatalf("scrolled view has %d lines, want 6", len(lines))
	}
	if !strings.Contains(lines[1], "agents") {
		t.Fatalf("header scrolled away: %q", lines[:2])
	}
	selectedVisible := false
	for _, l := range m.frame.Lines {
		if lineHasAgent(l, m.sel) {
			selectedVisible = true
		}
	}
	if !selectedVisible {
		t.Fatalf("selected row is off-screen: %q", lines)
	}
}

// A persistent pane owns the whole screen: without the alternate screen the
// first frame at an unknown width stays in scrollback and survives exit.
func TestViewUsesAltScreen(t *testing.T) {
	m := newTestModel(t, fixtureAgents(), 64)
	if !m.View().AltScreen {
		t.Fatal("view must request the alternate screen")
	}
}

// The header counts row draws its own spinner, so a tick must redraw even when
// no working card is on screen; otherwise the glyph freezes on its last frame.
func TestTickAdvancesHeaderSpinnerWithNoWorkingCardOnScreen(t *testing.T) {
	agents := make([]model.Agent, 0, 13)
	for i := 0; i < 12; i++ {
		agents = append(agents, model.Agent{ID: fmt.Sprintf("D%d", i), SessionID: "s-dev", Tab: fmt.Sprintf("done-%d", i), State: model.Done, CtxPct: model.NA})
	}
	agents = append(agents, model.Agent{ID: "W", SessionID: "s-dev", Tab: "last-working", State: model.Working, CtxPct: model.NA})
	m := New(agents, "s-dev", theme.Mocha)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 60, Height: 24})
	m = next.(Model)
	next, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyHome})
	m = next.(Model)
	m.ticking = true

	before := ansi.Strip(m.View().Content)
	if !hasSpinnerGlyph(before) {
		t.Fatalf("fixture header draws no spinner:\n%s", before)
	}
	if strings.Contains(before, "last-working") {
		t.Fatalf("fixture shows the working card, the test needs it off screen:\n%s", before)
	}
	next, _ = m.Update(tickMsg{})
	m = next.(Model)
	if after := ansi.Strip(m.View().Content); after == before {
		t.Fatalf("header spinner did not advance:\n%s", after)
	}
}

func hasSpinnerGlyph(s string) bool {
	return strings.ContainsAny(s, "⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏")
}
