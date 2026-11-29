// Package codex reads Codex rollout files for usage info.
package codex

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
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
	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/obs"
)

const (
	// maxLine caps one untrusted JSONL record.
	maxLine = 1 << 20
	// tailWindow bounds the first read of an already large rollout.
	tailWindow = 256 << 10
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
	maxStates = 64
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
	bad    int
}

type rolloutJoin struct {
	path   string
	approx bool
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

// rolloutState is the running counter for one rollout file. The offset keeps
// each Lookup to the bytes appended since the last one.
type rolloutState struct {
	file     os.FileInfo
	offset   int64
	partial  bool
	tail     bool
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
	path, heuristic := p.rolloutPath(pid)
	if path == "" {
		return harness.Info{}, false
	}

	info := harness.Unknown()
	f, err := regular.Open(path)
	if err != nil {
		// The session is known even when its file is not readable yet.
		return info, true
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return info, true
	}

	// Open outside the mutex: a slow filesystem must not serialize lookups.
	p.mu.Lock()
	defer p.mu.Unlock()

	st := p.states[path]
	if st == nil || !os.SameFile(st.file, fi) || fi.Size() < st.offset {
		p.pruneStatesLocked()
		st = &rolloutState{file: fi}
		if fi.Size() > tailWindow {
			st.offset = fi.Size() - tailWindow
			st.partial = true
			st.tail = true
		}
		p.states[path] = st
	}
	st.at = time.Now()
	if err := p.consume(f, st, fi.Size()); err != nil {
		return info, true
	}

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
	info.Approx = heuristic || st.tail || st.bad > 0
	return info, true
}

// BadLines reports malformed rollout lines skipped so far, for diagnostics.
func (p *Provider) BadLines() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.bad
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
	for len(p.states) > maxStates {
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
// cwd match near the process start, which is why that path is marked Approx.
func (p *Provider) rolloutPath(pid int) (string, bool) {
	if j, ok := p.joins.Get(pid); ok {
		return j.path, j.approx
	}
	path, approx, start := p.resolveRollout(pid)
	ttl := negativeJoinTTL
	if path != "" {
		ttl = positiveJoinTTL
	}
	p.joins.Set(pid, start, rolloutJoin{path: path, approx: approx}, ttl)
	return path, approx
}

func (p *Provider) resolveRollout(pid int) (string, bool, time.Time) {
	if path := p.openRollout(pid); path != "" {
		return path, false, p.startTime(pid)
	}
	if !p.isCodex(pid) {
		return "", false, time.Time{}
	}
	start := p.startTime(pid)
	cwd := p.cwd(pid)
	if cwd == "" {
		return "", false, start
	}
	path := p.findByCwd(cwd, start)
	return path, path != "", start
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

// consume reads complete lines from st.offset to size and advances the offset.
func (p *Provider) consume(f *os.File, st *rolloutState, size int64) error {
	if st.offset >= size && !st.partial {
		// Nothing new: skip the seek and the reader's 64 KB buffer.
		return nil
	}
	if _, err := f.Seek(st.offset, io.SeekStart); err != nil {
		return err
	}
	br := bufio.NewReaderSize(f, 64<<10)

	if st.partial {
		st.partial = false
		atBoundary := false
		if st.offset > 0 {
			var prev [1]byte
			if _, err := f.ReadAt(prev[:], st.offset-1); err == nil && prev[0] == '\n' {
				atBoundary = true
			}
		}
		if !atBoundary {
			_, n, err := lines.Read(br, maxLine)
			obs.HarnessBytes(n)
			switch {
			case errors.Is(err, lines.ErrTooLong):
				st.offset += n
				st.bad++
				p.bad++
			case err != nil:
				// The tail starts mid-line and the file ends there: drop it.
				st.offset = size
				return nil
			default:
				st.offset += n
			}
		}
	}

	for st.offset < size {
		line, n, err := lines.Read(br, maxLine)
		obs.HarnessBytes(n)
		if errors.Is(err, lines.ErrTooLong) {
			st.offset += n
			st.bad++
			p.bad++
			continue
		}
		if err != nil {
			// An unterminated line stays unread until it is complete.
			break
		}
		st.offset += n
		p.apply(st, line)
	}
	return nil
}

func (p *Provider) apply(st *rolloutState, line []byte) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return
	}
	var l rolloutLine
	if err := json.Unmarshal(line, &l); err != nil {
		st.bad++
		p.bad++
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
