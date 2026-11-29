// Package codex reads Codex rollout files for usage info.
package codex

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nchandar/rex-agent-status/internal/harness"
	"github.com/nchandar/rex-agent-status/internal/harness/joins"
	"github.com/nchandar/rex-agent-status/internal/harness/lines"
	"github.com/nchandar/rex-agent-status/internal/harness/recent"
	"github.com/nchandar/rex-agent-status/internal/harness/regular"
	"github.com/nchandar/rex-agent-status/internal/harness/stream"
	"github.com/nchandar/rex-agent-status/internal/model"
)

const (
	// maxLine skips a hostile record over 8 MiB instead of buffering it.
	maxLine = 8 << 20
	// execTimeout keeps lsof and ps from stalling a UI poll.
	execTimeout = 2 * time.Second
	// negativeJoinTTL keeps a non-session codex process from paying for lsof on
	// every poll while still noticing a rollout that appears seconds later.
	negativeJoinTTL = 10 * time.Second
	// positiveJoinTTL refreshes a found rollout often enough to catch pid reuse.
	positiveJoinTTL = 30 * time.Second
	// maxHeadFiles bounds how many rollout heads one scan may read.
	maxHeadFiles = 20
	// stateTTL keeps a rollout counter warm for a long session but drops
	// sessions no lookup has touched since.
	stateTTL = time.Hour
	// maxStates bounds memory when many rollouts are seen.
	maxStates = 32
	// scanBudget bounds one Lookup so a huge first scan resumes next refresh.
	scanBudget = 200 * time.Millisecond
	// maxScan freezes the counters of a rollout beyond this many bytes.
	maxScan = 512 << 20
)

// Runner runs one read-only command and returns its stdout.
type Runner func(name string, args ...string) ([]byte, error)

// Provider looks up Codex rollouts under one home directory.
type Provider struct {
	home   string
	run    Runner
	mu     sync.Mutex
	states map[string]*rolloutState
	joins  *joins.Cache[rolloutJoin]
}

type rolloutJoin struct {
	path string
}

// New returns a provider rooted at home, which tests point at a temp dir.
func New(home string) *Provider {
	return NewWithRunner(home, defaultRunner)
}

// NewWithRunner returns a provider that uses run for lsof and ps.
func NewWithRunner(home string, run Runner) *Provider {
	if run == nil {
		run = defaultRunner
	}
	return &Provider{
		home:   home,
		run:    run,
		states: make(map[string]*rolloutState),
		joins:  joins.New[rolloutJoin](),
	}
}

// Register at import so a wiring package only imports adapters for their init.
func init() {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	harness.Register(New(home))
}

// Name identifies the adapter.
func (p *Provider) Name() string { return "codex" }

// rolloutState is the running counter for one rollout file. The stream state
// keeps each Lookup to the bytes appended since the last one.
type rolloutState struct {
	scan     stream.State
	bad      int
	turns    int
	model    string
	effort   string
	in       int64
	out      int64
	cache    int64
	hasUsage bool
	last     int64
	window   int64
	hasLast  bool
	at       time.Time
}

// rolloutLine is the subset of one JSONL record we rely on; unknown keys and
// newer record types stay ignored.
type rolloutLine struct {
	Type    string `json:"type"`
	Payload struct {
		Type   string     `json:"type"`
		Model  string     `json:"model"`
		Effort string     `json:"effort"`
		Info   *tokenInfo `json:"info"`
	} `json:"payload"`
}

type tokenInfo struct {
	Total  *usage `json:"total_token_usage"`
	Last   *usage `json:"last_token_usage"`
	Window int64  `json:"model_context_window"`
}

type usage struct {
	Input       int64 `json:"input_tokens"`
	Cached      int64 `json:"cached_input_tokens"`
	CacheWrite  int64 `json:"cache_write_input_tokens"`
	Output      int64 `json:"output_tokens"`
	TotalTokens int64 `json:"total_tokens"`
}

type sessionHead struct {
	Type    string `json:"type"`
	Payload struct {
		Cwd       string `json:"cwd"`
		Timestamp string `json:"timestamp"`
	} `json:"payload"`
}

// Lookup returns usage for the Codex rollout behind pid.
func (p *Provider) Lookup(pid int) (harness.Info, bool) {
	if pid <= 0 {
		return harness.Info{}, false
	}
	path := p.rolloutPath(pid)
	if path == "" {
		return harness.Info{}, false
	}

	info := harness.Unknown()
	fi, err := regular.Stat(path)
	if err != nil {
		// The session is known even when its file is not readable yet.
		return info, true
	}

	p.mu.Lock()
	defer p.mu.Unlock()

	st := p.states[path]
	if st == nil {
		p.pruneStatesLocked()
		st = &rolloutState{}
		p.states[path] = st
	}
	st.at = time.Now()
	// An unchanged file costs no open and no read.
	if st.scan.Stable(fi) && st.scan.Done() {
		return st.info(), true
	}

	f, err := regular.Open(path)
	if err != nil {
		return info, true
	}
	defer f.Close()
	reset, err := st.scan.Prepare(f, fi)
	if err != nil {
		return info, true
	}
	if reset {
		st.reset()
	}
	if err := st.scan.Read(f, fi, stream.Limits{Budget: scanBudget, MaxScan: maxScan, MaxLine: maxLine, OnSkip: func() {
		st.bad++
	}}, st.apply); err != nil {
		return info, true
	}
	return st.info(), true
}

// info reports the counters seen so far. Codex token_count events carry
// cumulative totals, so the last one read is the exact total.
func (st *rolloutState) info() harness.Info {
	info := harness.Unknown()
	info.Model = st.model
	info.Effort = st.effort
	info.Turns = st.turns
	if st.hasUsage {
		info.TokensIn = st.in
		info.TokensOut = st.out
		info.Cache = st.cache
	}
	if st.hasLast && st.window > 0 {
		info.CtxPct = int((st.last*100 + st.window/2) / st.window)
	}
	// A fully scanned rollout is exact; only a partial scan or the hard cap can
	// have missed bytes.
	info.Approx = !st.scan.Complete() || st.scan.Capped()
	return info
}

// reset drops the counters a rewritten rollout no longer earns.
func (st *rolloutState) reset() {
	st.bad, st.turns = 0, 0
	st.model, st.effort = "", ""
	st.in, st.out, st.cache, st.last, st.window = 0, 0, 0, 0, 0
	st.hasUsage, st.hasLast = false, false
}

// BadLines reports rollout lines skipped so far, for diagnostics.
func (p *Provider) BadLines() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, st := range p.states {
		n += st.bad
	}
	return n
}

// Prune drops idle joins and rollout counters the app no longer needs.
func (p *Provider) Prune() {
	p.joins.Prune()
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pruneStatesLocked()
}

// pruneStatesLocked enforces the idle TTL and the size cap; the caller holds mu.
func (p *Provider) pruneStatesLocked() {
	now := time.Now()
	for path, st := range p.states {
		if now.Sub(st.at) > stateTTL {
			delete(p.states, path)
		}
	}
	for len(p.states) >= maxStates {
		oldest := ""
		var oldestAt time.Time
		for path, st := range p.states {
			if oldest == "" || st.at.Before(oldestAt) {
				oldest, oldestAt = path, st.at
			}
		}
		delete(p.states, oldest)
	}
}

// rolloutPath prefers the file the process holds open, then falls back to a
// cwd match near the process start.
func (p *Provider) rolloutPath(pid int) string {
	if j, ok := p.joins.Get(pid); ok {
		return j.path
	}
	path, start := p.resolveRollout(pid)
	ttl := negativeJoinTTL
	if path != "" {
		ttl = positiveJoinTTL
	}
	p.joins.Set(pid, start, rolloutJoin{path: path}, ttl)
	return path
}

func (p *Provider) resolveRollout(pid int) (string, time.Time) {
	if path := p.openRollout(pid); path != "" {
		return path, p.startTime(pid)
	}
	if !p.isCodex(pid) {
		return "", time.Time{}
	}
	start := p.startTime(pid)
	cwd := p.cwd(pid)
	if cwd == "" {
		return "", start
	}
	return p.findByCwd(cwd, start), start
}

func (p *Provider) openRollout(pid int) string {
	out, err := p.run("lsof", "-p", strconv.Itoa(pid), "-Fn")
	if err != nil {
		return ""
	}
	best := ""
	var bestMod time.Time
	for _, path := range lsofPaths(out) {
		if !p.validRollout(path) {
			continue
		}
		fi, err := regular.Stat(path)
		if err != nil {
			continue
		}
		if best == "" || fi.ModTime().After(bestMod) {
			best, bestMod = path, fi.ModTime()
		}
	}
	return best
}

func (p *Provider) isCodex(pid int) bool {
	out, err := p.run("ps", "-p", strconv.Itoa(pid), "-o", "comm=")
	if err != nil {
		return false
	}
	base := strings.ToLower(filepath.Base(strings.TrimSpace(string(out))))
	return strings.Contains(base, "codex")
}

func (p *Provider) cwd(pid int) string {
	out, err := p.run("lsof", "-a", "-p", strconv.Itoa(pid), "-d", "cwd", "-Fn")
	if err != nil {
		return ""
	}
	for _, path := range lsofPaths(out) {
		if filepath.IsAbs(path) {
			return filepath.Clean(path)
		}
	}
	return ""
}

func (p *Provider) startTime(pid int) time.Time {
	out, err := p.run("ps", "-p", strconv.Itoa(pid), "-o", "lstart=")
	if err != nil {
		return time.Time{}
	}
	t, err := time.ParseInLocation("Mon Jan _2 15:04:05 2006", strings.TrimSpace(string(out)), time.Local)
	if err != nil {
		return time.Time{}
	}
	return t
}

func (p *Provider) validRollout(path string) bool {
	if !filepath.IsAbs(path) {
		return false
	}
	base := filepath.Base(path)
	if !strings.HasPrefix(base, "rollout-") || !strings.HasSuffix(base, ".jsonl") {
		return false
	}
	root := filepath.Join(p.home, ".codex", "sessions")
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}
	_, err = regular.Stat(path)
	return err == nil
}

// findByCwd picks the rollout whose session start is closest to start. It
// tries the start day first so a deep history is not walked on every poll.
func (p *Provider) findByCwd(cwd string, start time.Time) string {
	root := filepath.Join(p.home, ".codex", "sessions")
	if start.IsZero() {
		return p.searchDir(root, cwd, start)
	}
	local := start.Local()
	day := filepath.Join(root, local.Format("2006"), local.Format("01"), local.Format("02"))
	if best := p.searchDir(day, cwd, start); best != "" {
		return best
	}
	utc := start.UTC()
	utcDay := filepath.Join(root, utc.Format("2006"), utc.Format("01"), utc.Format("02"))
	if utcDay != day {
		if best := p.searchDir(utcDay, cwd, start); best != "" {
			return best
		}
	}
	// A resumed session can live under an older date directory.
	return p.searchDir(root, cwd, start)
}

func (p *Provider) searchDir(dir, cwd string, start time.Time) string {
	best := ""
	var bestDelta time.Duration
	var bestTime time.Time
	for _, path := range recent.Files(dir, ".jsonl", maxHeadFiles) {
		base := filepath.Base(path)
		if !strings.HasPrefix(base, "rollout-") {
			continue
		}
		head, ok := readSessionHead(path)
		if !ok || head.Payload.Cwd != cwd {
			continue
		}
		ts, err := time.Parse(time.RFC3339Nano, head.Payload.Timestamp)
		if err != nil {
			continue
		}
		if !start.IsZero() {
			delta := ts.Sub(start)
			if delta < 0 {
				delta = -delta
			}
			if best == "" || delta < bestDelta {
				best, bestDelta, bestTime = path, delta, ts
			}
			continue
		}
		if best == "" || ts.After(bestTime) {
			best, bestTime = path, ts
		}
	}
	return best
}

func readSessionHead(path string) (sessionHead, bool) {
	var head sessionHead
	f, err := regular.Open(path)
	if err != nil {
		return head, false
	}
	defer f.Close()
	line, _, err := lines.Read(bufio.NewReaderSize(f, 64<<10), maxLine)
	if err != nil {
		return head, false
	}
	if err := json.Unmarshal(bytes.TrimSpace(line), &head); err != nil || head.Type != "session_meta" {
		return head, false
	}
	return head, head.Payload.Cwd != ""
}

func lsofPaths(out []byte) []string {
	var paths []string
	for _, line := range bytes.Split(out, []byte{'\n'}) {
		line = bytes.TrimSpace(line)
		if len(line) > 1 && line[0] == 'n' {
			paths = append(paths, string(line[1:]))
		}
	}
	return paths
}

// apply counts one complete rollout line.
func (st *rolloutState) apply(line []byte) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return
	}
	var l rolloutLine
	if err := json.Unmarshal(line, &l); err != nil {
		st.bad++
		return
	}
	switch l.Type {
	case "turn_context":
		st.turns++
		if m := model.Sanitize(l.Payload.Model); m != "" {
			st.model = m
		}
		if e := model.Sanitize(l.Payload.Effort); e != "" {
			st.effort = e
		}
	case "event_msg":
		if l.Payload.Type != "token_count" || l.Payload.Info == nil {
			return
		}
		info := l.Payload.Info
		if u := info.Total; u != nil {
			st.in = u.Input
			st.out = u.Output
			st.cache = u.Cached + u.CacheWrite
			st.hasUsage = true
		}
		if u := info.Last; u != nil {
			st.last = u.TotalTokens
			st.window = info.Window
			st.hasLast = true
		}
	}
}

func defaultRunner(name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), execTimeout)
	defer cancel()
	return exec.CommandContext(ctx, name, args...).Output()
}
