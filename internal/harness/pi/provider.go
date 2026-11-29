// Package pi reads Pi session files for usage info.
package pi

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
	maxLine        = 1 << 20
	tailWindow     = 256 << 10
	maxModelsStore = 4 << 20
	execTimeout    = 2 * time.Second
	// maxHeadFiles bounds how many session heads one scan may read.
	maxHeadFiles = 20
	// positiveJoinTTL keeps a found session path across polls; the process
	// start time stored beside it catches pid reuse after the TTL.
	positiveJoinTTL = 30 * time.Second
	// negativeJoinTTL retries a miss often enough to notice a new session.
	negativeJoinTTL = 10 * time.Second
	// stateTTL keeps a session counter warm for a long session but drops
	// sessions no lookup has touched since.
	stateTTL = time.Hour
	// maxStates bounds memory when many sessions are seen.
	maxStates = 64
)

// Runner runs one read-only command and returns its stdout.
type Runner func(name string, args ...string) ([]byte, error)

// Provider looks up Pi sessions under one home directory.
type Provider struct {
	home   string
	run    Runner
	mu     sync.Mutex
	states map[string]*sessionState
	joins  *joins.Cache[processJoin]
	bad    int

	ctxMu    sync.Mutex
	ctxMod   time.Time
	ctxSize  int64
	windows  map[string]int64
	byID     map[string]int64
	ctxReady bool
}

// processJoin is the cwd and session file behind one pid.
type processJoin struct {
	isPi bool
	cwd  string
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
	return &Provider{home: home, run: run, states: make(map[string]*sessionState), joins: joins.New[processJoin]()}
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
func (p *Provider) Name() string { return "pi" }

// sessionState is the running counter for one Pi session file. The offset
// keeps each Lookup to the bytes appended since the last one.
type sessionState struct {
	file     os.FileInfo
	offset   int64
	partial  bool
	tail     bool
	bad      int
	turns    int
	model    string
	effort   string
	provider string
	in       int64
	out      int64
	cache    int64
	hasUsage bool
	last     int64
	at       time.Time
}

// sessionLine is the subset of one JSONL record we rely on; unknown keys and
// newer record types stay ignored.
type sessionLine struct {
	Type          string `json:"type"`
	Provider      string `json:"provider"`
	ModelID       string `json:"modelId"`
	ThinkingLevel string `json:"thinkingLevel"`
	Message       struct {
		Role          string `json:"role"`
		Model         string `json:"model"`
		Provider      string `json:"provider"`
		ThinkingLevel string `json:"thinkingLevel"`
		Usage         *usage `json:"usage"`
	} `json:"message"`
}

type usage struct {
	Input       int64 `json:"input"`
	Output      int64 `json:"output"`
	CacheRead   int64 `json:"cacheRead"`
	CacheWrite  int64 `json:"cacheWrite"`
	TotalTokens int64 `json:"totalTokens"`
}

type sessionHead struct {
	Type      string `json:"type"`
	Cwd       string `json:"cwd"`
	Timestamp string `json:"timestamp"`
}

// Lookup returns usage for the Pi session whose cwd owns pid.
func (p *Provider) Lookup(pid int) (harness.Info, bool) {
	if pid <= 0 {
		return harness.Info{}, false
	}
	j := p.processJoin(pid)
	if !j.isPi {
		return harness.Info{}, false
	}
	info := harness.Unknown()
	if j.cwd == "" || j.path == "" {
		// The agent is known even when its session file is not.
		return info, true
	}
	path := j.path

	f, err := regular.Open(path)
	if err != nil {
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
		st = &sessionState{file: fi}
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
		if w := p.contextWindow(st.provider, st.model); w > 0 {
			info.CtxPct = int((st.last*100 + w/2) / w)
		}
	}
	// Only a truncated first read misses bytes; a cwd join alone is not a marker.
	info.Approx = st.tail || st.bad > 0
	return info, true
}

// BadLines reports malformed session lines skipped so far, for diagnostics.
func (p *Provider) BadLines() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.bad
}

// Prune drops idle joins and session counters the app no longer needs.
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

// processJoin resolves pid once per TTL and caches misses too.
func (p *Provider) processJoin(pid int) processJoin {
	if j, ok := p.joins.Get(pid); ok {
		return j
	}
	var j processJoin
	var start time.Time
	if p.isPi(pid) {
		j.isPi = true
		j.cwd = p.cwd(pid)
		if j.cwd != "" {
			start = p.startTime(pid)
			j.path = p.sessionPath(j.cwd, start)
		}
	}
	ttl := negativeJoinTTL
	if j.path != "" {
		ttl = positiveJoinTTL
	}
	p.joins.Set(pid, start, j, ttl)
	return j
}

func (p *Provider) isPi(pid int) bool {
	out, err := p.run("ps", "-p", strconv.Itoa(pid), "-o", "args=")
	if err != nil {
		return false
	}
	// Only the interpreter and script path are trusted; trailing arguments can
	// contain arbitrary prompt text that mentions pi.
	fields := strings.Fields(string(out))
	for i, arg := range fields {
		if i >= 2 {
			break
		}
		if filepath.Base(arg) == "pi" || strings.Contains(arg, "pi-coding-agent") {
			return true
		}
	}
	return false
}

func (p *Provider) cwd(pid int) string {
	out, err := p.run("lsof", "-a", "-p", strconv.Itoa(pid), "-d", "cwd", "-Fn")
	if err != nil {
		return ""
	}
	for _, line := range bytes.Split(out, []byte{'\n'}) {
		line = bytes.TrimSpace(line)
		if len(line) > 1 && line[0] == 'n' {
			path := string(line[1:])
			if filepath.IsAbs(path) {
				return filepath.Clean(path)
			}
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

// sessionPath prefers the directory Pi derives from cwd, then scans the newest
// heads in case the directory encoding differs.
func (p *Provider) sessionPath(cwd string, start time.Time) string {
	root := filepath.Join(p.home, ".pi", "agent", "sessions")
	if path := p.pick(filepath.Join(root, encodeCwd(cwd)), cwd, start); path != "" {
		return path
	}
	best := ""
	var bestDelta time.Duration
	var bestTime time.Time
	for _, path := range recent.Files(root, ".jsonl", maxHeadFiles) {
		head, ok := readHead(path)
		if !ok || head.Cwd != cwd {
			continue
		}
		ts, ok := headTime(head)
		if !ok {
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

func (p *Provider) pick(dir, cwd string, start time.Time) string {
	best := ""
	var bestDelta time.Duration
	var bestTime time.Time
	for _, path := range recent.Files(dir, ".jsonl", maxHeadFiles) {
		head, ok := readHead(path)
		if !ok || head.Cwd != cwd {
			continue
		}
		ts, ok := headTime(head)
		if !ok {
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

func readHead(path string) (sessionHead, bool) {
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
	if err := json.Unmarshal(bytes.TrimSpace(line), &head); err != nil || head.Type != "session" {
		return head, false
	}
	return head, head.Cwd != ""
}

func headTime(head sessionHead) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339Nano, head.Timestamp)
	return t, err == nil
}

// encodeCwd mirrors Pi's session directory name for a cwd.
func encodeCwd(cwd string) string {
	c := strings.TrimPrefix(filepath.Clean(cwd), string(filepath.Separator))
	c = strings.NewReplacer("/", "-", `\`, "-", ":", "-").Replace(c)
	return "--" + c + "--"
}

func (p *Provider) contextWindow(provider, modelName string) int64 {
	if modelName == "" {
		return 0
	}
	path := filepath.Join(p.home, ".pi", "agent", "models-store.json")
	fi, err := regular.Stat(path)
	if err != nil {
		return 0
	}
	p.ctxMu.Lock()
	defer p.ctxMu.Unlock()
	if !p.ctxReady || !fi.ModTime().Equal(p.ctxMod) || fi.Size() != p.ctxSize {
		p.windows, p.byID = readModelsStore(path)
		p.ctxMod, p.ctxSize, p.ctxReady = fi.ModTime(), fi.Size(), true
	}
	if provider != "" {
		if w := p.windows[provider+"\x00"+modelName]; w > 0 {
			return w
		}
	}
	return p.byID[modelName]
}

func readModelsStore(path string) (map[string]int64, map[string]int64) {
	windows := make(map[string]int64)
	byID := make(map[string]int64)
	f, err := regular.Open(path)
	if err != nil {
		return windows, byID
	}
	defer f.Close()
	var raw map[string]json.RawMessage
	if err := json.NewDecoder(io.LimitReader(f, maxModelsStore)).Decode(&raw); err != nil {
		return windows, byID
	}
	for provider, data := range raw {
		var entry struct {
			Models []struct {
				ID            string `json:"id"`
				ContextWindow int64  `json:"contextWindow"`
			} `json:"models"`
		}
		if err := json.Unmarshal(data, &entry); err != nil {
			continue
		}
		for _, m := range entry.Models {
			if m.ID == "" || m.ContextWindow <= 0 {
				continue
			}
			windows[provider+"\x00"+m.ID] = m.ContextWindow
			if _, ok := byID[m.ID]; !ok {
				byID[m.ID] = m.ContextWindow
			}
		}
	}
	return windows, byID
}

// consume reads complete lines from st.offset to size and advances the offset.
func (p *Provider) consume(f *os.File, st *sessionState, size int64) error {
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
			break
		}
		st.offset += n
		p.apply(st, line)
	}
	return nil
}

func (p *Provider) apply(st *sessionState, line []byte) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return
	}
	var l sessionLine
	if err := json.Unmarshal(line, &l); err != nil {
		st.bad++
		p.bad++
		return
	}
	switch l.Type {
	case "model_change":
		if m := model.Sanitize(l.ModelID); m != "" {
			st.model = m
		}
		if provider := model.Sanitize(l.Provider); provider != "" {
			st.provider = provider
		}
	case "thinking_level_change":
		if e := model.Sanitize(l.ThinkingLevel); e != "" {
			st.effort = e
		}
	case "message":
		switch l.Message.Role {
		case "user":
			st.turns++
		case "assistant":
			if m := model.Sanitize(l.Message.Model); m != "" {
				st.model = m
			}
			if provider := model.Sanitize(l.Message.Provider); provider != "" {
				st.provider = provider
			}
			if e := model.Sanitize(l.Message.ThinkingLevel); e != "" {
				st.effort = e
			}
			if u := l.Message.Usage; u != nil {
				st.in += u.Input
				st.out += u.Output
				st.cache += u.CacheRead + u.CacheWrite
				if u.TotalTokens > 0 {
					st.last = u.TotalTokens
				}
				st.hasUsage = true
			}
		}
	}
}

func defaultRunner(name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), execTimeout)
	defer cancel()
	return exec.CommandContext(ctx, name, args...).Output()
}
