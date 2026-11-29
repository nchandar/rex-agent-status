package rex

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/obs"
)

// agentNames is the process-name fallback for agents that emit no program
// status. A bare node process is a dev server or a wrapper, not an agent; Pi
// rows come from its program_status app instead.
var agentNames = map[string]bool{
	"claude": true, "claude-code": true, "codex": true,
	"opencode": true, "pi": true,
}

const (
	// processTTL is short so a cd shows up on the next event without a rex
	// process call on every snapshot.
	processTTL = 5 * time.Second
	// titleTTL keeps a title read off every snapshot; a rename event clears it.
	titleTTL = 5 * time.Second
	// maxTitleRunes bounds the pane title the card draws.
	maxTitleRunes = 200
	// snapshotWorkers bounds rex calls in flight: one CLI spawn costs about
	// 10 ms, so a serial snapshot of 20 sessions and 100 blocks takes seconds.
	snapshotWorkers = 6
)

type cachedProcess struct {
	info processInfo
	at   time.Time
}

type cachedTitle struct {
	title string
	at    time.Time
}

// sessionPlan is one session's block list read, kept in Rex's order.
type sessionPlan struct {
	sessionID string
	session   string
	blocks    []string
	labels    map[string]string
	windows   map[string]string
	ok        bool
}

// blockTarget is one block to read after every session has been listed.
type blockTarget struct {
	sessionID string
	session   string
	tab       string
	windowID  string
	block     string
}

// Snapshot lists every agent Rex knows about. A block that closes mid-read is
// skipped, so one closing tab cannot fail the whole refresh.
func (c *Client) Snapshot(ctx context.Context) (result []model.Agent, err error) {
	start := time.Now()
	sessions, blocks := 0, 0
	defer func() {
		obs.SnapshotDone(sessions, blocks, len(result), time.Since(start), err)
		if err == nil {
			c.logCache()
		}
	}()
	var ls lsResponse
	if err := c.query(ctx, &ls, "ls", "--json"); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrUnreachable, err)
	}
	sessions = len(ls.Sessions)
	plans := make([]sessionPlan, len(ls.Sessions))
	runBounded(ctx, len(plans), snapshotWorkers, func(i int) {
		s := ls.Sessions[i]
		blocks, labels, windows, err := c.sessionBlocks(ctx, s.SessionID)
		if err != nil {
			return
		}
		plans[i] = sessionPlan{
			sessionID: s.SessionID,
			session:   model.Sanitize(s.Label),
			blocks:    blocks,
			labels:    labels,
			windows:   windows,
			ok:        true,
		}
	})

	read := 0
	var targets []blockTarget
	for _, p := range plans {
		if !p.ok {
			continue
		}
		read++
		for _, b := range p.blocks {
			targets = append(targets, blockTarget{
				sessionID: p.sessionID,
				session:   p.session,
				tab:       p.labels[b],
				windowID:  p.windows[b],
				block:     b,
			})
		}
	}
	if len(ls.Sessions) > 0 && read == 0 {
		return nil, fmt.Errorf("%w: no session could be read", ErrUnreachable)
	}
	blocks = len(targets)

	agents := make([]model.Agent, len(targets))
	found := make([]bool, len(targets))
	now := c.cfg.Now()
	runBounded(ctx, len(targets), snapshotWorkers, func(i int) {
		t := targets[i]
		agents[i], found[i] = c.blockAgent(ctx, t.sessionID, t.session, t.tab, t.windowID, t.block, now)
	})
	result = make([]model.Agent, 0, len(targets))
	for i, a := range agents {
		if found[i] {
			result = append(result, a)
		}
	}
	return result, nil
}

// logCache reports the per-client cache sizes at debug level.
func (c *Client) logCache() {
	if !obs.Enabled(obs.LevelDebug) {
		return
	}
	c.mu.Lock()
	procs, branches := len(c.procs), len(c.branches)
	c.mu.Unlock()
	obs.Debug("rex.cache", obs.Int("procs", procs), obs.Int("branches", branches))
}

// runBounded calls fn for 0..n-1 with at most workers running at once. A
// cancelled context stops new work; in-flight calls see the same context.
func runBounded(ctx context.Context, n, workers int, fn func(int)) {
	if n <= 0 {
		return
	}
	if workers < 1 {
		workers = 1
	}
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			defer obs.Recover("rex.snapshot_worker")
			sem <- struct{}{}
			defer func() { <-sem }()
			if ctx.Err() != nil {
				return
			}
			fn(i)
		}(i)
	}
	wg.Wait()
}

func (c *Client) sessionBlocks(ctx context.Context, sessionID string) ([]string, map[string]string, map[string]string, error) {
	var bl blockList
	if err := c.query(ctx, &bl, "block", "ls", "-s", sessionID, "--json"); err != nil {
		return nil, nil, nil, err
	}
	blocks := make([]string, 0, len(bl.Blocks))
	for _, b := range bl.Blocks {
		blocks = append(blocks, b.BlockID)
	}
	labels := map[string]string{}
	windows := map[string]string{}
	var wl windowList
	if err := c.query(ctx, &wl, "window", "ls", "-s", sessionID, "--json"); err == nil {
		for _, w := range wl.Windows {
			for _, l := range w.Layers {
				for _, b := range l.Blocks {
					labels[b.BlockID] = w.Label
					windows[b.BlockID] = w.WindowID
				}
			}
		}
	}
	return blocks, labels, windows, nil
}

func (c *Client) blockAgent(ctx context.Context, sessionID, session, tab, windowID, blockID string, now time.Time) (model.Agent, bool) {
	var ps programStatus
	if err := c.query(ctx, &ps, "block", "call", "-s", sessionID, "--block", blockID, "program_status", "--timeout", "3s"); err == nil {
		if rec, ok := pickRecord(ps.Records); ok {
			if harness := firstNonEmpty(rec.EffectiveApp, rec.App); harness != "" {
				a := model.Agent{
					ID:          model.Sanitize(blockID),
					PID:         rec.Owner.PID,
					SessionID:   model.Sanitize(sessionID),
					Session:     session,
					Tab:         model.Sanitize(tab),
					WindowLabel: model.Sanitize(tab),
					Title:       c.title(ctx, sessionID, blockID, now),
					Harness:     model.Sanitize(harness),
					State:       parseState(rec.State),
					Age:         parseAge(now, rec.UpdatedAt),
					Doing:       model.Sanitize(rec.Title),
					Turns:       model.NA,
					CtxPct:      model.NA,
					TokensIn:    model.NA,
					TokensOut:   model.NA,
					Cache:       model.NA,
					WindowID:    model.Sanitize(windowID),
				}
				// program_status has no cwd, so the detail card needs process too.
				if pi, ok := c.process(ctx, sessionID, blockID, now); ok {
					a.Cwd = model.Sanitize(pi.Foreground.Cwd)
					a.CwdRaw = pi.Foreground.Cwd
				}
				a.Branch = c.branch(ctx, a.CwdRaw, now)
				return a, true
			}
		}
	}
	pi, ok := c.process(ctx, sessionID, blockID, now)
	if !ok {
		return model.Agent{}, false
	}
	name := pi.Foreground.Name
	if !agentNames[strings.ToLower(name)] {
		return model.Agent{}, false
	}
	a := model.Agent{
		ID:          model.Sanitize(blockID),
		PID:         pi.Foreground.PID,
		SessionID:   model.Sanitize(sessionID),
		Session:     session,
		Tab:         model.Sanitize(tab),
		WindowLabel: model.Sanitize(tab),
		Title:       c.title(ctx, sessionID, blockID, now),
		Harness:     name,
		State:       model.Unknown,
		Cwd:         model.Sanitize(pi.Foreground.Cwd),
		CwdRaw:      pi.Foreground.Cwd,
		Turns:       model.NA,
		CtxPct:      model.NA,
		TokensIn:    model.NA,
		TokensOut:   model.NA,
		Cache:       model.NA,
		WindowID:    model.Sanitize(windowID),
	}
	a.Branch = c.branch(ctx, a.CwdRaw, now)
	return a, true
}

// blockTitle is the terminal title method's reply.
type blockTitle struct {
	Title string `json:"title"`
}

// title reads the pane's terminal title, cached per block. A failed read is
// not cached so a later event can recover; an empty title is a valid answer.
func (c *Client) title(ctx context.Context, sessionID, blockID string, now time.Time) string {
	key := sessionID + "\x00" + blockID
	c.mu.Lock()
	if e, ok := c.titles[key]; ok && fresh(now, e.at, titleTTL) {
		c.mu.Unlock()
		return e.title
	}
	c.mu.Unlock()

	var bt blockTitle
	if err := c.query(ctx, &bt, "block", "call", "-s", sessionID, "--block", blockID, "title", "--timeout", "3s"); err != nil {
		return ""
	}
	title := clipTitle(bt.Title)
	c.mu.Lock()
	pruneTitles(c.titles, now)
	c.titles[key] = cachedTitle{title: title, at: now}
	c.mu.Unlock()
	return title
}

// clipTitle sanitizes untrusted pane text and bounds it to maxTitleRunes so a
// hostile program cannot make every frame expensive.
func clipTitle(s string) string {
	s = model.Sanitize(s)
	r := []rune(s)
	if len(r) <= maxTitleRunes {
		return s
	}
	return string(r[:maxTitleRunes-1]) + "…"
}

// process reads the block's foreground process, cached per block so the cwd
// does not cost a rex call on every snapshot. Failures are not cached so a
// process fallback row can recover on the next refresh.
func (c *Client) process(ctx context.Context, sessionID, blockID string, now time.Time) (processInfo, bool) {
	key := sessionID + "\x00" + blockID
	c.mu.Lock()
	if e, ok := c.procs[key]; ok && fresh(now, e.at, processTTL) {
		c.mu.Unlock()
		obs.CacheHit()
		return e.info, true
	}
	c.mu.Unlock()
	obs.CacheMiss()

	var pi processInfo
	if err := c.query(ctx, &pi, "block", "call", "-s", sessionID, "--block", blockID, "process", "--timeout", "3s"); err != nil {
		return processInfo{}, false
	}
	pi.Foreground.Name = model.Sanitize(pi.Foreground.Name)
	c.mu.Lock()
	pruneProcs(c.procs, now)
	c.procs[key] = cachedProcess{info: pi, at: now}
	c.mu.Unlock()
	return pi, true
}

// pickRecord prefers the block-level record (empty id); child program records
// name their own id and are not the block's foreground agent.
func pickRecord(rs []statusRecord) (statusRecord, bool) {
	for _, r := range rs {
		if r.ID == "" {
			return r, true
		}
	}
	if len(rs) > 0 {
		return rs[0], true
	}
	return statusRecord{}, false
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}
