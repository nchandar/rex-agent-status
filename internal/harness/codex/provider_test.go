package codex_test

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
	"github.com/nchandar/rex-agent-status/internal/harness/codex"
	"github.com/nchandar/rex-agent-status/internal/model"
)

var _ harness.Provider = codex.New("")

const pid = 4242

type runner struct {
	openPath string
	cwd      string
	comm     string
	lstart   string
	fail     bool
	calls    *int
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
		return []byte("p4242\nfcwd\nn" + r.cwd + "\n"), nil
	case name == "lsof":
		if r.openPath == "" {
			return []byte("p4242\nfcwd\nn/work/proj\n"), nil
		}
		return []byte("p4242\nfcwd\nn" + r.openPath + "\nf1\nn/dev/null\n"), nil
	case name == "ps" && has(args, "comm="):
		if r.comm == "" {
			return nil, errors.New("no comm")
		}
		return []byte(r.comm + "\n"), nil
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

func install(t *testing.T, home, rel, src string) string {
	t.Helper()
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(home, ".codex", "sessions", rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeRollout(t *testing.T, home, rel string, lines ...string) string {
	t.Helper()
	path := filepath.Join(home, ".codex", "sessions", rel)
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

// localTime renders a wall-clock time in the test process's zone as UTC, so
// process-start matching does not depend on the machine's TZ.
func localTime(h, m, s int) string {
	return time.Date(2026, 1, 1, h, m, s, 0, time.Local).UTC().Format(time.RFC3339Nano)
}

func sessionLine(ts, cwd string) string {
	return `{"timestamp":"` + ts + `","type":"session_meta","payload":{"id":"01abc","timestamp":"` + ts + `","cwd":"` + cwd + `","source":"cli"}}`
}

func turnLine(ts, modelName, effort string) string {
	m, _ := json.Marshal(modelName)
	e, _ := json.Marshal(effort)
	return `{"timestamp":"` + ts + `","type":"turn_context","payload":{"model":` + string(m) + `,"effort":` + string(e) + `}}`
}

func tokenLine(ts string, total, last int64, window int) string {
	return `{"timestamp":"` + ts + `","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":` +
		itoa(total) + `,"cached_input_tokens":` + itoa(total/2) + `,"cache_write_input_tokens":0,"output_tokens":50,"reasoning_output_tokens":10,"total_tokens":` +
		itoa(total+50) + `},"last_token_usage":{"input_tokens":` + itoa(last) + `,"cached_input_tokens":0,"cache_write_input_tokens":0,"output_tokens":10,"reasoning_output_tokens":2,"total_tokens":` +
		itoa(last) + `},"model_context_window":` + itoa(int64(window)) + `}}}`
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

func newProvider(t *testing.T) (*codex.Provider, string) {
	t.Helper()
	home := t.TempDir()
	path := install(t, home, "2026/01/01/rollout-2026-01-01T10-00-00-01abc.jsonl", "testdata/rollout_basic.jsonl")
	return codex.NewWithRunner(home, runner{openPath: path, comm: "codex"}.run), home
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

func TestLookupReadsModelEffortTurnsAndTokens(t *testing.T) {
	home := t.TempDir()
	path := install(t, home, "2026/01/01/rollout-2026-01-01T10-00-00-01abc.jsonl", "testdata/rollout_basic.jsonl")
	p := codex.NewWithRunner(home, runner{openPath: path, comm: "codex"}.run)
	if p.Name() != "codex" {
		t.Fatalf("Name = %q", p.Name())
	}
	info, ok := p.Lookup(pid)
	if !ok {
		t.Fatal("Lookup returned false for a known pid")
	}
	want := harness.Info{
		Model:     "gpt-5.2-codex",
		Effort:    "high",
		Turns:     1,
		CtxPct:    21,
		TokensIn:  1000,
		TokensOut: 50,
		Cache:     420,
	}
	if info != want {
		t.Fatalf("info = %+v, want %+v", info, want)
	}
}

func TestLookupFallsBackToCwdAndNearestStart(t *testing.T) {
	home := t.TempDir()
	writeRollout(t, home, "2026/01/01/rollout-2026-01-01T10-00-00-old.jsonl",
		sessionLine(localTime(10, 0, 0), "/work/proj"),
		turnLine(localTime(10, 0, 1), "old-model", "low"))
	newer := writeRollout(t, home, "2026/01/01/rollout-2026-01-01T11-00-00-new.jsonl",
		sessionLine(localTime(11, 0, 0), "/work/proj"),
		turnLine(localTime(11, 0, 1), "new-model", "high"))

	start := time.Date(2026, 1, 1, 11, 0, 1, 0, time.Local)
	p := codex.NewWithRunner(home, runner{
		cwd:    "/work/proj",
		comm:   "codex",
		lstart: start.Format("Mon Jan _2 15:04:05 2006"),
	}.run)
	info, ok := p.Lookup(pid)
	if !ok {
		t.Fatal("cwd fallback did not match a codex process")
	}
	if info.Model != "new-model" || info.Effort != "high" || info.Approx {
		t.Fatalf("info = %+v, want new-model/high without a truncation marker", info)
	}
	if _, err := os.Stat(newer); err != nil {
		t.Fatal(err)
	}
}

func TestLookupBoundsCwdScanToNewestFiles(t *testing.T) {
	home := t.TempDir()
	start := time.Date(2026, 1, 1, 11, 0, 1, 0, time.Local)
	match := writeRollout(t, home, "2026/01/01/rollout-2026-01-01T10-00-00-old.jsonl",
		sessionLine(localTime(10, 0, 0), "/work/proj"),
		turnLine(localTime(10, 0, 1), "old-model", "low"))
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.Local)
	if err := os.Chtimes(match, base, base); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 25; i++ {
		path := writeRollout(t, home, "2026/01/01/rollout-2026-01-01T13-00-"+itoa(int64(i))+".jsonl",
			sessionLine(localTime(13, 0, i), "/other"),
			turnLine(localTime(13, 0, i), "other-model", "low"))
		at := base.Add(time.Duration(i+1) * time.Minute)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}

	p := codex.NewWithRunner(home, runner{
		cwd:    "/work/proj",
		comm:   "codex",
		lstart: start.Format("Mon Jan _2 15:04:05 2006"),
	}.run)
	if _, ok := p.Lookup(pid); ok {
		t.Fatal("Lookup accepted a rollout outside the newest files")
	}
}

func TestLookupCwdFallbackNeedsCodexProcess(t *testing.T) {
	home := t.TempDir()
	writeRollout(t, home, "2026/01/01/rollout-2026-01-01T10-00-00-01abc.jsonl",
		sessionLine("2026-01-01T10:00:00.000Z", "/work/proj"),
		turnLine("2026-01-01T10:00:01.000Z", "m", "high"))
	p := codex.NewWithRunner(home, runner{cwd: "/work/proj", comm: "node"}.run)
	if _, ok := p.Lookup(pid); ok {
		t.Fatal("cwd fallback matched a non-codex process")
	}
}

func TestLookupRejectsOpenPathOutsideSessions(t *testing.T) {
	home := t.TempDir()
	outside := filepath.Join(t.TempDir(), "rollout-2026-01-01T10-00-00-x.jsonl")
	if err := os.WriteFile(outside, []byte(sessionLine("2026-01-01T10:00:00.000Z", "/work/proj")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := codex.NewWithRunner(home, runner{openPath: outside, comm: "node"}.run)
	if _, ok := p.Lookup(pid); ok {
		t.Fatal("Lookup accepted a rollout outside the sessions dir")
	}
}

func TestLookupUnknownPid(t *testing.T) {
	home := t.TempDir()
	p := codex.NewWithRunner(home, runner{fail: true}.run)
	if _, ok := p.Lookup(9999); ok {
		t.Fatal("Lookup returned true with no rollout")
	}
}

func TestSecondLookupReadsOnlyNewBytes(t *testing.T) {
	p, home := newProvider(t)
	if _, ok := p.Lookup(pid); !ok {
		t.Fatal("first Lookup failed")
	}

	path := filepath.Join(home, ".codex", "sessions", "2026/01/01/rollout-2026-01-01T10-00-00-01abc.jsonl")
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	b = bytes.Replace(b, []byte(`"input_tokens":1000`), []byte(`"input_tokens":999999`), 1)
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	appended := turnLine("2026-01-01T10:01:00.000Z", "gpt-5.2-codex", "high")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(appended + "\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	info, ok := p.Lookup(pid)
	if !ok {
		t.Fatal("second Lookup failed")
	}
	// The in-place edit changed the head, so the file is rescanned once and the
	// cumulative token_count it holds is exact.
	if info.TokensIn != 999999 || info.TokensOut != 50 {
		t.Fatalf("second Lookup did not rescan the rewritten file: %+v", info)
	}
	if info.Turns != 2 {
		t.Fatalf("Turns = %d, want 2", info.Turns)
	}
}

func TestFirstLookupCountsTheWholeFile(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".codex", "sessions", "2026/01/01/rollout-2026-01-01T10-00-00-01abc.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	b.WriteString(sessionLine("2026-01-01T10:00:00.000Z", "/work/proj") + "\n")
	b.WriteString(turnLine("2026-01-01T10:00:01.000Z", "old-model", "low") + "\n")
	b.WriteString(tokenLine("2026-01-01T10:00:02.000Z", 999999, 999999, 1000) + "\n")
	for i := 0; i < 300; i++ {
		b.WriteString(`{"type":"event_msg","payload":{"type":"note","data":"` + strings.Repeat("x", 900) + `"}}` + "\n")
	}
	b.WriteString(turnLine("2026-01-01T10:01:00.000Z", "new-model", "high") + "\n")
	b.WriteString(tokenLine("2026-01-01T10:01:01.000Z", 42, 30, 100) + "\n")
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

	info, ok := codex.NewWithRunner(home, runner{openPath: path}.run).Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	want := harness.Info{
		Model:     "new-model",
		Effort:    "high",
		Turns:     2,
		CtxPct:    30,
		TokensIn:  42,
		TokensOut: 50,
		Cache:     21,
		Approx:    false,
	}
	if info != want {
		t.Fatalf("info = %+v, want %+v", info, want)
	}
}

func TestLookupSkipsOversizedLines(t *testing.T) {
	home := t.TempDir()
	path := writeRollout(t, home, "2026/01/01/rollout-2026-01-01T10-00-00-01abc.jsonl",
		sessionLine("2026-01-01T10:00:00.000Z", "/work/proj"),
		turnLine("2026-01-01T10:00:01.000Z", "old", "low"))
	p := codex.NewWithRunner(home, runner{openPath: path}.run)
	if _, ok := p.Lookup(pid); !ok {
		t.Fatal("first Lookup failed")
	}

	appendFile(t, path,
		`{"type":"event_msg","payload":{"type":"note","data":"`+strings.Repeat("x", 8<<20+2)+`"}}`+"\n"+
			turnLine("2026-01-01T10:00:02.000Z", "m1", "high")+"\n"+
			tokenLine("2026-01-01T10:00:03.000Z", 100, 10, 100)+"\n")

	// One Lookup stops at its time budget, and an 8 MiB line under the race
	// detector can use it all on a slow runner; the app resumes on its next
	// refresh, so the test does the same.
	var info harness.Info
	for range 100 {
		var ok bool
		if info, ok = p.Lookup(pid); !ok {
			t.Fatal("second Lookup failed")
		}
		if info.Model == "m1" && info.TokensIn == 100 && info.Turns == 2 {
			break
		}
	}
	if info.Model != "m1" || info.TokensIn != 100 || info.Turns != 2 {
		t.Fatalf("info = %+v, want lines after the oversized one", info)
	}
	if got := p.BadLines(); got != 1 {
		t.Fatalf("BadLines = %d, want 1 oversized line counted", got)
	}
}

func TestLookupSkipsMalformedLines(t *testing.T) {
	home := t.TempDir()
	path := writeRollout(t, home, "2026/01/01/rollout-2026-01-01T10-00-00-01abc.jsonl",
		sessionLine("2026-01-01T10:00:00.000Z", "/work/proj"),
		`{"type":"broken"`,
		turnLine("2026-01-01T10:00:01.000Z", "m1", "high"),
		`[]`,
		tokenLine("2026-01-01T10:00:02.000Z", 100, 10, 100))
	p := codex.NewWithRunner(home, runner{openPath: path}.run)

	info, ok := p.Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info.TokensIn != 100 || info.Model != "m1" || info.Approx {
		t.Fatalf("info = %+v", info)
	}
	if got := p.BadLines(); got != 2 {
		t.Fatalf("BadLines = %d, want 2", got)
	}
	again, ok := p.Lookup(pid)
	if !ok {
		t.Fatal("second Lookup failed")
	}
	if again != info {
		t.Fatalf("second Lookup changed info: %+v", again)
	}
	if got := p.BadLines(); got != 2 {
		t.Fatalf("BadLines = %d after second Lookup, want 2", got)
	}
}

func TestLookupSanitizesModelAndEffort(t *testing.T) {
	home := t.TempDir()
	path := writeRollout(t, home, "2026/01/01/rollout-2026-01-01T10-00-00-01abc.jsonl",
		sessionLine("2026-01-01T10:00:00.000Z", "/work/proj"),
		turnLine("2026-01-01T10:00:01.000Z", "x\u001b]0;evil\u0007y", "high\u001b[2J"))
	info, ok := codex.NewWithRunner(home, runner{openPath: path}.run).Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info.Model != "xy" || info.Effort != "high" {
		t.Fatalf("Model = %q, Effort = %q", info.Model, info.Effort)
	}
}

func TestLookupMissingUsageKeepsSession(t *testing.T) {
	home := t.TempDir()
	path := writeRollout(t, home, "2026/01/01/rollout-2026-01-01T10-00-00-01abc.jsonl",
		sessionLine("2026-01-01T10:00:00.000Z", "/work/proj"),
		turnLine("2026-01-01T10:00:01.000Z", "m", "high"))
	info, ok := codex.NewWithRunner(home, runner{openPath: path}.run).Lookup(pid)
	if !ok {
		t.Fatal("Lookup must recognize a rollout without token counts")
	}
	want := harness.Info{
		Model:     "m",
		Effort:    "high",
		Turns:     1,
		CtxPct:    model.NA,
		TokensIn:  model.NA,
		TokensOut: model.NA,
		Cache:     model.NA,
	}
	if info != want {
		t.Fatalf("info = %+v, want %+v", info, want)
	}
}

func TestLookupWaitsForCompleteLine(t *testing.T) {
	home := t.TempDir()
	full := turnLine("2026-01-01T10:00:01.000Z", "m", "high") + "\n"
	path := writeRollout(t, home, "2026/01/01/rollout-2026-01-01T10-00-00-01abc.jsonl",
		sessionLine("2026-01-01T10:00:00.000Z", "/work/proj"))
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(full[:20]); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	p := codex.NewWithRunner(home, runner{openPath: path}.run)
	info, ok := p.Lookup(pid)
	if !ok {
		t.Fatal("first Lookup failed")
	}
	if info.Turns != 0 {
		t.Fatalf("partial line was consumed: %+v", info)
	}
	f, err = os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(full[20:]); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	info, ok = p.Lookup(pid)
	if !ok {
		t.Fatal("second Lookup failed")
	}
	if info.Turns != 1 || info.Model != "m" {
		t.Fatalf("completed line not read: %+v", info)
	}
}

func TestLookupResetsOnTruncation(t *testing.T) {
	p, home := newProvider(t)
	if _, ok := p.Lookup(pid); !ok {
		t.Fatal("first Lookup failed")
	}
	path := filepath.Join(home, ".codex", "sessions", "2026/01/01/rollout-2026-01-01T10-00-00-01abc.jsonl")
	if err := os.WriteFile(path, []byte(
		sessionLine("2026-01-01T10:00:00.000Z", "/work/proj")+"\n"+
			turnLine("2026-01-01T10:00:01.000Z", "fresh-model", "low")+"\n"+
			tokenLine("2026-01-01T10:00:02.000Z", 7, 7, 100)+"\n"), 0o644); err != nil {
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
