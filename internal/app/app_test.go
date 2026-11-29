package app

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nchandar/rex-agent-status/internal/fakerex"
	"github.com/nchandar/rex-agent-status/internal/harness"
	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/rex"
	"github.com/nchandar/rex-agent-status/internal/theme"
	"github.com/nchandar/rex-agent-status/internal/ui"
)

// fakeClock drives the full-snapshot rate limit without sleeping.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type fakeSource struct {
	mu          sync.Mutex
	agents      []model.Agent
	err         error
	snap        int
	watched     int
	events      chan rex.Event
	blockCalls  int
	blockErr    error
	blockResult map[string]model.Agent
	forgot      []string
}

// ForgetBlock satisfies the optional cache hook the app calls on block_closed.
func (f *fakeSource) ForgetBlock(sessionID, blockID string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.forgot = append(f.forgot, sessionID+" "+blockID)
}

func (f *fakeSource) Snapshot(ctx context.Context) ([]model.Agent, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snap++
	return f.agents, f.err
}

func (f *fakeSource) Block(ctx context.Context, sessionID, session, tab, blockID string) (model.Agent, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.blockCalls++
	if f.blockErr != nil {
		return model.Agent{}, false
	}
	a, ok := f.blockResult[blockID]
	return a, ok
}

func (f *fakeSource) Watch(ctx context.Context) <-chan rex.Event {
	f.watched++
	if f.events == nil {
		ch := make(chan rex.Event)
		close(ch)
		return ch
	}
	return f.events
}

func newModel(t *testing.T, src *fakeSource, lookup func(int) (harness.Info, bool)) *Model {
	t.Helper()
	m := New(Config{
		Source:  src,
		Lookup:  lookup,
		Session: "session:a",
		Scope:   model.ScopeSession,
		Palette: theme.Mocha,
		// Small enough that drain can run the refresh timer in a test.
		Refresh: time.Millisecond,
	})
	return sizeModel(t, m)
}

// sizeModel sends the first size every real Bubble Tea program delivers.
func sizeModel(t *testing.T, m *Model) *Model {
	t.Helper()
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	return next.(*Model)
}

func update(t *testing.T, m *Model, msg tea.Msg) (*Model, tea.Cmd) {
	t.Helper()
	next, cmd := m.Update(msg)
	got, ok := next.(*Model)
	if !ok {
		t.Fatalf("Update returned %T", next)
	}
	return got, cmd
}

// drain runs a command tree without waiting on tick commands.
func drain(t *testing.T, cmd tea.Cmd) []tea.Msg {
	t.Helper()
	if cmd == nil {
		return nil
	}
	msg := cmd()
	if batch, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, c := range batch {
			out = append(out, drain(t, c)...)
		}
		return out
	}
	return []tea.Msg{msg}
}

func find[T any](msgs []tea.Msg) (T, bool) {
	for _, msg := range msgs {
		if v, ok := msg.(T); ok {
			return v, true
		}
	}
	var zero T
	return zero, false
}

func TestInitStartsWatchAndSnapshot(t *testing.T) {
	src := &fakeSource{}
	m := newModel(t, src, nil)
	cmd := m.Init()
	if cmd == nil {
		t.Fatal("Init returned no command")
	}
	if src.watched != 1 {
		t.Fatalf("Watch called %d times, want 1", src.watched)
	}
	msgs := drain(t, cmd)
	if _, ok := find[snapshotMsg](msgs); !ok {
		t.Fatalf("Init commands produced %T, want a snapshot", msgs)
	}
}

func TestSnapshotRendersAgents(t *testing.T) {
	m := newModel(t, &fakeSource{}, nil)
	m, _ = update(t, m, snapshotMsg{Agents: []model.Agent{
		{ID: "block:1", PID: 42, SessionID: "session:a", Session: "a", Tab: "build", Harness: "claude", State: model.Working, Turns: model.NA, CtxPct: model.NA, TokensIn: model.NA, TokensOut: model.NA, Cache: model.NA},
	}})
	if text := ansi.Strip(m.View().Content); !strings.Contains(text, "build") || !strings.Contains(text, "claude") {
		t.Fatalf("view missed the agent: %q", text)
	}
}

func TestHarnessNamesAreNormalized(t *testing.T) {
	m := newModel(t, &fakeSource{}, nil)
	m, _ = update(t, m, snapshotMsg{Agents: []model.Agent{
		{ID: "block:1", SessionID: "session:a", Tab: "build", Harness: "claude-code", State: model.Idle, Turns: model.NA, CtxPct: model.NA, TokensIn: model.NA, TokensOut: model.NA, Cache: model.NA},
	}})
	text := ansi.Strip(m.View().Content)
	if strings.Contains(text, "claude-c") {
		t.Fatalf("raw app name reached the view: %q", text)
	}
	if !strings.Contains(text, "claude") {
		t.Fatalf("normalized harness missing: %q", text)
	}
}

func TestEventTriggersSnapshot(t *testing.T) {
	m := newModel(t, &fakeSource{}, nil)
	m, _ = update(t, m, snapshotMsg{Agents: nil})
	m, cmd := update(t, m, rexEventMsg{Event: rex.Event{Type: rex.EventProgramStatusChanged}})
	if cmd == nil {
		t.Fatal("event scheduled no debounced refresh")
	}
	_, cmd = update(t, m, refreshTickMsg{})
	if cmd == nil {
		t.Fatal("debounce tick returned no refresh command")
	}
	if _, ok := find[snapshotMsg](drain(t, cmd)); !ok {
		t.Fatal("event did not produce a snapshot")
	}
}

func TestUnreachableKeepsRowsAndRetriesWithBackoff(t *testing.T) {
	m := newModel(t, &fakeSource{}, nil)
	agents := []model.Agent{{ID: "block:1", SessionID: "session:a", Tab: "build", Harness: "claude", State: model.Working, Turns: model.NA, CtxPct: model.NA, TokensIn: model.NA, TokensOut: model.NA, Cache: model.NA}}
	m, _ = update(t, m, snapshotMsg{Agents: agents})
	if m.retryDelay != 0 {
		t.Fatalf("delay after success = %v", m.retryDelay)
	}

	m, _ = update(t, m, snapshotMsg{Err: errors.New("dial")})
	if !strings.Contains(ansi.Strip(m.View().Content), "rex unreachable") {
		t.Fatal("unreachable banner is missing")
	}
	if !strings.Contains(ansi.Strip(m.View().Content), "build") {
		t.Fatal("unreachable dropped the last rows")
	}
	if m.retryDelay != time.Second {
		t.Fatalf("first retry delay = %v, want 1s", m.retryDelay)
	}

	m, cmd := update(t, m, retryMsg{})
	if cmd == nil {
		t.Fatal("retry produced no snapshot")
	}
	if _, ok := find[snapshotMsg](drain(t, cmd)); !ok {
		t.Fatal("retry did not snapshot")
	}
	m, _ = update(t, m, snapshotMsg{Err: errors.New("dial")})
	if m.retryDelay != 2*time.Second {
		t.Fatalf("second retry delay = %v, want 2s", m.retryDelay)
	}
	m, _ = update(t, m, snapshotMsg{Agents: agents})
	if m.retryDelay != 0 || strings.Contains(ansi.Strip(m.View().Content), "rex unreachable") {
		t.Fatal("recovery did not clear the banner and backoff")
	}
}

func TestRexEventUnreachableSchedulesRetry(t *testing.T) {
	m := newModel(t, &fakeSource{}, nil)
	m, cmd := update(t, m, rexEventMsg{Event: rex.Event{Type: rex.EventUnreachable, Err: errors.New("down")}})
	if cmd == nil {
		t.Fatal("unreachable event scheduled no retry")
	}
	if !strings.Contains(ansi.Strip(m.View().Content), "rex unreachable") {
		t.Fatal("unreachable event did not raise the banner")
	}
}

func TestAppViewWaitsForSize(t *testing.T) {
	m := New(Config{Session: "session:a", Palette: theme.Mocha})
	if got := m.View().Content; got != "" {
		t.Fatalf("app drew before the first size: %q", got)
	}
	m = sizeModel(t, m)
	if m.View().Content == "" {
		t.Fatal("app drew nothing after the first size")
	}
}

func TestSessionLabelReachesTheTitle(t *testing.T) {
	m := sizeModel(t, New(Config{Session: "session:a", SessionLabel: "dev-kit", Palette: theme.Mocha}))
	if text := ansi.Strip(m.View().Content); !strings.Contains(text, "session: dev-kit") {
		t.Fatalf("title did not use the session label: %q", text)
	}
}

func TestEnrichmentFillsUsageAndCaches(t *testing.T) {
	lookups := 0
	lookup := func(pid int) (harness.Info, bool) {
		lookups++
		if pid != 42 {
			return harness.Info{}, false
		}
		return harness.Info{Model: "sonnet", Turns: 3, CtxPct: 40, TokensIn: 10, TokensOut: 2, Cache: 1, Approx: true}, true
	}
	src := &fakeSource{}
	m := newModel(t, src, lookup)
	agents := []model.Agent{{ID: "block:1", PID: 42, SessionID: "session:a", Tab: "build", Harness: "claude", State: model.Working, Turns: model.NA, CtxPct: model.NA, TokensIn: model.NA, TokensOut: model.NA, Cache: model.NA}}
	m, cmd := update(t, m, snapshotMsg{Agents: agents})
	msgs := drain(t, cmd)
	enriched, ok := find[enrichMsg](msgs)
	if !ok {
		t.Fatalf("snapshot produced no lookup: %T", msgs)
	}
	m, cmd = update(t, m, enriched)
	if _, ok := find[usageTickMsg](drain(t, cmd)); !ok {
		t.Fatal("usage result did not arm the coalesce tick")
	}
	m, _ = update(t, m, usageTickMsg{})
	if text := ansi.Strip(m.View().Content); !strings.Contains(text, "40%~") {
		t.Fatalf("enrichment did not reach the view with the approx marker: %q", text)
	}
	if lookups != 1 {
		t.Fatalf("looked up %d times, want 1", lookups)
	}

	m, cmd = update(t, m, snapshotMsg{Agents: agents})
	if msgs := drain(t, cmd); len(msgs) > 0 {
		if _, again := find[enrichMsg](msgs); again {
			t.Fatal("unchanged agent was looked up again")
		}
	}
	if lookups != 1 {
		t.Fatalf("cache miss: %d lookups", lookups)
	}

	_, cmd = update(t, m, snapshotMsg{Agents: []model.Agent{{ID: "block:1", PID: 42, SessionID: "session:a", Tab: "build", Harness: "claude", State: model.Idle, Turns: model.NA, CtxPct: model.NA, TokensIn: model.NA, TokensOut: model.NA, Cache: model.NA}}})
	if _, ok := find[enrichMsg](drain(t, cmd)); !ok {
		t.Fatal("state change did not refresh the usage")
	}
}

func TestUsageResultsCoalesceIntoOnePublish(t *testing.T) {
	m := newModel(t, &fakeSource{}, nil)
	agents := []model.Agent{
		agentRow("block:1", 41, model.Working),
		agentRow("block:2", 42, model.Working),
		agentRow("block:3", 43, model.Working),
	}
	m, _ = update(t, m, snapshotMsg{Agents: agents})
	for i, a := range agents {
		key := cacheKey{id: a.ID, pid: a.PID}
		var cmd tea.Cmd
		m, cmd = update(t, m, enrichMsg{Key: key, Info: harness.Info{Model: "m", Turns: 1, CtxPct: 41 + i}, OK: true})
		if i == 0 && cmd == nil {
			t.Fatal("the first usage result did not arm the coalesce tick")
		}
		if i > 0 && cmd != nil {
			t.Fatal("a later usage result armed a second coalesce tick")
		}
	}
	if text := ansi.Strip(m.View().Content); strings.Contains(text, "41%") {
		t.Fatalf("a usage result repainted on its own: %q", text)
	}
	m, _ = update(t, m, usageTickMsg{})
	text := ansi.Strip(m.View().Content)
	for _, want := range []string{"41%", "42%", "43%"} {
		if !strings.Contains(text, want) {
			t.Fatalf("coalesced publish missed %s: %q", want, text)
		}
	}
}

func TestWorkingAgentsRefreshEveryInterval(t *testing.T) {
	lookup := func(int) (harness.Info, bool) {
		return harness.Info{Model: "m", Turns: 1, CtxPct: 1, TokensIn: 1, TokensOut: 1, Cache: 1}, true
	}
	m := newModel(t, &fakeSource{}, lookup)
	agents := []model.Agent{{ID: "block:1", PID: 42, SessionID: "session:a", Tab: "build", Harness: "claude", State: model.Working, Turns: model.NA, CtxPct: model.NA, TokensIn: model.NA, TokensOut: model.NA, Cache: model.NA}}
	m, cmd := update(t, m, snapshotMsg{Agents: agents})
	m, _ = update(t, m, enrichMsg{Key: cacheKey{"block:1", 42}, Info: harness.Info{Model: "m", Turns: 1, CtxPct: 1, TokensIn: 1, TokensOut: 1, Cache: 1}, OK: true})
	_ = drain(t, cmd)
	if !m.enrichTicking {
		t.Fatal("working agent did not schedule a refresh tick")
	}
	m, cmd = update(t, m, enrichTickMsg{})
	if !m.enrichTicking {
		t.Fatal("refresh tick did not reschedule while working")
	}
	if msgs := drain(t, cmd); func() bool { _, ok := find[enrichMsg](msgs); return !ok }() {
		t.Fatal("refresh tick did not look up the working agent")
	}

	idle := []model.Agent{{ID: "block:1", PID: 42, SessionID: "session:a", Tab: "build", Harness: "claude", State: model.Idle, Turns: model.NA, CtxPct: model.NA, TokensIn: model.NA, TokensOut: model.NA, Cache: model.NA}}
	m, _ = update(t, m, snapshotMsg{Agents: idle})
	m, _ = update(t, m, enrichMsg{Key: cacheKey{"block:1", 42}, Info: harness.Info{Model: "m", Turns: 1, CtxPct: 1, TokensIn: 1, TokensOut: 1, Cache: 1}, OK: true})
	m, cmd = update(t, m, enrichTickMsg{})
	if m.enrichTicking {
		t.Fatal("idle agent kept the refresh tick alive")
	}
	if msgs := drain(t, cmd); len(msgs) > 0 {
		t.Fatalf("idle tick produced work: %T", msgs)
	}
}

func TestIdleSetsNoTimers(t *testing.T) {
	lookup := func(int) (harness.Info, bool) { return harness.Info{Model: "m", Turns: 1}, true }
	m := newModel(t, &fakeSource{}, lookup)
	agents := []model.Agent{{ID: "block:1", PID: 42, SessionID: "session:a", Tab: "build", Harness: "claude", State: model.Idle, Turns: model.NA, CtxPct: model.NA, TokensIn: model.NA, TokensOut: model.NA, Cache: model.NA}}
	m, cmd := update(t, m, snapshotMsg{Agents: agents})
	m, _ = update(t, m, enrichMsg{Key: cacheKey{"block:1", 42}, Info: harness.Info{Model: "m", Turns: 1}, OK: true})
	_ = drain(t, cmd)
	m, cmd = update(t, m, snapshotMsg{Agents: agents})
	if cmd != nil {
		if msgs := drain(t, cmd); len(msgs) > 0 {
			t.Fatalf("idle refresh scheduled %T", msgs)
		}
	}
	if m.enrichTicking {
		t.Fatal("idle agent scheduled a timer")
	}
}

func TestJumpSameSessionCallsRex(t *testing.T) {
	fake := fakerex.Install(t)
	fake.Respond([]string{"client", "ls", "--json"}, `{"clients":[{"client_id":"client:cli","info":{"kind":"cli"},"connection_state":"connected"}]}`)
	fake.Respond([]string{"focus", "-s", "session:a", "block:1"}, "")
	m := New(Config{
		Source: &fakeSource{}, Runner: &rex.Exec{Bin: "rex"},
		Session: "session:a", Palette: theme.Mocha, Scope: model.ScopeSession,
	})
	a := model.Agent{ID: "block:1", SessionID: "session:a", Session: "a", Tab: "build"}
	m, cmd := update(t, m, ui.JumpMsg{Agent: a})
	if cmd == nil {
		t.Fatal("jump produced no command")
	}
	msgs := drain(t, cmd)
	done, ok := find[jumpDoneMsg](msgs)
	if !ok || done.Err != nil {
		t.Fatalf("jump result = %#v", msgs)
	}
	m, _ = update(t, m, done)
	if m.ui.Notice() != "" {
		t.Fatalf("successful jump left notice %q", m.ui.Notice())
	}
	want := []string{"client ls --json", "focus -s session:a block:1"}
	if got := fake.Calls(); !reflect.DeepEqual(got, want) {
		t.Fatalf("calls = %v, want %v", got, want)
	}
}

func TestJumpCrossSessionSelectsAndFocuses(t *testing.T) {
	fake := fakerex.Install(t)
	fake.Respond([]string{"client", "ls", "--json"}, `{"clients":[{"client_id":"client:app","info":{"kind":"app"},"connection_state":"connected","connected_at":"2026-11-28T22:00:00Z","session_ids":["session:a"]}]}`)
	fake.Respond([]string{"-C", "client:app", "do", "session.select", "session_id=session:b", "window_id=window:w"}, `{}`)
	fake.Respond([]string{"focus", "-s", "session:b", "block:2"}, "")
	m := New(Config{
		Source: &fakeSource{}, Runner: &rex.Exec{Bin: "rex"},
		Session: "session:a", Palette: theme.Mocha, Scope: model.ScopeSession,
	})
	a := model.Agent{ID: "block:2", SessionID: "session:b", WindowID: "window:w", Session: "other", Tab: "research"}
	m, cmd := update(t, m, ui.JumpMsg{Agent: a})
	msgs := drain(t, cmd)
	done, ok := find[jumpDoneMsg](msgs)
	if !ok || done.Err != nil {
		t.Fatalf("jump result = %#v", msgs)
	}
	m, _ = update(t, m, done)
	want := []string{
		"client ls --json",
		"-C client:app do session.select session_id=session:b window_id=window:w",
		"focus -s session:b block:2",
	}
	if got := fake.Calls(); !reflect.DeepEqual(got, want) {
		t.Fatalf("calls = %v, want %v", got, want)
	}
	if m.ui.Notice() != "" {
		t.Fatalf("successful jump left notice %q", m.ui.Notice())
	}
}

func TestJumpWithoutAppClientStaysQuiet(t *testing.T) {
	fake := fakerex.Install(t)
	fake.Respond([]string{"client", "ls", "--json"}, `{"clients":[{"client_id":"client:cli","info":{"kind":"cli"},"connection_state":"connected"}]}`)
	fake.Respond([]string{"focus", "-s", "session:b", "block:2"}, "")
	m := sizeModel(t, New(Config{
		Source: &fakeSource{}, Runner: &rex.Exec{Bin: "rex"},
		Session: "session:a", Palette: theme.Mocha, Scope: model.ScopeSession,
	}))
	a := model.Agent{ID: "block:2", SessionID: "session:b", Session: "other"}
	m, cmd := update(t, m, ui.JumpMsg{Agent: a})
	msgs := drain(t, cmd)
	m, _ = update(t, m, msgs[0])
	if text := ansi.Strip(m.View().Content); strings.Contains(text, "no Rex window found") {
		t.Fatalf("jump without an app client showed a notice: %q", text)
	}
	if got := fake.Calls(); len(got) != 2 || got[1] != "focus -s session:b block:2" {
		t.Fatalf("calls = %v", got)
	}
}

func TestJumpWithoutWindowShowsNotice(t *testing.T) {
	fake := fakerex.Install(t)
	fake.Respond([]string{"client", "ls", "--json"}, `{"clients":[{"client_id":"client:app","info":{"kind":"app"},"connection_state":"connected","connected_at":"2026-11-28T22:00:00Z","session_ids":["session:a"]}]}`)
	fake.Fail([]string{"-C", "client:app", "do", "session.select", "session_id=session:b"}, "Error: Rex has no window to act in")
	fake.Respond([]string{"focus", "-s", "session:b", "block:2"}, "")
	m := sizeModel(t, New(Config{
		Source: &fakeSource{}, Runner: &rex.Exec{Bin: "rex"},
		Session: "session:a", Palette: theme.Mocha, Scope: model.ScopeSession,
	}))
	a := model.Agent{ID: "block:2", SessionID: "session:b", Session: "other"}
	m, cmd := update(t, m, ui.JumpMsg{Agent: a})
	msgs := drain(t, cmd)
	m, _ = update(t, m, msgs[0])
	if text := ansi.Strip(m.View().Content); !strings.Contains(text, "no Rex window found") {
		t.Fatalf("missing no-window notice: %q", text)
	} else if strings.Contains(text, "background") {
		t.Fatalf("no-window notice is not short: %q", text)
	}
	if got := fake.Calls(); len(got) != 3 || got[2] != "focus -s session:b block:2" {
		t.Fatalf("calls = %v", got)
	}
}

func TestJumpUnreachableShowsShortNotice(t *testing.T) {
	m := sizeModel(t, New(Config{
		Source: &fakeSource{}, Runner: &rex.Exec{Bin: "/nonexistent/rex"},
		Session: "session:a", Palette: theme.Mocha, Scope: model.ScopeSession,
	}))
	a := model.Agent{ID: "block:2", SessionID: "session:b"}
	m, cmd := update(t, m, ui.JumpMsg{Agent: a})
	msgs := drain(t, cmd)
	m, _ = update(t, m, msgs[0])
	if text := ansi.Strip(m.View().Content); !strings.Contains(text, "jump failed: rex unreachable") {
		t.Fatalf("missing unreachable notice: %q", text)
	}
}

func TestJumpRexErrorShowsShortNotice(t *testing.T) {
	fakerex.Install(t)
	m := sizeModel(t, New(Config{
		Source: &fakeSource{}, Runner: &rex.Exec{Bin: "rex"},
		Session: "session:a", Palette: theme.Mocha, Scope: model.ScopeSession,
	}))
	a := model.Agent{ID: "block:2", SessionID: "session:b"}
	m, cmd := update(t, m, ui.JumpMsg{Agent: a})
	msgs := drain(t, cmd)
	m, _ = update(t, m, msgs[0])
	text := ansi.Strip(m.View().Content)
	if !strings.Contains(text, "jump failed: rex returned an error") {
		t.Fatalf("missing rex-error notice: %q", text)
	}
	if strings.Contains(text, "exit status") || strings.Contains(text, "client ls") {
		t.Fatalf("notice leaked command detail: %q", text)
	}
}

func TestJumpUnavailableWithoutRunner(t *testing.T) {
	m := newModel(t, &fakeSource{}, nil)
	m, _ = update(t, m, ui.JumpMsg{Agent: model.Agent{ID: "block:1", SessionID: "session:a"}})
	if !strings.Contains(ansi.Strip(m.View().Content), "jump unavailable") {
		t.Fatal("missing jump-unavailable notice")
	}
}

func TestQuitCancelsWatch(t *testing.T) {
	src := &fakeSource{events: make(chan rex.Event)}
	m := newModel(t, src, nil)
	m.Init()
	_, cmd := update(t, m, tea.KeyPressMsg{Code: 'q', Text: "q"})
	if cmd == nil {
		t.Fatal("q returned no command")
	}
	if msg := cmd(); msg != (tea.QuitMsg{}) {
		t.Fatalf("q produced %T", msg)
	}
	select {
	case <-m.ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("quit did not cancel the watch context")
	}
}

func TestInitReusesTheNewContext(t *testing.T) {
	m := newModel(t, &fakeSource{}, nil)
	ctx := m.ctx
	m.Init()
	if m.ctx != ctx {
		t.Fatal("Init replaced the context created by New")
	}
	select {
	case <-ctx.Done():
		t.Fatal("Init cancelled the context created by New")
	default:
	}
}

func TestStopBeforeInitCancelsTheContext(t *testing.T) {
	m := newModel(t, &fakeSource{}, nil)
	ctx := m.ctx
	m.Stop()
	select {
	case <-ctx.Done():
	case <-time.After(time.Second):
		t.Fatal("Stop before Init did not cancel the New context")
	}
}

func agentRow(id string, pid int, state model.State) model.Agent {
	return model.Agent{
		ID: id, PID: pid, SessionID: "session:a", Session: "a", Tab: "build",
		Harness: "claude", State: state,
		Turns: model.NA, CtxPct: model.NA, TokensIn: model.NA, TokensOut: model.NA, Cache: model.NA,
	}
}

// runRefresh delivers one debounce tick and feeds every resulting message back.
func runRefresh(t *testing.T, m *Model) *Model {
	t.Helper()
	m, cmd := update(t, m, refreshTickMsg{})
	for _, msg := range drain(t, cmd) {
		switch msg.(type) {
		case snapshotMsg, blockMsg, enrichMsg:
			m, _ = update(t, m, msg)
		}
	}
	return m
}

func TestFiftyBlockEventsProduceAtMostTwoSnapshots(t *testing.T) {
	src := &fakeSource{blockResult: map[string]model.Agent{"block:1": agentRow("block:1", 42, model.Working)}}
	m := newModel(t, src, nil)
	m, _ = update(t, m, snapshotMsg{Agents: []model.Agent{agentRow("block:1", 42, model.Idle)}})
	src.mu.Lock()
	src.snap, src.blockCalls = 0, 0
	src.mu.Unlock()

	// 50 events inside one debounce window must coalesce.
	for i := 0; i < 50; i++ {
		m, _ = update(t, m, rexEventMsg{Event: rex.Event{
			Type: rex.EventProgramStatusChanged, SessionID: "session:a", BlockID: "block:1",
		}})
	}
	src.mu.Lock()
	early := src.snap + src.blockCalls
	src.mu.Unlock()
	if early != 0 {
		t.Fatalf("refreshed before the debounce elapsed: %d calls", early)
	}

	m = runRefresh(t, m)
	src.mu.Lock()
	snaps, blocks := src.snap, src.blockCalls
	src.mu.Unlock()
	if snaps > 2 {
		t.Fatalf("%d snapshots for 50 events, want at most 2", snaps)
	}
	if blocks != 1 {
		t.Fatalf("block reads = %d, want 1", blocks)
	}
	if got := m.base[0].State; got != model.Working {
		t.Fatalf("targeted refresh state = %v, want working", got)
	}
}

func TestTitleChangeRefreshesThatBlock(t *testing.T) {
	src := &fakeSource{blockResult: map[string]model.Agent{"block:1": agentRow("block:1", 42, model.Idle)}}
	m := newModel(t, src, nil)
	m, _ = update(t, m, snapshotMsg{Agents: []model.Agent{agentRow("block:1", 42, model.Idle)}})
	src.mu.Lock()
	src.snap, src.blockCalls = 0, 0
	src.mu.Unlock()

	// A terminal title change must re-read its own block, not every session.
	m, _ = update(t, m, rexEventMsg{Event: rex.Event{
		Type: rex.EventTitleChanged, SessionID: "session:a", BlockID: "block:1",
	}})
	_ = runRefresh(t, m)

	src.mu.Lock()
	snaps, blocks := src.snap, src.blockCalls
	src.mu.Unlock()
	if snaps != 0 || blocks != 1 {
		t.Fatalf("title event did %d snapshots and %d block reads, want 0 and 1", snaps, blocks)
	}
}

func TestStructuralEventBurstSnapshotsAtMostTwice(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	src := &fakeSource{}
	m := New(Config{Source: src, Session: "session:a", Scope: model.ScopeSession, Palette: theme.Mocha, Refresh: time.Hour, Now: clock.Now})

	for i := 0; i < 50; i++ {
		m, _ = update(t, m, rexEventMsg{Event: rex.Event{Type: rex.EventBlockCreated}})
	}
	m = runRefresh(t, m)
	if got := snapCount(src); got != 1 {
		t.Fatalf("first burst took %d snapshots, want 1", got)
	}

	for i := 0; i < 50; i++ {
		m, _ = update(t, m, rexEventMsg{Event: rex.Event{Type: rex.EventBlockClosed}})
	}
	// The gate holds the second snapshot until a full second has passed.
	m = runRefresh(t, m)
	if got := snapCount(src); got != 1 {
		t.Fatalf("second burst inside one second took %d snapshots, want 1", got)
	}
	clock.Advance(time.Second)
	runRefresh(t, m)
	if got := snapCount(src); got != 2 {
		t.Fatalf("snapshots after the gate = %d, want 2", got)
	}
}

func TestBlockClosedForgetsCachedProcess(t *testing.T) {
	src := &fakeSource{}
	m := New(Config{Source: src, Session: "session:a", Scope: model.ScopeSession, Palette: theme.Mocha, Refresh: time.Hour})
	update(t, m, rexEventMsg{Event: rex.Event{
		Type: rex.EventBlockClosed, SessionID: "session:a", BlockID: "block:gone",
	}})
	if len(src.forgot) != 1 || src.forgot[0] != "session:a block:gone" {
		t.Fatalf("forgot = %q, want one closed block", src.forgot)
	}
}

func TestPollTicksSnapshotOnceEach(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	src := &fakeSource{}
	m := New(Config{Source: src, Session: "session:a", Scope: model.ScopeSession, Palette: theme.Mocha, Refresh: time.Hour, Now: clock.Now})
	for i := 0; i < 3; i++ {
		m, _ = update(t, m, rexEventMsg{Event: rex.Event{Type: rex.EventPoll}})
		m = runRefresh(t, m)
		clock.Advance(2 * time.Second)
	}
	if got := snapCount(src); got != 3 {
		t.Fatalf("stream down for 3 ticks took %d snapshots, want 3", got)
	}
}

func TestBlockRefreshFailureKeepsLastGoodRow(t *testing.T) {
	src := &fakeSource{blockErr: errors.New("block call timed out")}
	m := newModel(t, src, nil)
	m, _ = update(t, m, snapshotMsg{Agents: []model.Agent{agentRow("block:1", 42, model.Idle)}})
	m, _ = update(t, m, rexEventMsg{Event: rex.Event{
		Type: rex.EventProcessChanged, SessionID: "session:a", BlockID: "block:1",
	}})
	m = runRefresh(t, m)
	if len(m.base) != 1 || m.base[0].State != model.Idle {
		t.Fatalf("failed block read changed or dropped the row: %+v", m.base)
	}
	if got := snapCount(src); got != 0 {
		t.Fatalf("failed block read fell back to %d snapshots", got)
	}
}

func TestBlockRefreshKeepsWindow(t *testing.T) {
	src := &fakeSource{blockResult: map[string]model.Agent{
		"block:1": agentRow("block:1", 42, model.Working),
	}}
	m := newModel(t, src, nil)
	row := agentRow("block:1", 42, model.Idle)
	row.WindowID = "window:w1"
	m, _ = update(t, m, snapshotMsg{Agents: []model.Agent{row}})
	m, _ = update(t, m, rexEventMsg{Event: rex.Event{
		Type: rex.EventProcessChanged, SessionID: "session:a", BlockID: "block:1",
	}})
	m = runRefresh(t, m)
	if len(m.base) != 1 || m.base[0].WindowID != "window:w1" {
		t.Fatalf("block refresh dropped the window: %+v", m.base)
	}
}

func TestBlockEventForUnknownBlockFallsBackToSnapshot(t *testing.T) {
	src := &fakeSource{}
	m := newModel(t, src, nil)
	m, _ = update(t, m, rexEventMsg{Event: rex.Event{
		Type: rex.EventProgramStatusChanged, SessionID: "session:a", BlockID: "block:9",
	}})
	runRefresh(t, m)
	if got := snapCount(src); got != 1 {
		t.Fatalf("unknown block took %d snapshots, want 1", got)
	}
}

func snapCount(src *fakeSource) int {
	src.mu.Lock()
	defer src.mu.Unlock()
	return src.snap
}

// snapState feeds one snapshot with a single agent in the given state.
func snapState(t *testing.T, m *Model, state model.State) *Model {
	t.Helper()
	m, _ = update(t, m, snapshotMsg{Agents: []model.Agent{agentRow("block:1", 42, state)}})
	return m
}

func historyStates(h []model.Transition) []model.State {
	out := make([]model.State, len(h))
	for i, tr := range h {
		out[i] = tr.State
	}
	return out
}

func TestHistoryRecordsEachTransitionOnce(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	m := New(Config{Source: &fakeSource{}, Session: "session:a", Scope: model.ScopeSession, Palette: theme.Mocha, Refresh: time.Hour, Now: clock.Now})

	m = snapState(t, m, model.Idle)
	m = snapState(t, m, model.Idle) // equal consecutive state is not a transition
	clock.Advance(time.Minute)
	m = snapState(t, m, model.Working)
	m = snapState(t, m, model.Working)
	clock.Advance(time.Minute)
	m = snapState(t, m, model.Done)

	h := m.compose()[0].History
	if got, want := historyStates(h), []model.State{model.Done, model.Working, model.Idle}; !reflect.DeepEqual(got, want) {
		t.Fatalf("history = %v, want %v", got, want)
	}
	if h[0].Ago != 0 || h[1].Ago != time.Minute || h[2].Ago != 2*time.Minute {
		t.Fatalf("ago = %v, want 0, 1m, 2m", []time.Duration{h[0].Ago, h[1].Ago, h[2].Ago})
	}
}

func TestHistoryIsBoundedToEight(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	m := New(Config{Source: &fakeSource{}, Session: "session:a", Scope: model.ScopeSession, Palette: theme.Mocha, Refresh: time.Hour, Now: clock.Now})
	m = snapState(t, m, model.Idle)
	for i := 0; i < 12; i++ {
		clock.Advance(time.Second)
		state := model.Working
		if i%2 == 0 {
			state = model.Idle
		}
		m = snapState(t, m, state)
	}
	h := m.compose()[0].History
	if len(h) != 8 {
		t.Fatalf("history length = %d, want 8", len(h))
	}
	if h[0].State != model.Working || h[0].Ago != 0 {
		t.Fatalf("newest = %+v, want working now", h[0])
	}
	for i := 1; i < len(h); i++ {
		if h[i].Ago < h[i-1].Ago {
			t.Fatalf("history is not newest first: %v", h)
		}
	}
}

func TestHistoryRecordsTargetedBlockRefresh(t *testing.T) {
	src := &fakeSource{blockResult: map[string]model.Agent{"block:1": agentRow("block:1", 42, model.Working)}}
	m := newModel(t, src, nil)
	m = snapState(t, m, model.Idle)
	m, _ = update(t, m, rexEventMsg{Event: rex.Event{
		Type: rex.EventProgramStatusChanged, SessionID: "session:a", BlockID: "block:1",
	}})
	m = runRefresh(t, m)
	h := m.compose()[0].History
	if got, want := historyStates(h), []model.State{model.Working, model.Idle}; !reflect.DeepEqual(got, want) {
		t.Fatalf("history after block refresh = %v, want %v", got, want)
	}
}

func TestActivityTracksStateChangesNewestFirst(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	m := New(Config{Source: &fakeSource{}, Session: "session:a", Scope: model.ScopeSession, Palette: theme.Mocha, Refresh: time.Hour, Now: clock.Now})
	if got := m.Activity(); len(got) != 0 {
		t.Fatalf("activity before any agent = %v", got)
	}
	m = snapState(t, m, model.Idle)
	if got := m.Activity(); len(got) != 0 {
		t.Fatalf("first sighting is not a change: %v", got)
	}
	m = snapState(t, m, model.Idle)
	if got := m.Activity(); len(got) != 0 {
		t.Fatalf("repeated state recorded a change: %v", got)
	}

	clock.Advance(time.Minute)
	m = snapState(t, m, model.Working)
	clock.Advance(time.Minute)
	m = snapState(t, m, model.Done)

	got := m.Activity()
	if len(got) != 2 {
		t.Fatalf("activity = %+v, want 2 entries", got)
	}
	want := model.Activity{
		AgentID: "block:1", Tab: "build", Harness: "claude",
		From: model.Working, To: model.Done,
		Time: time.Unix(1120, 0),
	}
	if got[0] != want {
		t.Fatalf("newest activity = %+v, want %+v", got[0], want)
	}
	if got[1].From != model.Idle || got[1].To != model.Working {
		t.Fatalf("older activity = %+v", got[1])
	}

	// The accessor must not hand the UI a slice it can mutate in place.
	got[0].To = model.Error
	if m.Activity()[0].To != model.Done {
		t.Fatal("Activity returned the model's own slice")
	}
}

func TestActivityUsesTheResolvedName(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	m := New(Config{Source: &fakeSource{}, Session: "session:a", Scope: model.ScopeSession, Palette: theme.Mocha, Refresh: time.Hour, Now: clock.Now})
	titled := agentRow("block:1", 42, model.Idle)
	titled.Tab = "Window 6cf52bdf"
	titled.WindowLabel = "Window 6cf52bdf"
	titled.Title = "Herder plugin research"
	m, _ = update(t, m, snapshotMsg{Agents: []model.Agent{titled}})

	titled.State = model.Working
	m, _ = update(t, m, snapshotMsg{Agents: []model.Agent{titled}})
	clock.Advance(time.Minute)
	titled.State = model.Done
	titled.Title = "Herder plugin research and plan"
	m, _ = update(t, m, snapshotMsg{Agents: []model.Agent{titled}})

	got := m.Activity()
	if len(got) != 2 {
		t.Fatalf("activity = %+v, want 2 entries", got)
	}
	if got[0].Tab != "Herder plugin research and plan" {
		t.Fatalf("newest activity name = %q, want the new title", got[0].Tab)
	}
	// A later rename must not rewrite what an older row said at the time.
	if got[1].Tab != "Herder plugin research" {
		t.Fatalf("older activity name = %q, want the title it had", got[1].Tab)
	}
}

func TestActivityIsBoundedToFifty(t *testing.T) {
	clock := &fakeClock{t: time.Unix(1000, 0)}
	m := New(Config{Source: &fakeSource{}, Session: "session:a", Scope: model.ScopeSession, Palette: theme.Mocha, Refresh: time.Hour, Now: clock.Now})
	m = snapState(t, m, model.Working)
	for i := 0; i < 60; i++ {
		clock.Advance(time.Second)
		state := model.Working
		if i%2 == 0 {
			state = model.Idle
		}
		m = snapState(t, m, state)
	}
	got := m.Activity()
	if len(got) != 50 {
		t.Fatalf("activity length = %d, want 50", len(got))
	}
	if got[0].To != model.Working || got[49].To != model.Idle {
		t.Fatalf("activity bounds = %v..%v", got[0].To, got[49].To)
	}
}
