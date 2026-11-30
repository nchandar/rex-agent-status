package opencode_test

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nchandar/rex-agent-status/internal/harness"
	"github.com/nchandar/rex-agent-status/internal/harness/opencode"
	"github.com/nchandar/rex-agent-status/internal/model"
)

var _ harness.Provider = opencode.New("")

const pid = 5250

type runner struct {
	comm     string
	cwd      string
	start    string
	lsofErr  bool
	sqlErr   bool
	failV2   bool
	session  string
	lastArgs []string
	queries  []string
	calls    int
}

func (r *runner) run(name string, args ...string) ([]byte, error) {
	r.calls++
	switch name {
	case "ps":
		for _, a := range args {
			if a == "lstart=" {
				if r.start == "" {
					return nil, errors.New("no start")
				}
				return []byte(r.start + "\n"), nil
			}
		}
		if r.comm == "" {
			return nil, errors.New("no comm")
		}
		return []byte(r.comm + "\n"), nil
	case "lsof":
		if r.lsofErr || r.cwd == "" {
			return nil, errors.New("no cwd")
		}
		return []byte("p5250\nfcwd\nn" + r.cwd + "\n"), nil
	case "sqlite3":
		r.lastArgs = args
		if r.sqlErr {
			return nil, errors.New("sqlite3 failed")
		}
		query := args[len(args)-1]
		r.queries = append(r.queries, query)
		if r.failV2 && (strings.Contains(query, "session_v2") || strings.Contains(query, "session_message")) {
			return nil, errors.New("Error: in prepare, no such table: session_v2")
		}
		return []byte(r.session), nil
	}
	return nil, errors.New("unexpected command")
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func newHome(t *testing.T) (string, string) {
	t.Helper()
	home := t.TempDir()
	db := filepath.Join(home, ".local", "share", "opencode", "opencode.db")
	if err := os.MkdirAll(filepath.Dir(db), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(db, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	return home, db
}

func newProvider(t *testing.T) (*opencode.Provider, *runner, string) {
	t.Helper()
	home, db := newHome(t)
	r := &runner{
		comm:    "opencode",
		cwd:     "/work/proj",
		session: fixture(t, "session.json"),
	}
	return opencode.NewWithRunner(home, r.run), r, db
}

func unknown() harness.Info {
	return harness.Info{
		Turns:     model.NA,
		CtxPct:    model.NA,
		TokensIn:  model.NA,
		TokensOut: model.NA,
		Cache:     model.NA,
	}
}

func TestLookupReadsSessionUsage(t *testing.T) {
	p, _, _ := newProvider(t)
	if p.Name() != "opencode" {
		t.Fatalf("Name = %q", p.Name())
	}
	info, ok := p.Lookup(pid)
	if !ok {
		t.Fatal("Lookup returned false for an opencode pid")
	}
	want := harness.Info{
		Model:     "gpt-5.2",
		Effort:    "high",
		Turns:     3,
		CtxPct:    model.NA,
		TokensIn:  100,
		TokensOut: 25,
		Cache:     37,
	}
	if info != want {
		t.Fatalf("info = %+v, want %+v", info, want)
	}
}

func TestLookupUsesReadOnlySQLite(t *testing.T) {
	p, r, db := newProvider(t)
	if _, ok := p.Lookup(pid); !ok {
		t.Fatal("Lookup failed")
	}
	if len(r.lastArgs) < 5 || r.lastArgs[0] != "-init" || r.lastArgs[1] != os.DevNull ||
		r.lastArgs[2] != "-readonly" || r.lastArgs[3] != "-json" {
		t.Fatalf("sqlite3 args = %q, want -init %s -readonly -json", r.lastArgs, os.DevNull)
	}
	if r.lastArgs[4] != db {
		t.Fatalf("sqlite3 db = %q, want %q", r.lastArgs[4], db)
	}
}

func TestLookupCachesProcessJoin(t *testing.T) {
	home, db := newHome(t)
	r := &runner{comm: "opencode", cwd: "/work/proj", session: fixture(t, "session.json")}
	p := opencode.NewWithRunner(home, r.run)
	if _, ok := p.Lookup(pid); !ok {
		t.Fatal("first Lookup failed")
	}
	appendFile(t, db)
	first := r.calls
	if _, ok := p.Lookup(pid); !ok {
		t.Fatal("second Lookup failed")
	}
	if got := r.calls - first; got != 1 {
		t.Fatalf("second Lookup ran %d commands, want only the sqlite query", got)
	}
}

func TestLookupCachesUnchangedDatabase(t *testing.T) {
	p, r, _ := newProvider(t)
	if _, ok := p.Lookup(pid); !ok {
		t.Fatal("first Lookup failed")
	}
	first := r.calls
	if _, ok := p.Lookup(pid); !ok {
		t.Fatal("second Lookup failed")
	}
	if got := r.calls - first; got != 0 {
		t.Fatalf("unchanged database ran %d commands, want the cached row", got)
	}
}

func TestLookupRepeatsWhenDatabaseChanges(t *testing.T) {
	p, r, db := newProvider(t)
	if _, ok := p.Lookup(pid); !ok {
		t.Fatal("first Lookup failed")
	}
	appendFile(t, db)
	r.session = `[{"model":"new-model","tokens_input":1,"tokens_output":2,"tokens_reasoning":0,"tokens_cache_read":0,"tokens_cache_write":0}]`
	info, ok := p.Lookup(pid)
	if !ok {
		t.Fatal("Lookup after a database change failed")
	}
	if info.Model != "new-model" || info.TokensIn != 1 {
		t.Fatalf("info = %+v, want the changed row", info)
	}
}

// appendFile changes the database size so the result cache sees new state.
func appendFile(t *testing.T, path string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("x"); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestLookupCachesNegativeJoin(t *testing.T) {
	home, _ := newHome(t)
	r := &runner{comm: "node", cwd: "/work/proj", session: fixture(t, "session.json")}
	p := opencode.NewWithRunner(home, r.run)
	if _, ok := p.Lookup(pid); ok {
		t.Fatal("Lookup matched a non-opencode process")
	}
	first := r.calls
	if _, ok := p.Lookup(pid); ok {
		t.Fatal("second Lookup matched a non-opencode process")
	}
	if r.calls != first {
		t.Fatalf("second Lookup ran %d more commands, want the cached negative join", r.calls-first)
	}
}

func TestLookupRejectsOtherProcess(t *testing.T) {
	home, _ := newHome(t)
	for _, comm := range []string{"node", "opencode-pty"} {
		r := &runner{comm: comm, cwd: "/work/proj", session: fixture(t, "session.json")}
		p := opencode.NewWithRunner(home, r.run)
		if _, ok := p.Lookup(pid); ok {
			t.Fatalf("Lookup matched %s", comm)
		}
	}
	r := &runner{comm: "opencode", cwd: "/work/proj", session: fixture(t, "session.json")}
	if _, ok := opencode.NewWithRunner(home, r.run).Lookup(0); ok {
		t.Fatal("Lookup accepted pid 0")
	}
}

func TestLookupMissingDatabaseReturnsUnknown(t *testing.T) {
	home := t.TempDir()
	r := &runner{comm: "opencode", cwd: "/work/proj"}
	info, ok := opencode.NewWithRunner(home, r.run).Lookup(pid)
	if !ok {
		t.Fatal("an opencode process must match even without a database")
	}
	if info != unknown() {
		t.Fatalf("info = %+v, want unknown %+v", info, unknown())
	}
}

func TestLookupCwdFailureReturnsUnknown(t *testing.T) {
	home, _ := newHome(t)
	r := &runner{comm: "opencode", lsofErr: true}
	info, ok := opencode.NewWithRunner(home, r.run).Lookup(pid)
	if !ok {
		t.Fatal("an opencode process must match even when cwd is unknown")
	}
	if info != unknown() {
		t.Fatalf("info = %+v, want unknown %+v", info, unknown())
	}
}

func TestLookupUnusableDataReturnsUnknown(t *testing.T) {
	home, _ := newHome(t)
	cases := map[string]*runner{
		"sqlite missing": {comm: "opencode", cwd: "/work/proj", sqlErr: true},
		"bad json":       {comm: "opencode", cwd: "/work/proj", session: "not json"},
		"no session":     {comm: "opencode", cwd: "/work/proj", session: "[]"},
		"schema changed": {comm: "opencode", cwd: "/work/proj", session: `[{"unexpected":"shape"}]`},
	}
	for name, r := range cases {
		t.Run(name, func(t *testing.T) {
			info, ok := opencode.NewWithRunner(home, r.run).Lookup(pid)
			if !ok {
				t.Fatal("Lookup must not report an error for unusable data")
			}
			if info != unknown() {
				t.Fatalf("info = %+v, want unknown %+v", info, unknown())
			}
		})
	}
}

func TestLookupMissingTurnsKeepsSession(t *testing.T) {
	home, _ := newHome(t)
	r := &runner{comm: "opencode", cwd: "/work/proj", session: fixture(t, "session_no_turns.json")}
	info, ok := opencode.NewWithRunner(home, r.run).Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	want := harness.Info{
		Model:     "gpt-5.2",
		Effort:    "high",
		Turns:     model.NA,
		CtxPct:    model.NA,
		TokensIn:  100,
		TokensOut: 25,
		Cache:     37,
	}
	if info != want {
		t.Fatalf("info = %+v, want %+v", info, want)
	}
}

func installModels(t *testing.T, home string) {
	t.Helper()
	path := filepath.Join(home, ".cache", "opencode", "models.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile("testdata/models.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestLookupContextFromLatestAssistantTokens(t *testing.T) {
	home, _ := newHome(t)
	installModels(t, home)
	r := &runner{
		comm: "opencode", cwd: "/work/proj",
		session: `[{"id":"ses_ctx","directory":"/work/proj","model":"{\"id\":\"gpt-5.2\",\"providerID\":\"openai\"}","tokens_input":100,"tokens_output":20,"tokens_reasoning":0,"tokens_cache_read":0,"tokens_cache_write":0,"turns":3,"last_total":5000}]`,
	}
	info, ok := opencode.NewWithRunner(home, r.run).Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info.CtxPct != 50 || info.Approx {
		t.Fatalf("CtxPct = %d Approx = %v, want 50/false", info.CtxPct, info.Approx)
	}
}

func TestLookupContextFallsBackToInputAndCache(t *testing.T) {
	home, _ := newHome(t)
	installModels(t, home)
	r := &runner{
		comm: "opencode", cwd: "/work/proj",
		session: `[{"id":"ses_ctx","directory":"/work/proj","model":"{\"id\":\"gpt-5.2\",\"providerID\":\"openai\"}","tokens_input":100,"tokens_output":20,"tokens_reasoning":0,"tokens_cache_read":0,"tokens_cache_write":0,"turns":3,"last_input":3000,"last_cache_read":1000}]`,
	}
	info, ok := opencode.NewWithRunner(home, r.run).Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info.CtxPct != 40 {
		t.Fatalf("CtxPct = %d, want 40 from input plus cache read", info.CtxPct)
	}
}

func TestLookupContextWithoutModelsFileStaysUnknown(t *testing.T) {
	home, _ := newHome(t)
	r := &runner{
		comm: "opencode", cwd: "/work/proj",
		session: `[{"id":"ses_ctx","directory":"/work/proj","model":"{\"id\":\"gpt-5.2\",\"providerID\":\"openai\"}","tokens_input":100,"tokens_output":20,"tokens_reasoning":0,"tokens_cache_read":0,"tokens_cache_write":0,"turns":3,"last_total":5000}]`,
	}
	info, ok := opencode.NewWithRunner(home, r.run).Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info.CtxPct != model.NA {
		t.Fatalf("CtxPct = %d, want unknown without a window", info.CtxPct)
	}
}

func TestLookupPlainModelAndMissingVariant(t *testing.T) {
	home, _ := newHome(t)
	r := &runner{
		comm: "opencode", cwd: "/work/proj",
		session: `[{"id":"ses_abc","directory":"/work/proj","model":"plain-model","tokens_input":1,"tokens_output":2,"tokens_reasoning":3,"tokens_cache_read":4,"tokens_cache_write":5}]`,
	}
	info, ok := opencode.NewWithRunner(home, r.run).Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info.Model != "plain-model" || info.Effort != "" {
		t.Fatalf("info = %+v", info)
	}
	if info.TokensIn != 1 || info.TokensOut != 5 || info.Cache != 9 {
		t.Fatalf("tokens = %+v", info)
	}
}

func TestLookupSanitizesModel(t *testing.T) {
	home, _ := newHome(t)
	r := &runner{
		comm: "opencode", cwd: "/work/proj",
		session: `[{"id":"ses_abc","directory":"/work/proj","model":"{\"id\":\"x\\u001b]0;evil\\u0007y\",\"variant\":\"high\\u001b[2J\"}","tokens_input":0,"tokens_output":0,"tokens_reasoning":0,"tokens_cache_read":0,"tokens_cache_write":0}]`,
	}
	info, ok := opencode.NewWithRunner(home, r.run).Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info.Model != "xy" || info.Effort != "high" {
		t.Fatalf("Model = %q, Effort = %q", info.Model, info.Effort)
	}
}

// v2Row mirrors one session_v2 row plus its last assistant fields.
func v2Row(modelValue any, lastModel, lastProvider, lastVariant string, turns int, lastInput, lastCache int64) string {
	row := map[string]any{
		"id": "ses_v2", "directory": "/work/proj", "model": modelValue,
		"tokens_input": 10281, "tokens_output": 11, "tokens_reasoning": 0,
		"tokens_cache_read": 3200, "tokens_cache_write": 0,
		"turns": turns, "last_input": lastInput, "last_cache_read": lastCache,
		"last_model_id": lastModel, "last_model_provider": lastProvider, "last_model_variant": lastVariant,
	}
	b, err := json.Marshal([]any{row})
	if err != nil {
		panic(err)
	}
	return string(b)
}

func TestLookupReadsV2Tables(t *testing.T) {
	home, _ := newHome(t)
	installModels(t, home)
	modelJSON := `{"id":"deepseek-v4.1-flash","providerID":"opencode-go","variant":"high"}`
	r := &runner{
		comm: "opencode", cwd: "/work/proj",
		session: v2Row(modelJSON, "deepseek-v4.1-flash", "opencode-go", "high", 4, 9839, 3200),
	}
	info, ok := opencode.NewWithRunner(home, r.run).Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info.Model != "deepseek-v4.1-flash" || info.Effort != "high" {
		t.Fatalf("model = %+v", info)
	}
	if info.TokensIn != 10281 || info.TokensOut != 11 || info.Cache != 3200 || info.Turns != 4 {
		t.Fatalf("counters = %+v", info)
	}
	if info.CtxPct != 1 {
		t.Fatalf("CtxPct = %d, want 1 from (9839+3200)/1M", info.CtxPct)
	}
	joined := strings.Join(r.queries, "\n")
	for _, want := range []string{"session_v2", "session_message", "type = 'user'"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("v2 query missing %q: %s", want, joined)
		}
	}
}

func TestLookupFallsBackToV1Tables(t *testing.T) {
	p, r, _ := newProvider(t)
	r.failV2 = true
	info, ok := p.Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info.Model != "gpt-5.2" || info.TokensIn != 100 || info.Turns != 3 {
		t.Fatalf("info = %+v, want the v1 row", info)
	}
	joined := strings.Join(r.queries, "\n")
	if !strings.Contains(joined, "session_v2") || !strings.Contains(joined, "from session s") {
		t.Fatalf("queries did not try v2 then v1: %s", joined)
	}
}

func TestLookupUsesTheLastAssistantModelWhenTheSessionHasNone(t *testing.T) {
	home, _ := newHome(t)
	r := &runner{
		comm: "opencode", cwd: "/work/proj",
		session: v2Row(nil, "deepseek-v4.1-flash", "opencode-go", "high", 1, 13039, 0),
	}
	info, ok := opencode.NewWithRunner(home, r.run).Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info.Model != "deepseek-v4.1-flash" || info.Effort != "high" {
		t.Fatalf("model = %+v, want the last assistant model", info)
	}
}

func TestLookupPicksTheSessionNearestTheProcessStart(t *testing.T) {
	home, _ := newHome(t)
	start := "Sun Nov 29 05:22:37 2026"
	r := &runner{comm: "opencode", cwd: "/work/proj", start: start, session: fixture(t, "session.json")}
	if _, ok := opencode.NewWithRunner(home, r.run).Lookup(pid); !ok {
		t.Fatal("Lookup failed")
	}
	ts, err := time.ParseInLocation("Mon Jan _2 15:04:05 2006", start, time.Local)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(r.queries, "")
	want := "abs(s.time_created - " + strconv.FormatInt(ts.UnixMilli(), 10) + ")"
	if !strings.Contains(joined, want) {
		t.Fatalf("query did not order by the process start %q: %s", want, joined)
	}
}

func TestLookupEmptySessionShowsUnknownNotZeros(t *testing.T) {
	home, _ := newHome(t)
	r := &runner{
		comm: "opencode", cwd: "/work/proj",
		session: `[{"id":"ses_empty","directory":"/work/proj","model":"{\"id\":\"gpt-5.2\",\"providerID\":\"openai\"}","tokens_input":0,"tokens_output":0,"tokens_reasoning":0,"tokens_cache_read":0,"tokens_cache_write":0,"turns":0}]`,
	}
	info, ok := opencode.NewWithRunner(home, r.run).Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info.TokensIn != model.NA || info.Turns != model.NA || info.CtxPct != model.NA {
		t.Fatalf("info = %+v, want unknown counters, not zeros", info)
	}
}

func TestLookupQuotesDirectory(t *testing.T) {
	home, _ := newHome(t)
	r := &runner{
		comm: "opencode", cwd: "/work/o'brien",
		session: `[{"id":"ses_abc","directory":"/work/o'brien","model":"m","tokens_input":1,"tokens_output":2,"tokens_reasoning":0,"tokens_cache_read":0,"tokens_cache_write":0}]`,
	}
	info, ok := opencode.NewWithRunner(home, r.run).Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info.Model != "m" {
		t.Fatalf("info = %+v", info)
	}
	quoted := false
	for _, query := range r.queries {
		if strings.Contains(query, `'/work/o''brien'`) {
			quoted = true
		}
	}
	if !quoted {
		t.Fatalf("queries did not quote the directory: %q", r.queries)
	}
}

// realSQLite sends sqlite3 to the real binary and everything else to the stub,
// so the usage query itself runs against an actual database file.
func realSQLite(t *testing.T, r *runner) opencode.Runner {
	t.Helper()
	if _, err := exec.LookPath("sqlite3"); err != nil {
		t.Skip("sqlite3 not installed")
	}
	return func(name string, args ...string) ([]byte, error) {
		if name == "sqlite3" {
			return exec.Command(name, args...).Output()
		}
		return r.run(name, args...)
	}
}

// buildV2DB writes a session_v2 database with one finished assistant message
// carrying tokens and, when inflight, a newer assistant message that has none
// yet because its turn is still streaming.
func buildV2DB(t *testing.T, db string, inflight bool) {
	t.Helper()
	stmts := []string{
		`create table session_v2 (id text, directory text, model text, tokens_input int, tokens_output int, tokens_reasoning int, tokens_cache_read int, tokens_cache_write int, time_created int, time_updated int)`,
		`create table session_message (id text, session_id text, type text, seq int, data text)`,
		`insert into session_v2 values ('s1','/work/proj','{"id":"deepseek-v4.1-flash","providerID":"opencode-go"}',140946,18748,0,0,0,1,2)`,
		`insert into session_message values ('m1','s1','user',1,'{}')`,
		`insert into session_message values ('m2','s1','assistant',2,'{"model":{"id":"deepseek-v4.1-flash","providerID":"opencode-go"},"tokens":{"input":100000,"cache":{"read":40690}}}')`,
	}
	if inflight {
		stmts = append(stmts, `insert into session_message values ('m3','s1','assistant',3,'{"model":{"id":"deepseek-v4.1-flash","providerID":"opencode-go"},"content":[]}')`)
	}
	for _, s := range stmts {
		if out, err := exec.Command("sqlite3", db, s).CombinedOutput(); err != nil {
			t.Fatalf("sqlite3 %q: %v: %s", s, err, out)
		}
	}
}

// A working agent's newest assistant message has no tokens until it finishes;
// the context reading must come from the last message that has them.
func TestLookupContextSurvivesAnInFlightAssistantMessage(t *testing.T) {
	for _, inflight := range []bool{false, true} {
		home, db := newHome(t)
		installModels(t, home)
		buildV2DB(t, db, inflight)
		r := &runner{comm: "opencode", cwd: "/work/proj"}
		info, ok := opencode.NewWithRunner(home, realSQLite(t, r)).Lookup(pid)
		if !ok {
			t.Fatal("Lookup failed")
		}
		if info.CtxPct != 14 {
			t.Fatalf("inflight=%v: CtxPct = %d, want 14 (140,690 of 1,000,000)", inflight, info.CtxPct)
		}
	}
}

// buildV1DB is the old schema: session and message, with the role in the JSON.
func buildV1DB(t *testing.T, db string, inflight bool) {
	t.Helper()
	stmts := []string{
		`create table session (id text, directory text, model text, tokens_input int, tokens_output int, tokens_reasoning int, tokens_cache_read int, tokens_cache_write int, time_created int, time_updated int)`,
		`create table message (id text, session_id text, time_created int, data text)`,
		`insert into session values ('s1','/work/proj','{"id":"deepseek-v4.1-flash","providerID":"opencode-go"}',140946,18748,0,0,0,1,2)`,
		`insert into message values ('m1','s1',1,'{"role":"user"}')`,
		`insert into message values ('m2','s1',2,'{"role":"assistant","tokens":{"total":140690,"input":100000,"cache":{"read":40690}}}')`,
	}
	if inflight {
		stmts = append(stmts, `insert into message values ('m3','s1',3,'{"role":"assistant"}')`)
	}
	for _, s := range stmts {
		if out, err := exec.Command("sqlite3", db, s).CombinedOutput(); err != nil {
			t.Fatalf("sqlite3 %q: %v: %s", s, err, out)
		}
	}
}

func TestLookupV1ContextSurvivesAnInFlightAssistantMessage(t *testing.T) {
	for _, inflight := range []bool{false, true} {
		home, db := newHome(t)
		installModels(t, home)
		buildV1DB(t, db, inflight)
		r := &runner{comm: "opencode", cwd: "/work/proj"}
		info, ok := opencode.NewWithRunner(home, realSQLite(t, r)).Lookup(pid)
		if !ok || info.CtxPct != 14 {
			t.Fatalf("inflight=%v: ok=%v CtxPct=%d, want 14", inflight, ok, info.CtxPct)
		}
	}
}

// Before any assistant message finishes there is no context to show, but the
// session counters must still come through.
func TestLookupFirstTurnInFlightKeepsCountersAndNoContext(t *testing.T) {
	home, db := newHome(t)
	installModels(t, home)
	for _, s := range []string{
		`create table session_v2 (id text, directory text, model text, tokens_input int, tokens_output int, tokens_reasoning int, tokens_cache_read int, tokens_cache_write int, time_created int, time_updated int)`,
		`create table session_message (id text, session_id text, type text, seq int, data text)`,
		`insert into session_v2 values ('s1','/work/proj','{"id":"deepseek-v4.1-flash","providerID":"opencode-go"}',500,20,0,0,0,1,2)`,
		`insert into session_message values ('m1','s1','user',1,'{}')`,
		`insert into session_message values ('m2','s1','assistant',2,'{"content":[]}')`,
	} {
		if out, err := exec.Command("sqlite3", db, s).CombinedOutput(); err != nil {
			t.Fatalf("sqlite3 %q: %v: %s", s, err, out)
		}
	}
	r := &runner{comm: "opencode", cwd: "/work/proj"}
	info, ok := opencode.NewWithRunner(home, realSQLite(t, r)).Lookup(pid)
	if !ok || info.CtxPct != model.NA || info.TokensIn != 500 || info.Turns != 1 {
		t.Fatalf("ok=%v info=%+v, want counters kept and context unknown", ok, info)
	}
}
