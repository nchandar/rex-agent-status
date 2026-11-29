// Package app connects the Rex event stream, harness adapters and the UI.
package app

import (
	"context"
	"errors"
	"os"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nchandar/rex-agent-status/internal/harness"
	"github.com/nchandar/rex-agent-status/internal/jump"
	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/obs"
	"github.com/nchandar/rex-agent-status/internal/rex"
	"github.com/nchandar/rex-agent-status/internal/theme"
	"github.com/nchandar/rex-agent-status/internal/ui"
)

// Config is everything the live pane needs. Zero durations take defaults.
type Config struct {
	Source rex.Source
	Runner rex.Runner
	Lookup func(pid int) (harness.Info, bool)
	// LookupName finds a session by its pane title when the pid walk misses.
	LookupName func(harnessID, name string) (harness.Info, bool)
	Session    string
	// SessionLabel is the session's human name; empty falls back to Session.
	SessionLabel string
	// Home abbreviates a drawn cwd; empty reads the user's home directory.
	Home    string
	Scope   model.Scope
	Palette theme.Palette
	Layout  ui.LayoutMode
	Outline ui.Outline
	Surface ui.Surface
	// Dev turns on diagnostics; production never draws them.
	Dev bool
	// Refresh re-reads usage for working agents; default 10s.
	Refresh time.Duration
	// MinBackoff and MaxBackoff bound the unreachable retry; default 1s and 30s.
	MinBackoff time.Duration
	MaxBackoff time.Duration
	// Now is the clock for the full-snapshot rate limit; default time.Now.
	Now func() time.Time
}

func (c Config) withDefaults() Config {
	if c.Refresh <= 0 {
		c.Refresh = 10 * time.Second
	}
	if c.MinBackoff <= 0 {
		c.MinBackoff = time.Second
	}
	if c.MaxBackoff <= 0 {
		c.MaxBackoff = 30 * time.Second
	}
	if c.MaxBackoff < c.MinBackoff {
		c.MaxBackoff = c.MinBackoff
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Home == "" {
		c.Home, _ = os.UserHomeDir()
	}
	return c
}

type cacheKey struct {
	id  string
	pid int
}

const (
	// eventDebounce is the trailing edge that folds an event burst into one
	// refresh; rex emits several events per state change.
	eventDebounce = 250 * time.Millisecond
	// fullInterval caps structural refresh cost; targeted block reads are cheap.
	fullInterval = time.Second
	// usageDebounce folds the usage results of one refresh into one paint; a
	// result per agent would otherwise redraw the frame n times.
	usageDebounce = 40 * time.Millisecond
	// blockWorkers bounds goroutines for one targeted refresh batch.
	blockWorkers = 4
	// maxPendingBlocks is a burst guard: beyond it a snapshot is cheaper.
	maxPendingBlocks = 64
	// historyDepth bounds the per-agent transition ring the detail card draws.
	historyDepth = 8
	// activityDepth bounds the cross-agent feed, newest first.
	activityDepth = 50
	// watchRestartMax bounds how often a stream that died from a recovered
	// panic is reopened before the pane falls back to refresh-only.
	watchRestartMax = 3
	// watchRestartWindow is the span those restarts are counted in.
	watchRestartWindow = 5 * time.Minute
)

var _ blockSource = (*rex.Client)(nil)

// blockSource re-reads one block named by an event. A Source that does not
// implement it falls back to rate-limited snapshots.
type blockSource interface {
	Block(ctx context.Context, sessionID, session, tab, blockID string) (model.Agent, bool)
}

type usage struct {
	info harness.Info
	ok   bool
}

// usageTickMsg publishes the usage results that landed since the last paint.
type usageTickMsg struct{}

type agentSig struct {
	pid   int
	state model.State
}

type historyEntry struct {
	state model.State
	at    time.Time
}

// Model is the Bubble Tea model for the live pane.
type Model struct {
	cfg Config
	ui  ui.Model

	ctx     context.Context
	cancel  context.CancelFunc
	events  <-chan rex.Event
	started bool

	base     []model.Agent
	lastGood map[blockRef]model.Agent
	cache    map[cacheKey]usage
	inflight map[cacheKey]bool
	hist     map[string][]historyEntry // newest first
	activity []model.Activity          // newest first

	// One refresh runs at a time; events that land meanwhile wait for the
	// trailing debounce after it returns.
	refreshing    bool
	debounceArmed bool
	needFull      bool
	pendingBlocks map[blockRef]bool
	lastFull      time.Time

	// Usage results share one trailing-edge paint, so a whole cycle costs one
	// render instead of one per agent.
	usageDirty bool
	usageArmed bool

	retrying      bool
	retryDelay    time.Duration
	enrichTicking bool
	jumping       bool
	seenPanic     int64

	watchRestarts int
	watchSince    time.Time
	streamStopped bool
}

// New builds the pane model. Init starts watching.
func New(c Config) *Model {
	ctx, cancel := context.WithCancel(context.Background())
	c = c.withDefaults()
	return &Model{
		cfg:           c,
		ui:            ui.NewLive(ui.Config{CurrentSession: c.Session, CurrentSessionLabel: c.SessionLabel, Home: c.Home, Palette: c.Palette, Scope: c.Scope, Layout: c.Layout, Outline: c.Outline, Surface: c.Surface, Dev: c.Dev}),
		ctx:           ctx,
		cancel:        cancel,
		cache:         map[cacheKey]usage{},
		inflight:      map[cacheKey]bool{},
		lastGood:      map[blockRef]model.Agent{},
		pendingBlocks: map[blockRef]bool{},
		hist:          map[string][]historyEntry{},
	}
}

// Stop cancels the watch; call it when the program returns.
func (m *Model) Stop() { m.cancel() }

// Init starts the event stream and the first snapshot.
func (m *Model) Init() tea.Cmd {
	if m.started {
		return nil
	}
	m.started = true
	if m.cfg.Source == nil {
		return nil
	}
	m.events = m.cfg.Source.Watch(m.ctx)
	return tea.Batch(m.snapshotCmd(), m.waitEvent())
}

// View draws the pane.
func (m *Model) View() tea.View { return m.ui.View() }

// Update routes Rex data, enrichment results and UI input.
func (m *Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if where, seq := obs.PanicMark(); seq != 0 && seq != m.seenPanic {
		m.seenPanic = seq
		m.ui.SetNotice("recovered a panic in " + model.Sanitize(where) + "; run agent-status doctor")
	}
	switch msg := msg.(type) {
	case rexEventMsg:
		return m, tea.Batch(m.waitEvent(), m.handleEvent(msg.Event))
	case streamClosedMsg:
		return m, m.streamClosed()
	case streamRestartMsg:
		m.streamStopped = false
		m.ui.SetUnreachable("")
		m.events = m.cfg.Source.Watch(m.ctx)
		return m, m.waitEvent()
	case snapshotMsg:
		m.refreshing = false
		return m, m.receiveSnapshot(msg)
	case blockMsg:
		m.refreshing = false
		return m, m.receiveBlocks(msg)
	case refreshTickMsg:
		m.debounceArmed = false
		return m, m.dispatch()
	case enrichMsg:
		return m, m.receiveUsage(msg)
	case usageTickMsg:
		m.usageArmed = false
		if !m.usageDirty {
			return m, nil
		}
		m.usageDirty = false
		return m, m.publish()
	case enrichTickMsg:
		m.enrichTicking = false
		return m, m.refreshWorking()
	case retryMsg:
		m.retrying = false
		return m, m.requestSnapshot()
	case ui.JumpMsg:
		return m, m.startJump(msg.Agent)
	case jumpDoneMsg:
		m.jumping = false
		m.setJumpNotice(msg.Err)
		return m, nil
	}

	next, cmd := m.ui.Update(msg)
	m.ui = next.(ui.Model)
	return m, m.wrapQuit(cmd)
}

// wrapQuit cancels the watch when the UI decides to exit.
func (m *Model) wrapQuit(cmd tea.Cmd) tea.Cmd {
	if cmd == nil {
		return nil
	}
	return func() tea.Msg {
		msg := cmd()
		if _, ok := msg.(tea.QuitMsg); ok {
			m.cancel()
		}
		return msg
	}
}

func (m *Model) waitEvent() tea.Cmd {
	ch, ctx := m.events, m.ctx
	if ch == nil {
		return nil
	}
	return func() tea.Msg {
		select {
		case ev, ok := <-ch:
			if !ok {
				return streamClosedMsg{}
			}
			return rexEventMsg{Event: ev}
		case <-ctx.Done():
			return streamClosedMsg{}
		}
	}
}

// seenPanic is the last panic sequence the banner showed.

// streamClosed decides whether to reopen the event stream. A closed channel
// while the context is live means the watch goroutine panicked, which
// obs.Recover already logged; retry with backoff a few times, then say the
// pane is refresh-only so the quiet is visible.
func (m *Model) streamClosed() tea.Cmd {
	if m.ctx.Err() != nil || m.cfg.Source == nil {
		return nil
	}
	now := m.cfg.Now()
	if m.watchSince.IsZero() || now.Sub(m.watchSince) > watchRestartWindow {
		m.watchSince = now
		m.watchRestarts = 0
	}
	if m.watchRestarts >= watchRestartMax {
		m.streamStopped = true
		m.ui.SetUnreachable("event stream stopped; refresh only")
		return nil
	}
	m.watchRestarts++
	return tea.Tick(m.nextBackoff(), func(time.Time) tea.Msg { return streamRestartMsg{} })
}

func (m *Model) handleEvent(ev rex.Event) tea.Cmd {
	switch ev.Type {
	case rex.EventUnreachable:
		m.ui.SetUnreachable("rex unreachable")
		if m.retrying {
			return nil
		}
		m.retrying = true
		return tea.Tick(m.nextBackoff(), func(time.Time) tea.Msg { return retryMsg{} })
	case rex.EventBlockClosed:
		// Drop the cached process now; the exit is otherwise only noticed
		// after its short TTL.
		if f, ok := m.cfg.Source.(interface{ ForgetBlock(string, string) }); ok {
			f.ForgetBlock(ev.SessionID, ev.BlockID)
		}
		m.needFull = true
	case rex.EventProgramStatusChanged, rex.EventProcessChanged, rex.EventTitleChanged:
		if ev.Type == rex.EventTitleChanged {
			// A rename must not wait for the title cache TTL.
			if f, ok := m.cfg.Source.(interface{ ForgetBlock(string, string) }); ok {
				f.ForgetBlock(ev.SessionID, ev.BlockID)
			}
		}
		if ref, ok := m.refFor(ev); ok {
			m.pendingBlocks[ref] = true
			if len(m.pendingBlocks) > maxPendingBlocks {
				m.pendingBlocks = map[blockRef]bool{}
				m.needFull = true
			}
		} else {
			m.needFull = true
		}
	default:
		m.needFull = true
	}
	if m.needFull {
		// A snapshot covers every block, so named reads would be duplicate work.
		m.pendingBlocks = map[blockRef]bool{}
	}
	return m.schedule()
}

// refFor resolves a block event to a known row; unknown blocks need a snapshot
// to learn their session and tab labels.
func (m *Model) refFor(ev rex.Event) (blockRef, bool) {
	if ev.BlockID == "" {
		return blockRef{}, false
	}
	if ev.SessionID != "" {
		ref := blockRef{session: ev.SessionID, block: ev.BlockID}
		if _, ok := m.lastGood[ref]; ok {
			return ref, true
		}
	}
	for ref := range m.lastGood {
		if ref.block == ev.BlockID {
			return ref, true
		}
	}
	return blockRef{}, false
}

// schedule arms one trailing-edge debounce tick; bursts share it.
func (m *Model) schedule() tea.Cmd {
	if m.cfg.Source == nil || m.refreshing || m.debounceArmed {
		return nil
	}
	if !m.needFull && len(m.pendingBlocks) == 0 {
		return nil
	}
	m.debounceArmed = true
	return tea.Tick(eventDebounce, func(time.Time) tea.Msg { return refreshTickMsg{} })
}

// dispatch starts the pending refresh, honoring the full-snapshot rate limit.
func (m *Model) dispatch() tea.Cmd {
	if m.cfg.Source == nil || m.refreshing {
		return nil
	}
	if m.needFull {
		if wait := fullInterval - m.cfg.Now().Sub(m.lastFull); !m.lastFull.IsZero() && wait > 0 {
			m.debounceArmed = true
			return tea.Tick(wait, func(time.Time) tea.Msg { return refreshTickMsg{} })
		}
		m.needFull = false
		m.pendingBlocks = map[blockRef]bool{}
		return m.snapshotCmd()
	}
	if len(m.pendingBlocks) == 0 {
		return nil
	}
	return m.startBlockRefresh()
}

// requestSnapshot refreshes now, for the unreachable retry path.
func (m *Model) requestSnapshot() tea.Cmd {
	if m.cfg.Source == nil {
		return nil
	}
	if m.refreshing {
		m.needFull = true
		return nil
	}
	m.needFull = false
	m.pendingBlocks = map[blockRef]bool{}
	return m.snapshotCmd()
}

func (m *Model) snapshotCmd() tea.Cmd {
	if m.cfg.Source == nil {
		return nil
	}
	m.refreshing = true
	m.lastFull = m.cfg.Now()
	src, ctx := m.cfg.Source, m.ctx
	return func() (msg tea.Msg) {
		defer func() {
			if r := recover(); r != nil {
				obs.Recovered("app.snapshot", r)
			}
		}()
		agents, err := src.Snapshot(ctx)
		return snapshotMsg{Agents: agents, Err: err}
	}
}

func (m *Model) startBlockRefresh() tea.Cmd {
	jobs := make([]blockJob, 0, len(m.pendingBlocks))
	for ref := range m.pendingBlocks {
		known := m.lastGood[ref]
		jobs = append(jobs, blockJob{ref: ref, session: known.Session, tab: known.Tab})
	}
	m.pendingBlocks = map[blockRef]bool{}
	src, ok := m.cfg.Source.(blockSource)
	if !ok {
		m.needFull = true
		return m.dispatch()
	}
	m.refreshing = true
	ctx := m.ctx
	return func() tea.Msg {
		return blockMsg{Results: fetchBlocks(ctx, src, jobs)}
	}
}

type blockJob struct {
	ref     blockRef
	session string
	tab     string
}

// fetchBlocks reads named blocks with bounded concurrency; one slow block must
// not serialize the batch behind it.
func fetchBlocks(ctx context.Context, src blockSource, jobs []blockJob) []blockResult {
	results := make([]blockResult, len(jobs))
	sem := make(chan struct{}, blockWorkers)
	var wg sync.WaitGroup
	for i, job := range jobs {
		wg.Add(1)
		go func(i int, job blockJob) {
			defer wg.Done()
			defer obs.Recover("app.block_worker")
			sem <- struct{}{}
			defer func() { <-sem }()
			a, ok := src.Block(ctx, job.ref.session, job.session, job.tab, job.ref.block)
			results[i] = blockResult{Ref: job.ref, Agent: a, OK: ok}
		}(i, job)
	}
	wg.Wait()
	return results
}

func (m *Model) receiveBlocks(msg blockMsg) tea.Cmd {
	var cmds []tea.Cmd
	for _, r := range msg.Results {
		cmds = append(cmds, m.applyBlock(r))
	}
	cmds = append(cmds, m.publish(), m.schedule())
	return tea.Batch(cmds...)
}

// applyBlock replaces one row. A failed read keeps the last good row so a live
// agent does not flicker off the list between snapshots.
func (m *Model) applyBlock(r blockResult) tea.Cmd {
	if !r.OK {
		return nil
	}
	a := r.Agent
	// Block re-reads do not list windows, so keep the window a snapshot found.
	if a.WindowID == "" {
		for i := range m.base {
			if m.base[i].ID == a.ID {
				a.WindowID = m.base[i].WindowID
				break
			}
		}
	}
	a.Harness = harness.NormalizeApp(a.Harness)
	m.lastGood[r.Ref] = a
	m.recordHistory(a, m.cfg.Now())
	for i := range m.base {
		if m.base[i].ID != a.ID {
			continue
		}
		old := m.base[i]
		m.base[i] = a
		if old.PID != a.PID {
			delete(m.cache, cacheKey{id: old.ID, pid: old.PID})
		}
		if old.PID != a.PID || old.State != a.State {
			return m.enrichCmd(a)
		}
		return nil
	}
	m.base = append(m.base, a)
	return m.enrichCmd(a)
}

func (m *Model) receiveSnapshot(s snapshotMsg) tea.Cmd {
	m.retrying = false
	var cmds []tea.Cmd
	if s.Err != nil {
		cmds = append(cmds, tea.Tick(m.nextBackoff(), func(time.Time) tea.Msg { return retryMsg{} }))
		m.retrying = true
	} else {
		m.retryDelay = 0
		cmds = append(cmds, m.ingest(s.Agents)...)
	}
	// A stopped stream wins: a later successful refresh must not hide it.
	switch {
	case m.streamStopped:
		m.ui.SetUnreachable("event stream stopped; refresh only")
	case s.Err != nil:
		m.ui.SetUnreachable("rex unreachable")
	default:
		m.ui.SetUnreachable("")
	}
	cmds = append(cmds, m.schedule())
	return tea.Batch(cmds...)
}

func (m *Model) nextBackoff() time.Duration {
	switch {
	case m.retryDelay <= 0:
		m.retryDelay = m.cfg.MinBackoff
	case m.retryDelay >= m.cfg.MaxBackoff:
		m.retryDelay = m.cfg.MaxBackoff
	default:
		m.retryDelay = min(2*m.retryDelay, m.cfg.MaxBackoff)
	}
	return m.retryDelay
}

// ingest stores a snapshot, invalidates stale usage and starts lookups.
func (m *Model) ingest(agents []model.Agent) []tea.Cmd {
	prev := make(map[string]agentSig, len(m.base))
	for _, a := range m.base {
		prev[a.ID] = agentSig{pid: a.PID, state: a.State}
	}
	m.base = append([]model.Agent(nil), agents...)

	used := make(map[cacheKey]bool, len(m.base))
	lastGood := make(map[blockRef]model.Agent, len(m.base))
	now := m.cfg.Now()
	var cmds []tea.Cmd
	for i := range m.base {
		a := &m.base[i]
		a.Harness = harness.NormalizeApp(a.Harness)
		lastGood[blockRef{session: a.SessionID, block: a.ID}] = *a
		m.recordHistory(*a, now)
		key, hasPID := cacheKey{id: a.ID, pid: a.PID}, a.PID > 0
		if hasPID {
			used[key] = true
		}
		if !hasPID {
			continue
		}
		if old, ok := prev[a.ID]; ok && old == (agentSig{pid: a.PID, state: a.State}) {
			if _, cached := m.cache[key]; cached {
				continue
			}
		}
		// Keep the last usage on screen until the refresh lands; no flicker.
		cmds = append(cmds, m.enrichCmd(*a))
	}
	present := make(map[string]bool, len(m.base))
	for _, a := range m.base {
		present[a.ID] = true
	}
	for id := range m.hist {
		if !present[id] {
			delete(m.hist, id)
		}
	}
	m.lastGood = lastGood
	for key := range m.cache {
		if !used[key] {
			delete(m.cache, key)
		}
	}
	for key := range m.inflight {
		if !used[key] {
			delete(m.inflight, key)
		}
	}
	cmds = append(cmds, m.publish(), m.scheduleWorkingTick())
	return cmds
}

func (m *Model) receiveUsage(msg enrichMsg) tea.Cmd {
	delete(m.inflight, msg.Key)
	if !m.hasKey(msg.Key) {
		return nil
	}
	m.cache[msg.Key] = usage{info: msg.Info, ok: msg.OK}
	m.usageDirty = true
	return m.scheduleUsagePublish()
}

// scheduleUsagePublish arms one trailing-edge tick per result batch.
func (m *Model) scheduleUsagePublish() tea.Cmd {
	if m.usageArmed {
		obs.PublishCoalesced()
		return nil
	}
	m.usageArmed = true
	return tea.Tick(usageDebounce, func(time.Time) tea.Msg { return usageTickMsg{} })
}

func (m *Model) hasKey(key cacheKey) bool {
	for _, a := range m.base {
		if a.ID == key.id && a.PID == key.pid {
			return true
		}
	}
	return false
}

// enrichCmd reads usage off the UI goroutine, once per key at a time. A pid
// miss falls back to the pane title, which is how an agent under a multiplexer
// or in a background session is found.
func (m *Model) enrichCmd(a model.Agent) tea.Cmd {
	key := cacheKey{id: a.ID, pid: a.PID}
	if m.cfg.Lookup == nil || m.inflight[key] {
		return nil
	}
	// Only Claude indexes sessions by name; another agent must not scan it.
	byName := m.cfg.LookupName
	if byName == nil || a.Title == "" || harness.NormalizeApp(a.Harness) != "claude" {
		byName = nil
	}
	m.inflight[key] = true
	lookup := m.cfg.Lookup
	return func() (msg tea.Msg) {
		defer func() {
			if r := recover(); r != nil {
				obs.Recovered("app.lookup", r)
			}
		}()
		info, ok := lookup(key.pid)
		if byName != nil && (!ok || noUsage(info)) {
			if named, namedOK := byName("claude", a.Title); namedOK {
				info, ok = named, true
			}
		}
		return enrichMsg{Key: key, Info: info, OK: ok}
	}
}

// noUsage reports a hit that carries no measurement, such as a resumed Claude
// session whose new transcript is an empty stub. The title path can still find
// the transcript the session continues in.
func noUsage(info harness.Info) bool {
	return info.Turns == model.NA && info.CtxPct == model.NA && info.TokensIn == model.NA &&
		info.TokensOut == model.NA && info.Cache == model.NA
}

func (m *Model) refreshWorking() tea.Cmd {
	var cmds []tea.Cmd
	for _, a := range m.base {
		if a.State != model.Working || a.PID <= 0 {
			continue
		}
		cmds = append(cmds, m.enrichCmd(a))
	}
	cmds = append(cmds, m.scheduleWorkingTick())
	return tea.Batch(cmds...)
}

func (m *Model) scheduleWorkingTick() tea.Cmd {
	if m.enrichTicking || !m.hasWorking() {
		return nil
	}
	m.enrichTicking = true
	every := m.cfg.Refresh
	return tea.Tick(every, func(time.Time) tea.Msg { return enrichTickMsg{} })
}

func (m *Model) hasWorking() bool {
	for _, a := range m.base {
		if a.State == model.Working {
			return true
		}
	}
	return false
}

// recordHistory keeps one transition per real state change and mirrors changes
// into the cross-agent feed. Equal consecutive states are not transitions.
func (m *Model) recordHistory(a model.Agent, now time.Time) {
	prev := m.hist[a.ID]
	if len(prev) > 0 {
		if prev[0].state == a.State {
			return
		}
		m.activity = append([]model.Activity{{
			AgentID: model.Sanitize(a.ID),
			Tab:     ui.AgentName(a, m.cfg.Home),
			Harness: model.Sanitize(a.Harness),
			From:    prev[0].state,
			To:      a.State,
			Time:    now,
		}}, m.activity...)
		if len(m.activity) > activityDepth {
			m.activity = m.activity[:activityDepth]
		}
	}
	h := append([]historyEntry{{state: a.State, at: now}}, prev...)
	if len(h) > historyDepth {
		h = h[:historyDepth]
	}
	m.hist[a.ID] = h
}

// Activity returns the recent cross-agent state changes, newest first.
func (m *Model) Activity() []model.Activity {
	return append([]model.Activity(nil), m.activity...)
}

// publish redraws the UI and keeps the spinner alive while work continues.
func (m *Model) publish() tea.Cmd {
	obs.Publish()
	m.usageDirty = false
	m.ui.SetData(m.compose(), m.Activity())
	return m.ui.EnsureTick()
}

func (m *Model) compose() []model.Agent {
	out := append([]model.Agent(nil), m.base...)
	now := m.cfg.Now()
	for i := range out {
		a := &out[i]
		key := cacheKey{id: a.ID, pid: a.PID}
		if u, ok := m.cache[key]; ok && u.ok {
			applyUsage(a, u.info)
		}
		// Ago is relative to the frame being drawn, never baked into the ring.
		if h := m.hist[a.ID]; len(h) > 0 {
			a.History = make([]model.Transition, len(h))
			for j, e := range h {
				ago := now.Sub(e.at)
				if ago < 0 {
					ago = 0
				}
				a.History[j] = model.Transition{State: e.state, Ago: ago}
			}
		}
	}
	return out
}

func applyUsage(a *model.Agent, info harness.Info) {
	a.Model = model.Sanitize(info.Model)
	a.Effort = model.Sanitize(info.Effort)
	a.Turns = info.Turns
	a.CtxPct = info.CtxPct
	a.Approx = info.Approx
	a.TokensIn = info.TokensIn
	a.TokensOut = info.TokensOut
	a.Cache = info.Cache
}

func (m *Model) startJump(a model.Agent) tea.Cmd {
	if m.jumping {
		return nil
	}
	if m.cfg.Runner == nil {
		m.ui.SetNotice("jump unavailable")
		return nil
	}
	m.jumping = true
	f := &jump.Focuser{Runner: m.cfg.Runner}
	ctx, current := m.ctx, m.cfg.Session
	return func() (msg tea.Msg) {
		start := time.Now()
		defer func() {
			if r := recover(); r != nil {
				obs.Recovered("app.jump", r)
				msg = jumpDoneMsg{Err: errors.New("jump: internal error")}
			}
		}()
		err := f.Jump(ctx, current, a)
		obs.JumpResult(jumpClass(err), time.Since(start), err)
		return jumpDoneMsg{Err: err}
	}
}

func (m *Model) setJumpNotice(err error) {
	switch {
	case err == nil:
		m.ui.SetNotice("")
	case errors.Is(err, jump.ErrNoWindow):
		m.ui.SetNotice("no Rex window found")
	case errors.Is(err, rex.ErrUnreachable):
		m.ui.SetNotice("jump failed: rex unreachable")
	default:
		// The command and exit detail stays in the error; the pane stays short.
		m.ui.SetNotice("jump failed: rex returned an error")
	}
}

// jumpClass names a jump outcome for the log without its error text.
func jumpClass(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, jump.ErrNoWindow):
		return "no_window"
	case errors.Is(err, rex.ErrUnreachable):
		return "unreachable"
	default:
		return "failed"
	}
}
