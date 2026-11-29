package opencode_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nchandar/rex-agent-status/internal/harness"
	"github.com/nchandar/rex-agent-status/internal/harness/opencode"
	"github.com/nchandar/rex-agent-status/internal/model"
)

var _ harness.Provider = opencode.New("")

const pid = 5250

type runner struct {
	comm     string
	cwd      string
	lsofErr  bool
	sqlErr   bool
	session  string
	lastArgs []string
	queries  []string
	calls    int
}

func (r *runner) run(name string, args ...string) ([]byte, error) {
	r.calls++
	switch name {
	case "ps":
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
		r.queries = append(r.queries, args[len(args)-1])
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
		Approx:    true, // cwd join, see Lookup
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
		Approx:    true, // cwd join, see Lookup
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
	if info.CtxPct != 50 || !info.Approx {
		t.Fatalf("CtxPct = %d Approx = %v, want 50/true from models.json", info.CtxPct, info.Approx)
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
