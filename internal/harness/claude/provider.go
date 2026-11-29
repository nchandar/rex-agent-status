// Package claude reads Claude Code's own session files for usage info.
package claude

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nchandar/rex-agent-status/internal/harness"
	"github.com/nchandar/rex-agent-status/internal/harness/lines"
	"github.com/nchandar/rex-agent-status/internal/harness/regular"
	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/obs"
)

const (
	// maxSessionFile caps the untrusted pid file read.
	maxSessionFile = 64 << 10
	// tailWindow bounds the first read of an already large transcript.
	tailWindow = 256 << 10
	// maxSeenIDs bounds per-transcript dedupe; Claude repeats a message's id
	// only on adjacent content-block lines.
	maxSeenIDs = 256
	// maxLine caps one untrusted transcript record.
	maxLine = 1 << 20
	// maxContinuations bounds a continued-in chain before it could loop.
	maxContinuations = 4
	// stateTTL keeps a transcript counter warm for a long session but drops
	// sessions no lookup has touched since.
	stateTTL = time.Hour
	// maxStates bounds memory when many transcripts are seen.
	maxStates = 64
)

type continuedEntry struct {
	size, mod int64
	target    string
}

// Provider looks up Claude Code sessions under one home directory.
type Provider struct {
	home   string
	mu     sync.Mutex
	states map[string]*transcriptState
	bad    int

	contMu sync.Mutex
	cont   map[string]continuedEntry
}

// New returns a provider rooted at home, which tests point at a temp dir.
func New(home string) *Provider {
	return &Provider{home: home, states: make(map[string]*transcriptState), cont: make(map[string]continuedEntry)}
}

// Register at import so a wiring package only imports adapters for their init.
func init() {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	harness.Register(New(home))
}

// transcriptState is the running counter for one transcript file. The offset
// keeps each Lookup to the bytes appended since the last one.
type transcriptState struct {
	file        os.FileInfo
	offset      int64
	skipPartial bool
	tail        bool
	bad         int
	turns       int
	in          int64
	out         int64
	cache       int64
	model       string
	ctx         int64
	hasCtx      bool
	hasUsage    bool
	seen        map[string]struct{}
	seenOrder   []string
	at          time.Time
}

// Name identifies the adapter.
func (p *Provider) Name() string { return "claude" }

// sessionFile is the subset of ~/.claude/sessions/<pid>.json we rely on;
// unknown keys stay ignored so a newer Claude version still works.
type sessionFile struct {
	PID       int    `json:"pid"`
	SessionID string `json:"sessionId"`
	Cwd       string `json:"cwd"`
	Name      string `json:"name"`
	ProcStart string `json:"procStart"`
}

// transcriptLine is one JSONL record; unknown keys are ignored.
type transcriptLine struct {
	Type        string `json:"type"`
	ContinuedIn string `json:"continuedInSessionId"`
	Message     struct {
		ID      string          `json:"id"`
		Model   string          `json:"model"`
		Content json.RawMessage `json:"content"`
		Usage   struct {
			InputTokens         int64 `json:"input_tokens"`
			OutputTokens        int64 `json:"output_tokens"`
			CacheReadTokens     int64 `json:"cache_read_input_tokens"`
			CacheCreationTokens int64 `json:"cache_creation_input_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

// Lookup returns usage for the Claude session whose pid file owns pid.
func (p *Provider) Lookup(pid int) (harness.Info, bool) {
	if pid <= 0 {
		return harness.Info{}, false
	}
	sf, err := readSession(p.home, pid)
	if err != nil || !sessionShape(sf) {
		return harness.Info{}, false
	}
	if sf.PID != 0 && sf.PID != pid {
		return harness.Info{}, false
	}
	return p.usage(sf)
}

// sessionShape rejects anything that could send a read outside the sessions
// dir, for both the pid file and the name scan.
func sessionShape(sf sessionFile) bool {
	return sf.SessionID != "" && sf.Cwd != "" && validSessionID(sf.SessionID)
}

// usage reads the session's transcript the same way for a pid and a name hit.
func (p *Provider) usage(sf sessionFile) (harness.Info, bool) {
	info := harness.Unknown()

	path := transcriptPath(p.home, sf.Cwd, sf.SessionID)
	path = p.continuedPath(path)
	f, err := regular.Open(path)
	if err != nil {
		// The session is known even when its transcript is not readable yet.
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
		st = &transcriptState{file: fi}
		if fi.Size() > tailWindow {
			st.offset = fi.Size() - tailWindow
			st.skipPartial = true
			st.tail = true
		}
		p.states[path] = st
	}
	st.at = time.Now()
	if err := p.consume(f, st, fi.Size()); err != nil {
		return info, true
	}
	if !st.hasUsage {
		// A session file can exist before its first reply; zeros are not a
		// measurement, so keep every counter unknown.
		return info, true
	}

	info.Model = st.model
	info.Turns = st.turns
	info.TokensIn = st.in
	info.TokensOut = st.out
	info.Cache = st.cache
	if st.hasCtx {
		info.CtxPct = contextPct(st.ctx, contextWindow(st.model))
	}
	// The marker means bytes were missed, not that a context percentage exists.
	info.Approx = st.tail || st.bad > 0
	return info, true
}

// BadLines reports malformed transcript lines skipped so far, for diagnostics.
func (p *Provider) BadLines() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.bad
}

// Prune drops transcript counters that have gone idle.
func (p *Provider) Prune() {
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

// consume reads complete lines from st.offset to size and advances the offset.
func (p *Provider) consume(f *os.File, st *transcriptState, size int64) error {
	if st.offset >= size && !st.skipPartial {
		// Nothing new: skip the seek and the reader's 64 KB buffer.
		return nil
	}
	if _, err := f.Seek(st.offset, io.SeekStart); err != nil {
		return err
	}
	br := bufio.NewReaderSize(f, 64<<10)

	if st.skipPartial {
		st.skipPartial = false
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

func (p *Provider) apply(st *transcriptState, line []byte) {
	line = bytes.TrimSpace(line)
	if len(line) == 0 {
		return
	}
	var l transcriptLine
	if err := json.Unmarshal(line, &l); err != nil {
		st.bad++
		p.bad++
		return
	}
	switch l.Type {
	case "user":
		if countsAsTurn(l.Message.Content) {
			st.turns++
		}
	case "assistant":
		if st.seenMessage(l.Message.ID) {
			return
		}
		if m := model.Sanitize(l.Message.Model); m != "" {
			st.model = m
		}
		st.in += l.Message.Usage.InputTokens
		st.out += l.Message.Usage.OutputTokens
		st.cache += l.Message.Usage.CacheReadTokens + l.Message.Usage.CacheCreationTokens
		st.ctx = l.Message.Usage.InputTokens + l.Message.Usage.CacheReadTokens + l.Message.Usage.CacheCreationTokens
		st.hasCtx = true
		st.hasUsage = true
	}
}

// seenMessage reports whether id was already counted and remembers it.
func (st *transcriptState) seenMessage(id string) bool {
	if id == "" {
		return false
	}
	if st.seen == nil {
		st.seen = make(map[string]struct{})
	}
	if _, ok := st.seen[id]; ok {
		return true
	}
	st.seen[id] = struct{}{}
	st.seenOrder = append(st.seenOrder, id)
	if len(st.seenOrder) > maxSeenIDs {
		delete(st.seen, st.seenOrder[0])
		st.seenOrder = st.seenOrder[1:]
	}
	return false
}

// countsAsTurn keeps tool results out of the prompt count; a string prompt or
// any non-tool_result block is a real turn.
func countsAsTurn(content json.RawMessage) bool {
	content = bytes.TrimSpace(content)
	if len(content) == 0 || content[0] != '[' {
		return true
	}
	var blocks []struct {
		Type string `json:"type"`
	}
	if err := json.Unmarshal(content, &blocks); err != nil || len(blocks) == 0 {
		return true
	}
	for _, b := range blocks {
		if b.Type != "tool_result" {
			return true
		}
	}
	return false
}

func readSession(home string, pid int) (sessionFile, error) {
	return readSessionPath(filepath.Join(home, ".claude", "sessions", strconv.Itoa(pid)+".json"))
}

// readSessionPath reads one session file under the size cap. It is used by the
// pid lookup and the name scan so both trust the same shape.
func readSessionPath(path string) (sessionFile, error) {
	var sf sessionFile
	f, err := regular.Open(path)
	if err != nil {
		return sf, err
	}
	defer f.Close()
	err = json.NewDecoder(io.LimitReader(f, maxSessionFile)).Decode(&sf)
	return sf, err
}

func transcriptPath(home, cwd, sessionID string) string {
	return filepath.Join(home, ".claude", "projects", slug(cwd), sessionID+".jsonl")
}

// continuedPath follows a continued-in stub. Claude keeps the pid file on the
// old session id, so a resumed session's usage lives in the next transcript.
// Only small files are scanned; a real transcript is never held up by this.
func (p *Provider) continuedPath(path string) string {
	seen := map[string]bool{}
	for hop := 0; hop < maxContinuations; hop++ {
		if seen[path] {
			return path
		}
		seen[path] = true
		fi, err := regular.Stat(path)
		if err != nil || fi.Size() > maxSessionFile {
			return path
		}
		id, ok := p.continuedTarget(path, fi)
		if !ok {
			return path
		}
		next := filepath.Join(filepath.Dir(path), id+".jsonl")
		if _, err := regular.Stat(next); err != nil {
			return path
		}
		path = next
	}
	return path
}

// continuedTarget memoizes the pointer per file state, so an unchanged poll
// does not rescan a small transcript.
func (p *Provider) continuedTarget(path string, fi os.FileInfo) (string, bool) {
	p.contMu.Lock()
	e, ok := p.cont[path]
	p.contMu.Unlock()
	if ok && e.size == fi.Size() && e.mod == fi.ModTime().UnixNano() {
		return e.target, e.target != ""
	}
	id, found := continuedIn(path)
	if found && !validSessionID(id) {
		id = ""
	}
	p.contMu.Lock()
	if len(p.cont) >= maxStates {
		p.cont = map[string]continuedEntry{}
	}
	p.cont[path] = continuedEntry{size: fi.Size(), mod: fi.ModTime().UnixNano(), target: id}
	p.contMu.Unlock()
	return id, id != ""
}

// continuedIn reads the continuation pointer from one small transcript, if any.
func continuedIn(path string) (string, bool) {
	f, err := regular.Open(path)
	if err != nil {
		return "", false
	}
	defer f.Close()
	sc := bufio.NewScanner(io.LimitReader(f, maxSessionFile))
	sc.Buffer(make([]byte, 0, 4<<10), maxSessionFile)
	for sc.Scan() {
		if !bytes.Contains(sc.Bytes(), []byte("continued-in")) {
			continue
		}
		var l transcriptLine
		if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
			continue
		}
		if l.Type == "continued-in" && l.ContinuedIn != "" {
			return l.ContinuedIn, true
		}
	}
	return "", false
}

// slug turns a cwd into Claude's project directory name: every non-alphanumeric
// rune becomes a dash, which also prevents path traversal.
func slug(cwd string) string {
	var b strings.Builder
	b.Grow(len(cwd))
	for _, r := range cwd {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	return b.String()
}

// validSessionID rejects separators before the id reaches a file path.
func validSessionID(id string) bool {
	if id == "" || len(id) > 128 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' {
			continue
		}
		return false
	}
	return true
}
