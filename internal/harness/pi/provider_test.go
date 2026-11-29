package pi_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nchandar/rex-agent-status/internal/harness"
	"github.com/nchandar/rex-agent-status/internal/harness/pi"
	"github.com/nchandar/rex-agent-status/internal/model"
)

var _ harness.Provider = pi.New("")

const pid = 6260

type runner struct {
	cwd    string
	args   string
	lstart string
	fail   bool
	calls  *int
}

func (r runner) run(name string, args ...string) ([]byte, error) {
	if r.calls != nil {
		*r.calls++
	}
	if r.fail {
		return nil, errors.New("exec unavailable")
	}
	switch {
	case name == "lsof" && has(args, "-d"):
		if r.cwd == "" {
			return nil, errors.New("no cwd")
		}
		return []byte("p6260\nfcwd\nn" + r.cwd + "\n"), nil
	case name == "ps" && has(args, "args="):
		if r.args == "" {
			return nil, errors.New("no args")
		}
		return []byte(r.args + "\n"), nil
	case name == "ps" && has(args, "lstart="):
		if r.lstart == "" {
			return nil, errors.New("no lstart")
		}
		return []byte(r.lstart + "\n"), nil
	}
	return nil, errors.New("unexpected command")
}

func has(args []string, want string) bool {
	for _, a := range args {
		if a == want {
			return true
		}
	}
	return false
}

func localTime(h, m, s int) string {
	return time.Date(2026, 1, 1, h, m, s, 0, time.Local).UTC().Format(time.RFC3339Nano)
}

func localStart(h, m, s int) string {
	return time.Date(2026, 1, 1, h, m, s, 0, time.Local).Format("Mon Jan _2 15:04:05 2006")
}

func install(t *testing.T, home, rel, src string) string {
	t.Helper()
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".pi", "agent", "sessions", rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeFile(t *testing.T, home, rel string, data []byte) string {
	t.Helper()
	path := filepath.Join(home, ".pi", "agent", rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func sessionLine(ts, cwd string) string {
	return `{"type":"session","version":3,"id":"01abc","timestamp":"` + ts + `","cwd":"` + cwd + `"}`
}

func modelLine(ts, modelName string) string {
	m, _ := json.Marshal(modelName)
	return `{"type":"model_change","id":"mc","parentId":null,"timestamp":"` + ts + `","provider":"openai","modelId":` + string(m) + `}`
}

func thinkingLine(ts, level string) string {
	l, _ := json.Marshal(level)
	return `{"type":"thinking_level_change","id":"tl","parentId":"mc","timestamp":"` + ts + `","thinkingLevel":` + string(l) + `}`
}

func userLine(ts string) string {
	return `{"type":"message","id":"u","parentId":"tl","timestamp":"` + ts + `","message":{"role":"user","content":"hi"}}`
}

func assistantLine(ts, modelName, level string, in, out, cacheRead, cacheWrite, reasoning int64) string {
	m, _ := json.Marshal(modelName)
	l, _ := json.Marshal(level)
	total := in + out + cacheRead + cacheWrite
	return `{"type":"message","id":"a","parentId":"u","timestamp":"` + ts + `","message":{"role":"assistant","model":` + string(m) +
		`,"provider":"openai","thinkingLevel":` + string(l) + `,"usage":{"input":` + itoa(in) + `,"output":` + itoa(out) +
		`,"cacheRead":` + itoa(cacheRead) + `,"cacheWrite":` + itoa(cacheWrite) + `,"reasoning":` + itoa(reasoning) +
		`,"totalTokens":` + itoa(total) + `}}}`
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func writeSession(t *testing.T, home, rel string, lines ...string) string {
	t.Helper()
	path := filepath.Join(home, ".pi", "agent", "sessions", rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func appendFile(t *testing.T, path, data string) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(data); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func installStore(t *testing.T, home string) {
	t.Helper()
	b, err := os.ReadFile("testdata/models_store.json")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, home, "models-store.json", b)
}

func newProvider(t *testing.T) (*pi.Provider, string) {
	t.Helper()
	home := t.TempDir()
	install(t, home, "--work-proj--/2026-01-01T10-00-00-000Z_01abc.jsonl", "testdata/session_basic.jsonl")
	installStore(t, home)
	r := runner{cwd: "/work/proj", args: "/opt/homebrew/opt/node/bin/node /opt/homebrew/Cellar/pi-coding-agent/1.6.1/libexec/bin/pi", lstart: localStart(10, 0, 1)}
	return pi.NewWithRunner(home, r.run), home
}

func TestWarmLookupDoesNotAllocateAReadBuffer(t *testing.T) {
	p, _ := newProvider(t)
	if _, ok := p.Lookup(pid); !ok {
		t.Fatal("warm-up Lookup failed")
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	const runs = 50
	for range runs {
		p.Lookup(pid)
	}
	runtime.ReadMemStats(&after)
	if got := (after.TotalAlloc - before.TotalAlloc) / runs; got > 16<<10 {
		t.Fatalf("unchanged Lookup allocated %d bytes, want no read buffer", got)
	}
}

func TestLookupReadsSessionUsage(t *testing.T) {
	p, _ := newProvider(t)
	if p.Name() != "pi" {
		t.Fatalf("Name = %q", p.Name())
	}
	info, ok := p.Lookup(pid)
	if !ok {
		t.Fatal("Lookup returned false for a pi pid")
	}
	want := harness.Info{
		Model:     "gpt-5.5",
		Effort:    "medium",
		Turns:     2,
		CtxPct:    6,
		TokensIn:  150,
		TokensOut: 30,
		Cache:     35,
	}
	if info != want {
		t.Fatalf("info = %+v, want %+v", info, want)
	}
}

func TestLookupCachesProcessJoin(t *testing.T) {
	home := t.TempDir()
	install(t, home, "--work-proj--/2026-01-01T10-00-00-000Z_01abc.jsonl", "testdata/session_basic.jsonl")
	var calls int
	r := runner{cwd: "/work/proj", args: "pi", lstart: localStart(10, 0, 1), calls: &calls}
	p := pi.NewWithRunner(home, r.run)
	if _, ok := p.Lookup(pid); !ok {
		t.Fatal("first Lookup failed")
	}
	first := calls
	if first == 0 {
		t.Fatal("first Lookup ran no process probes")
	}
	if _, ok := p.Lookup(pid); !ok {
		t.Fatal("second Lookup failed")
	}
	if calls != first {
		t.Fatalf("second Lookup ran %d more probes, want the cached join", calls-first)
	}
}

func TestLookupCachesNegativeJoin(t *testing.T) {
	home := t.TempDir()
	var calls int
	r := runner{cwd: "/work/proj", args: "/opt/homebrew/bin/node /tmp/server.js", calls: &calls}
	p := pi.NewWithRunner(home, r.run)
	if _, ok := p.Lookup(pid); ok {
		t.Fatal("Lookup matched a non-pi process")
	}
	first := calls
	if _, ok := p.Lookup(pid); ok {
		t.Fatal("second Lookup matched a non-pi process")
	}
	if calls != first {
		t.Fatalf("second Lookup ran %d more probes, want the cached negative join", calls-first)
	}
}

func TestLookupBoundsSessionScanToNewestFiles(t *testing.T) {
	home := t.TempDir()
	installStore(t, home)
	dir := filepath.Join(home, ".pi", "agent", "sessions", "--work-proj--")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	match := writeSession(t, home, "--work-proj--/old.jsonl",
		sessionLine(localTime(10, 0, 0), "/work/proj"),
		modelLine(localTime(10, 0, 1), "old-model"))
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.Local)
	if err := os.Chtimes(match, base, base); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 25; i++ {
		path := writeSession(t, home, "--work-proj--/new-"+itoa(int64(i))+".jsonl",
			sessionLine(localTime(13, 0, i), "/other"),
			modelLine(localTime(13, 0, i), "other-model"))
		at := base.Add(time.Duration(i+1) * time.Minute)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}

	r := runner{cwd: "/work/proj", args: "pi", lstart: localStart(10, 0, 1)}
	info, ok := pi.NewWithRunner(home, r.run).Lookup(pid)
	if !ok {
		t.Fatal("a pi process must still match")
	}
	if info != (harness.Info{Turns: model.NA, CtxPct: model.NA, TokensIn: model.NA, TokensOut: model.NA, Cache: model.NA}) {
		t.Fatalf("info = %+v, want unknown from a scan limited to the newest files", info)
	}
}

func TestLookupPicksNearestSession(t *testing.T) {
	home := t.TempDir()
	installStore(t, home)
	writeSession(t, home, "--work-proj--/2026-01-01T10-00-00-000Z_old.jsonl",
		sessionLine(localTime(10, 0, 0), "/work/proj"),
		modelLine(localTime(10, 0, 1), "old-model"),
		userLine(localTime(10, 0, 2)),
		assistantLine(localTime(10, 0, 3), "old-model", "low", 1, 1, 0, 0, 0))
	newer := writeSession(t, home, "--work-proj--/2026-01-01T11-00-00-000Z_new.jsonl",
		sessionLine(localTime(11, 0, 0), "/work/proj"),
		modelLine(localTime(11, 0, 1), "new-model"),
		userLine(localTime(11, 0, 2)),
		assistantLine(localTime(11, 0, 3), "new-model", "high", 1, 1, 0, 0, 0))
	r := runner{cwd: "/work/proj", args: "pi", lstart: localStart(11, 0, 1)}
	info, ok := pi.NewWithRunner(home, r.run).Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info.Model != "new-model" || info.Effort != "high" {
		t.Fatalf("info = %+v, want the newer session", info)
	}
	if _, err := os.Stat(newer); err != nil {
		t.Fatal(err)
	}
}

func TestLookupRejectsOtherProcess(t *testing.T) {
	home := t.TempDir()
	install(t, home, "--work-proj--/2026-01-01T10-00-00-000Z_01abc.jsonl", "testdata/session_basic.jsonl")
	for name, args := range map[string]string{
		"server": "/opt/homebrew/bin/node /tmp/server.js --port 3000",
		"prompt mentions pi": "/opt/homebrew/bin/node /tmp/server.js pi is a node CLI and " +
			"~/.pi/agent exists",
	} {
		t.Run(name, func(t *testing.T) {
			r := runner{cwd: "/work/proj", args: args, lstart: localStart(10, 0, 1)}
			p := pi.NewWithRunner(home, r.run)
			if _, ok := p.Lookup(pid); ok {
				t.Fatal("Lookup matched a non-pi process")
			}
		})
	}
	r := runner{cwd: "/work/proj", args: "pi", lstart: localStart(10, 0, 1)}
	if _, ok := pi.NewWithRunner(home, r.run).Lookup(0); ok {
		t.Fatal("Lookup accepted pid 0")
	}
}

func TestLookupNoSessionReturnsUnknown(t *testing.T) {
	home := t.TempDir()
	r := runner{cwd: "/work/proj", args: "pi", lstart: localStart(10, 0, 1)}
	info, ok := pi.NewWithRunner(home, r.run).Lookup(pid)
	if !ok {
		t.Fatal("a pi process must match even without a session file")
	}
	if info != (harness.Info{Turns: model.NA, CtxPct: model.NA, TokensIn: model.NA, TokensOut: model.NA, Cache: model.NA}) {
		t.Fatalf("info = %+v, want unknown", info)
	}
}

func TestLookupMissingContextWindow(t *testing.T) {
	home := t.TempDir()
	install(t, home, "--work-proj--/2026-01-01T10-00-00-000Z_01abc.jsonl", "testdata/session_basic.jsonl")
	r := runner{cwd: "/work/proj", args: "pi", lstart: localStart(10, 0, 1)}
	info, ok := pi.NewWithRunner(home, r.run).Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info.CtxPct != model.NA || info.TokensIn != 150 || info.Model != "gpt-5.5" {
		t.Fatalf("info = %+v", info)
	}
}

func TestLookupSkipsOversizedLines(t *testing.T) {
	home := t.TempDir()
	installStore(t, home)
	path := writeSession(t, home, "--work-proj--/2026-01-01T10-00-00-000Z_01abc.jsonl",
		sessionLine(localTime(10, 0, 0), "/work/proj"),
		modelLine(localTime(10, 0, 1), "old-model"),
		userLine(localTime(10, 0, 2)))
	p := pi.NewWithRunner(home, runner{cwd: "/work/proj", args: "pi", lstart: localStart(10, 0, 1)}.run)
	if _, ok := p.Lookup(pid); !ok {
		t.Fatal("first Lookup failed")
	}

	appendFile(t, path,
		`{"type":"message","id":"big","parentId":null,"timestamp":"`+localTime(10, 0, 3)+`","message":{"role":"toolResult","content":"`+strings.Repeat("x", 8<<20+2)+`"}}`+"\n"+
			userLine(localTime(10, 0, 4))+"\n"+
			assistantLine(localTime(10, 0, 5), "m1", "high", 5, 2, 0, 0, 0)+"\n")

	info, ok := p.Lookup(pid)
	if !ok {
		t.Fatal("second Lookup failed")
	}
	if info.Model != "m1" || info.TokensIn != 5 || info.Turns != 2 {
		t.Fatalf("info = %+v, want lines after the oversized one", info)
	}
	if got := p.BadLines(); got != 1 {
		t.Fatalf("BadLines = %d, want 1 oversized line counted", got)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestLookupSkipsMalformedLines(t *testing.T) {
	home := t.TempDir()
	installStore(t, home)
	path := writeSession(t, home, "--work-proj--/2026-01-01T10-00-00-000Z_01abc.jsonl",
		sessionLine(localTime(10, 0, 0), "/work/proj"),
		`{"type":"broken"`,
		modelLine(localTime(10, 0, 1), "m1"),
		`[]`,
		userLine(localTime(10, 0, 2)),
		assistantLine(localTime(10, 0, 3), "m1", "high", 5, 2, 0, 0, 0))
	r := runner{cwd: "/work/proj", args: "pi", lstart: localStart(10, 0, 1)}
	p := pi.NewWithRunner(home, r.run)
	info, ok := p.Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info.TokensIn != 5 || info.Model != "m1" || info.Approx {
		t.Fatalf("info = %+v", info)
	}
	if got := p.BadLines(); got != 2 {
		t.Fatalf("BadLines = %d, want 2", got)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
}

func TestLookupSanitizesModelAndEffort(t *testing.T) {
	home := t.TempDir()
	writeSession(t, home, "--work-proj--/2026-01-01T10-00-00-000Z_01abc.jsonl",
		sessionLine(localTime(10, 0, 0), "/work/proj"),
		modelLine(localTime(10, 0, 1), "x\u001b]0;evil\u0007y"),
		thinkingLine(localTime(10, 0, 2), "high\u001b[2J"))
	r := runner{cwd: "/work/proj", args: "pi", lstart: localStart(10, 0, 1)}
	info, ok := pi.NewWithRunner(home, r.run).Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info.Model != "xy" || info.Effort != "high" {
		t.Fatalf("Model = %q, Effort = %q", info.Model, info.Effort)
	}
}

func TestSecondLookupReadsOnlyNewBytes(t *testing.T) {
	p, home := newProvider(t)
	if _, ok := p.Lookup(pid); !ok {
		t.Fatal("first Lookup failed")
	}
	path := filepath.Join(home, ".pi", "agent", "sessions", "--work-proj--", "2026-01-01T10-00-00-000Z_01abc.jsonl")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	b = bytes.Replace(b, []byte(`"input":100`), []byte(`"input":999999`), 1)
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(userLine(localTime(10, 0, 4)) + "\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	info, ok := p.Lookup(pid)
	if !ok {
		t.Fatal("second Lookup failed")
	}
	// The in-place edit changed the head, so the file is rescanned once.
	if info.TokensIn != 1000049 {
		t.Fatalf("second Lookup did not rescan the rewritten file: %+v", info)
	}
	if info.Turns != 3 {
		t.Fatalf("Turns = %d, want 3", info.Turns)
	}
}

func TestFirstLookupCountsTheWholeFile(t *testing.T) {
	home := t.TempDir()
	installStore(t, home)
	path := filepath.Join(home, ".pi", "agent", "sessions", "--work-proj--", "2026-01-01T10-00-00-000Z_01abc.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	b.WriteString(sessionLine(localTime(10, 0, 0), "/work/proj") + "\n")
	b.WriteString(modelLine(localTime(10, 0, 1), "old-model") + "\n")
	b.WriteString(assistantLine(localTime(10, 0, 2), "old-model", "low", 999999, 1, 0, 0, 0) + "\n")
	for i := 0; i < 300; i++ {
		b.WriteString(`{"type":"message","id":"x","parentId":null,"timestamp":"` + localTime(10, 0, 3) + `","message":{"role":"toolResult","content":"` + strings.Repeat("x", 900) + `"}}` + "\n")
	}
	b.WriteString(modelLine(localTime(10, 1, 0), "new-model") + "\n")
	b.WriteString(thinkingLine(localTime(10, 1, 1), "high") + "\n")
	b.WriteString(userLine(localTime(10, 1, 2)) + "\n")
	b.WriteString(assistantLine(localTime(10, 1, 3), "new-model", "high", 5, 2, 1, 0, 0) + "\n")
	if err := os.WriteFile(path, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() <= 256<<10 {
		t.Fatalf("fixture is %d bytes, want > 256 KiB", fi.Size())
	}
	r := runner{cwd: "/work/proj", args: "pi", lstart: localStart(10, 0, 1)}
	info, ok := pi.NewWithRunner(home, r.run).Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	want := harness.Info{
		Model:     "new-model",
		Effort:    "high",
		Turns:     1,
		CtxPct:    1,
		TokensIn:  1000004,
		TokensOut: 3,
		Cache:     1,
		Approx:    false,
	}
	if info != want {
		t.Fatalf("info = %+v, want %+v", info, want)
	}
}

func TestContextSkipsAZeroUsageLastTurn(t *testing.T) {
	home := t.TempDir()
	installStore(t, home)
	writeSession(t, home, "--work-proj--/2026-01-01T10-00-00-000Z_01abc.jsonl",
		sessionLine(localTime(9, 59, 59), "/work/proj"),
		modelLine(localTime(10, 0, 0), "deepseek-v4.1-flash"),
		userLine(localTime(10, 0, 1)),
		assistantLine(localTime(10, 0, 2), "deepseek-v4.1-flash", "high", 1280, 475, 38656, 0, 207),
		userLine(localTime(10, 0, 3)),
		// An aborted turn writes a zero usage record after a real one.
		assistantLine(localTime(10, 0, 4), "deepseek-v4.1-flash", "high", 0, 0, 0, 0, 0))
	r := runner{cwd: "/work/proj", args: "pi", lstart: localStart(10, 0, 1)}

	info, ok := pi.NewWithRunner(home, r.run).Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info.CtxPct != 4 {
		t.Fatalf("CtxPct = %d, want 4 from 40411 of the model's 1M window", info.CtxPct)
	}
	if info.TokensIn != 1280 || info.TokensOut != 475 || info.Cache != 38656 {
		t.Fatalf("counters = %+v", info)
	}
}

func TestAllZeroUsageKeepsZeroContext(t *testing.T) {
	home := t.TempDir()
	installStore(t, home)
	writeSession(t, home, "--work-proj--/2026-01-01T10-00-00-000Z_01abc.jsonl",
		sessionLine(localTime(9, 59, 59), "/work/proj"),
		modelLine(localTime(10, 0, 0), "deepseek-v4.1-flash"),
		assistantLine(localTime(10, 0, 2), "deepseek-v4.1-flash", "high", 0, 0, 0, 0, 0))
	r := runner{cwd: "/work/proj", args: "pi", lstart: localStart(10, 0, 1)}

	info, ok := pi.NewWithRunner(home, r.run).Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info.CtxPct != 0 || info.TokensIn != 0 || info.Model != "deepseek-v4.1-flash" {
		t.Fatalf("info = %+v, want a real zero turn", info)
	}
}

func TestLookupResetsOnTruncation(t *testing.T) {
	p, home := newProvider(t)
	if _, ok := p.Lookup(pid); !ok {
		t.Fatal("first Lookup failed")
	}
	path := filepath.Join(home, ".pi", "agent", "sessions", "--work-proj--", "2026-01-01T10-00-00-000Z_01abc.jsonl")
	if err := os.WriteFile(path, []byte(
		sessionLine(localTime(10, 0, 0), "/work/proj")+"\n"+
			modelLine(localTime(10, 0, 1), "fresh-model")+"\n"+
			userLine(localTime(10, 0, 2))+"\n"+
			assistantLine(localTime(10, 0, 3), "fresh-model", "low", 7, 1, 0, 0, 0)+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, ok := p.Lookup(pid)
	if !ok {
		t.Fatal("Lookup after truncation failed")
	}
	if info.Model != "fresh-model" || info.TokensIn != 7 || info.Turns != 1 {
		t.Fatalf("stale offsets after truncation: %+v", info)
	}
}
