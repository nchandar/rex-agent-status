// Package opencode reads OpenCode's SQLite state for usage info.
package opencode

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nchandar/rex-agent-status/internal/harness"
	"github.com/nchandar/rex-agent-status/internal/harness/joins"
	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/obs"
)

const (
	execTimeout = 2 * time.Second
	// positiveJoinTTL refreshes a live join often enough to catch pid reuse.
	positiveJoinTTL = 30 * time.Second
	// negativeJoinTTL retries a miss without paying lsof on every poll.
	negativeJoinTTL = 10 * time.Second
	// resultTTL bounds how long an unchanged database may serve a cached row;
	// the stat signature catches real writes well before it expires.
	resultTTL = 30 * time.Second
	// maxResultEntries bounds the per-cwd result cache.
	maxResultEntries = 32
)

// dbStamp identifies one database state, including its write-ahead log.
type dbStamp struct {
	mod, size       int64
	walMod, walSize int64
	wal             bool
}

// resultCache is the last row read for one cwd at one database state.
type resultCache struct {
	stamp dbStamp
	info  harness.Info
	at    time.Time
}

// Runner runs one read-only command and returns its stdout.
type Runner func(name string, args ...string) ([]byte, error)

// Provider looks up OpenCode sessions under one home directory.
type Provider struct {
	home  string
	run   Runner
	joins *joins.Cache[processJoin]

	modelsMu    sync.Mutex
	modelsMod   time.Time
	modelsSize  int64
	windows     map[string]int64
	byID        map[string]int64
	modelsReady bool

	resultMu sync.Mutex
	results  map[int]resultCache
}

// processJoin is the cwd and start time behind one pid; the start time catches
// pid reuse and picks the session the process actually owns.
type processJoin struct {
	isOpenCode bool
	cwd        string
	start      time.Time
}

// New returns a provider rooted at home, which tests point at a temp dir.
func New(home string) *Provider {
	return NewWithRunner(home, defaultRunner)
}

// NewWithRunner returns a provider that uses run for lsof, ps and sqlite3.
func NewWithRunner(home string, run Runner) *Provider {
	if run == nil {
		run = defaultRunner
	}
	return &Provider{home: home, run: run, joins: joins.New[processJoin](), results: map[int]resultCache{}}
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
func (p *Provider) Name() string { return "opencode" }

// sessionRow is the subset of the session table we rely on. Pointer fields
// separate a real zero from a column the schema does not provide.
type sessionRow struct {
	Model        *string `json:"model"`
	TokensInput  *int64  `json:"tokens_input"`
	TokensOutput *int64  `json:"tokens_output"`
	Reasoning    *int64  `json:"tokens_reasoning"`
	CacheRead    *int64  `json:"tokens_cache_read"`
	CacheWrite   *int64  `json:"tokens_cache_write"`
	Turns        *int    `json:"turns"`
	LastTotal    *int64  `json:"last_total"`
	LastInput    *int64  `json:"last_input"`
	LastCache    *int64  `json:"last_cache_read"`
	LastModel    *string `json:"last_model_id"`
	LastProvider *string `json:"last_model_provider"`
	LastVariant  *string `json:"last_model_variant"`
}

// Lookup returns usage for the OpenCode session whose cwd owns pid.
func (p *Provider) Lookup(pid int) (harness.Info, bool) {
	if pid <= 0 {
		return harness.Info{}, false
	}
	j := p.processJoin(pid)
	if !j.isOpenCode {
		return harness.Info{}, false
	}
	info := harness.Unknown()

	db := filepath.Join(p.home, ".local", "share", "opencode", "opencode.db")
	stamp, err := statStamp(db)
	if err != nil {
		// The agent is known even when its state file is not usable.
		return info, true
	}
	if j.cwd == "" {
		return info, true
	}
	if cached, ok := p.cachedResult(pid, stamp, time.Now()); ok {
		return cached, true
	}

	// OpenCode v2 moved sessions and messages into session_v2 and
	// session_message; a v1 database still answers only the old tables.
	out, err := p.query(db, sessionSQL(true, j.cwd, j.start))
	if err != nil {
		out, err = p.query(db, sessionSQL(false, j.cwd, j.start))
	}
	if err != nil {
		return info, true
	}
	var rows []sessionRow
	if err := json.Unmarshal(out, &rows); err != nil || len(rows) == 0 {
		return info, true
	}
	row := rows[0]
	provider := ""
	info.Model, info.Effort, provider = parseModel(strValue(row.Model))
	if info.Model == "" && row.LastModel != nil {
		info.Model = model.Sanitize(*row.LastModel)
		info.Effort = model.Sanitize(strValue(row.LastVariant))
		provider = model.Sanitize(strValue(row.LastProvider))
	}
	if emptySession(row) {
		// A session row can exist before its first message; zeros are not a
		// measurement, so keep the counters unknown.
		return info, true
	}
	if row.TokensInput != nil {
		info.TokensIn = *row.TokensInput
	}
	if row.TokensOutput != nil || row.Reasoning != nil {
		info.TokensOut = value(row.TokensOutput) + value(row.Reasoning)
	}
	if row.CacheRead != nil || row.CacheWrite != nil {
		info.Cache = value(row.CacheRead) + value(row.CacheWrite)
	}
	if row.Turns != nil {
		info.Turns = *row.Turns
	}
	used, hasUsed := latestContext(row)
	if hasUsed {
		if w := p.contextWindow(provider, info.Model); w > 0 {
			info.CtxPct = contextPct(used, w)
		}
	}
	p.storeResult(pid, stamp, info)
	return info, true
}

// sessionSQL builds the usage query for one schema. The session a pid owns is
// the one created nearest the process start; the newest session in the same
// directory may belong to another pane. The context row is the newest assistant
// message that has tokens: the one still streaming has none yet.
func sessionSQL(v2 bool, cwd string, start time.Time) string {
	order := "order by s.time_updated desc"
	if !start.IsZero() {
		order = fmt.Sprintf("order by abs(s.time_created - %d) asc, s.time_updated desc", start.UnixMilli())
	}
	where := "where s.directory = " + sqlString(cwd) + " " + order + " limit 1;"
	if v2 {
		return `select s.model, s.tokens_input, s.tokens_output, s.tokens_reasoning, s.tokens_cache_read, s.tokens_cache_write, ` +
			`(select count(*) from session_message m2 where m2.session_id = s.id and m2.type = 'user') as turns, ` +
			`json_extract(m.data, '$.tokens.input') as last_input, ` +
			`coalesce(json_extract(m.data, '$.tokens.cache.read'), 0) as last_cache_read, ` +
			`json_extract(m.data, '$.tokens.total') as last_total, ` +
			`json_extract(m.data, '$.model.id') as last_model_id, ` +
			`json_extract(m.data, '$.model.providerID') as last_model_provider, ` +
			`json_extract(m.data, '$.model.variant') as last_model_variant ` +
			`from session_v2 s left join session_message m on m.id = (` +
			`select m2.id from session_message m2 where m2.session_id = s.id and m2.type = 'assistant' ` +
			`and json_extract(m2.data, '$.tokens.input') is not null ` +
			`order by m2.seq desc limit 1) ` + where
	}
	return `select s.model, s.tokens_input, s.tokens_output, s.tokens_reasoning, s.tokens_cache_read, s.tokens_cache_write, ` +
		`(select count(*) from message m2 where m2.session_id = s.id and json_extract(m2.data, '$.role') = 'user') as turns, ` +
		`json_extract(m.data, '$.tokens.total') as last_total, ` +
		`json_extract(m.data, '$.tokens.input') as last_input, ` +
		`coalesce(json_extract(m.data, '$.tokens.cache.read'), 0) as last_cache_read ` +
		`from session s left join message m on m.id = (` +
		`select m2.id from message m2 where m2.session_id = s.id and json_extract(m2.data, '$.role') = 'assistant' ` +
		`and coalesce(json_extract(m2.data, '$.tokens.total'), json_extract(m2.data, '$.tokens.input')) is not null ` +
		`order by m2.time_created desc, m2.id desc limit 1) ` + where
}

// emptySession reports a session row with no message or token to measure.
func emptySession(row sessionRow) bool {
	return value(row.TokensInput) == 0 && value(row.TokensOutput) == 0 && value(row.Reasoning) == 0 &&
		value(row.CacheRead) == 0 && value(row.CacheWrite) == 0 &&
		row.LastInput == nil && row.LastTotal == nil && (row.Turns == nil || *row.Turns == 0)
}

// statStamp fingerprints the database and its write-ahead log. OpenCode writes
// through the WAL, so the main file alone can look unchanged for a long time.
func statStamp(db string) (dbStamp, error) {
	fi, err := os.Stat(db)
	if err != nil {
		return dbStamp{}, err
	}
	s := dbStamp{mod: fi.ModTime().UnixNano(), size: fi.Size()}
	if w, err := os.Stat(db + "-wal"); err == nil {
		s.wal = true
		s.walMod = w.ModTime().UnixNano()
		s.walSize = w.Size()
	}
	return s, nil
}

func (p *Provider) cachedResult(pid int, s dbStamp, now time.Time) (harness.Info, bool) {
	p.resultMu.Lock()
	defer p.resultMu.Unlock()
	e, ok := p.results[pid]
	if !ok || e.stamp != s || now.Sub(e.at) >= resultTTL {
		return harness.Info{}, false
	}
	return e.info, true
}

func (p *Provider) storeResult(pid int, s dbStamp, info harness.Info) {
	p.resultMu.Lock()
	defer p.resultMu.Unlock()
	now := time.Now()
	for k, e := range p.results {
		if now.Sub(e.at) >= resultTTL {
			delete(p.results, k)
		}
	}
	if len(p.results) >= maxResultEntries {
		oldest, oldestAt := 0, now
		for k, e := range p.results {
			if e.at.Before(oldestAt) {
				oldest, oldestAt = k, e.at
			}
		}
		delete(p.results, oldest)
	}
	p.results[pid] = resultCache{stamp: s, info: info, at: now}
}

func latestContext(row sessionRow) (int64, bool) {
	if row.LastTotal != nil {
		return *row.LastTotal, true
	}
	if row.LastInput != nil {
		return *row.LastInput + value(row.LastCache), true
	}
	return 0, false
}

func (p *Provider) query(db, sql string) ([]byte, error) {
	// -init /dev/null keeps ~/.sqliterc (an agent-writable file) out of the
	// read; the CLI would otherwise run its dot-commands at start-up.
	out, err := p.run("sqlite3", "-init", os.DevNull, "-readonly", "-json", db, sql)
	if err != nil {
		return nil, err
	}
	out = bytes.TrimSpace(out)
	obs.HarnessBytes(int64(len(out)))
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// Prune drops joins for pids the app no longer polls.
func (p *Provider) Prune() {
	p.joins.Prune()
}

func (p *Provider) isOpenCode(pid int) bool {
	out, err := p.run("ps", "-p", strconv.Itoa(pid), "-o", "comm=")
	if err != nil {
		return false
	}
	base := strings.ToLower(filepath.Base(strings.TrimSpace(string(out))))
	return base == "opencode" || base == "opencode.exe"
}

// processJoin resolves pid once per TTL and caches misses too.
func (p *Provider) processJoin(pid int) processJoin {
	if j, ok := p.joins.Get(pid); ok {
		return j
	}
	var j processJoin
	if p.isOpenCode(pid) {
		j.isOpenCode = true
		j.cwd = p.cwd(pid)
		j.start = p.startTime(pid)
	}
	ttl := negativeJoinTTL
	if j.isOpenCode && j.cwd != "" {
		ttl = positiveJoinTTL
	}
	p.joins.Set(pid, j.start, j, ttl)
	return j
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

// parseModel reads the model column, which is either a JSON object or a plain
// name depending on the OpenCode version.
func parseModel(raw string) (string, string, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" {
		return "", "", ""
	}
	if strings.HasPrefix(raw, "{") {
		var m struct {
			ID         string `json:"id"`
			Variant    string `json:"variant"`
			ProviderID string `json:"providerID"`
		}
		if err := json.Unmarshal([]byte(raw), &m); err == nil {
			return model.Sanitize(m.ID), model.Sanitize(m.Variant), model.Sanitize(m.ProviderID)
		}
		return "", "", ""
	}
	var s string
	if err := json.Unmarshal([]byte(raw), &s); err == nil {
		raw = s
	}
	return model.Sanitize(raw), "", ""
}

// sqlString quotes an untrusted value for the sqlite3 CLI, which has no
// parameter binding.
func sqlString(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

func value(p *int64) int64 {
	if p == nil {
		return 0
	}
	return *p
}

func strValue(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func defaultRunner(name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), execTimeout)
	defer cancel()
	return exec.CommandContext(ctx, name, args...).Output()
}
