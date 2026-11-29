package claude_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/nchandar/rex-agent-status/internal/harness"
	"github.com/nchandar/rex-agent-status/internal/harness/claude"
	"github.com/nchandar/rex-agent-status/internal/model"
)

var _ harness.Provider = claude.New("")

const (
	pid       = 4242
	sessionID = "7f3a-abc"
)

// writeFile puts untrusted fixture bytes under the temp home only.
func writeFile(t testing.TB, home, rel string, data []byte) {
	t.Helper()
	path := filepath.Join(home, ".claude", rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// install copies a fixture into a temp home so no test touches ~/.claude.
func install(t testing.TB, home, src, dst string) {
	t.Helper()
	b, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, home, dst, b)
}

func newProvider(t testing.TB) (*claude.Provider, string) {
	t.Helper()
	home := t.TempDir()
	install(t, home, "testdata/session.json", "sessions/4242.json")
	install(t, home, "testdata/transcript_basic.jsonl", "projects/-work-proj/"+sessionID+".jsonl")
	return claude.New(home), home
}

func TestWarmLookupDoesNotAllocateAReadBuffer(t *testing.T) {
	p, _ := newProvider(t)
	if _, ok := p.Lookup(pid); !ok {
		t.Fatal("warm-up Lookup failed")
	}
	// An unchanged file ends at the offset; the reader's 64 KB buffer is wasted.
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

func TestLookupReadsModelTurnsAndTokens(t *testing.T) {
	p, _ := newProvider(t)
	if p.Name() != "claude" {
		t.Fatalf("Name = %q", p.Name())
	}
	info, ok := p.Lookup(pid)
	if !ok {
		t.Fatal("Lookup returned false for a known pid")
	}
	want := harness.Info{
		Model:     "claude-opus-4-1",
		Turns:     2,
		CtxPct:    1,
		TokensIn:  107,
		TokensOut: 23,
		Cache:     3050,
	}
	if info != want {
		t.Fatalf("info = %+v, want %+v", info, want)
	}
}

func TestLookupCountsMessageUsageOnceAndSkipsToolResults(t *testing.T) {
	home := t.TempDir()
	install(t, home, "testdata/session.json", "sessions/4242.json")
	install(t, home, "testdata/transcript_multiblock.jsonl", "projects/-work-proj/"+sessionID+".jsonl")

	info, ok := claude.New(home).Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info.Turns != 2 {
		t.Fatalf("Turns = %d, want 2 real user prompts", info.Turns)
	}
	if info.TokensIn != 105 || info.TokensOut != 12 || info.Cache != 70 {
		t.Fatalf("tokens = %+v, want each message counted once", info)
	}
	if info.Model != "claude-sonnet-4-5" {
		t.Fatalf("Model = %q", info.Model)
	}
}

func TestLookupContextUsesLastUsageAndDefaultWindow(t *testing.T) {
	home := t.TempDir()
	install(t, home, "testdata/session.json", "sessions/4242.json")
	writeFile(t, home, "projects/-work-proj/"+sessionID+".jsonl", []byte(
		`{"type":"assistant","message":{"id":"m1","model":"mystery-model","usage":{"input_tokens":100000}}}`+"\n"))

	info, ok := claude.New(home).Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info.CtxPct != 50 || info.Approx {
		t.Fatalf("CtxPct = %d Approx = %v, want 50/false from a complete read", info.CtxPct, info.Approx)
	}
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

func TestContextUsesTheModelsRealWindow(t *testing.T) {
	home := t.TempDir()
	install(t, home, "testdata/session.json", "sessions/4242.json")
	writeFile(t, home, "projects/-work-proj/"+sessionID+".jsonl", []byte(
		`{"type":"assistant","message":{"id":"m1","model":"claude-sonnet-5-5","usage":{"input_tokens":42000,"cache_read_input_tokens":0}}}`+"\n"))

	info, ok := claude.New(home).Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info.CtxPct != 4 {
		t.Fatalf("CtxPct = %d, want 4 from 42000 of the model's 1M window", info.CtxPct)
	}
	if info.Approx {
		t.Fatal("a complete read marked itself approximate")
	}
}

func TestContextNeverExceeds100(t *testing.T) {
	home := t.TempDir()
	install(t, home, "testdata/session.json", "sessions/4242.json")
	writeFile(t, home, "projects/-work-proj/"+sessionID+".jsonl", []byte(
		`{"type":"assistant","message":{"id":"m1","model":"unknown-model","usage":{"input_tokens":250000}}}`+"\n"))

	info, ok := claude.New(home).Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info.CtxPct != 100 {
		t.Fatalf("CtxPct = %d, want a clamp at 100", info.CtxPct)
	}
}

func TestLookupSkipsOversizedLines(t *testing.T) {
	home := t.TempDir()
	install(t, home, "testdata/session.json", "sessions/4242.json")
	writeFile(t, home, "projects/-work-proj/"+sessionID+".jsonl", []byte(
		`{"type":"user","message":{"role":"user","content":"first"}}`+"\n"))
	p := claude.New(home)
	if _, ok := p.Lookup(pid); !ok {
		t.Fatal("first Lookup failed")
	}

	appendFile(t, transcriptFile(home),
		padLine(t, 8<<20+2)+
			`{"type":"user","message":{"role":"user","content":"hi"}}`+"\n"+
			`{"type":"assistant","message":{"id":"m","model":"m","usage":{"input_tokens":3}}}`+"\n")

	// One Lookup stops at its time budget, and an 8 MiB line under the race
	// detector can use it all on a slow runner; the app resumes on its next
	// refresh, so the test does the same.
	var info harness.Info
	for range 100 {
		var ok bool
		if info, ok = p.Lookup(pid); !ok {
			t.Fatal("second Lookup failed")
		}
		if info.Turns == 2 && info.TokensIn == 3 {
			break
		}
	}
	if info.Turns != 2 || info.TokensIn != 3 {
		t.Fatalf("info = %+v, want lines after the oversized one", info)
	}
	if got := p.BadLines(); got != 1 {
		t.Fatalf("BadLines = %d, want 1 oversized line counted", got)
	}
}

func TestLookupUnknownPid(t *testing.T) {
	p, _ := newProvider(t)
	if _, ok := p.Lookup(9999); ok {
		t.Fatal("Lookup returned true for a pid with no session file")
	}
}

func transcriptFile(home string) string {
	return filepath.Join(home, ".claude", "projects", "-work-proj", sessionID+".jsonl")
}

func TestSecondLookupReadsOnlyNewBytes(t *testing.T) {
	p, home := newProvider(t)
	if _, ok := p.Lookup(pid); !ok {
		t.Fatal("first Lookup failed")
	}

	// Rewrite an already-read line in place; a full reread would count 999.
	path := transcriptFile(home)
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	b = bytes.Replace(b, []byte(`"input_tokens":100`), []byte(`"input_tokens":999`), 1)
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
	appended := `{"type":"user","message":{"role":"user","content":"third"}}` + "\n"
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(appended); err != nil {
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
	// new value is exact.
	if info.TokensIn != 1006 || info.TokensOut != 23 {
		t.Fatalf("second Lookup did not rescan the rewritten file: %+v", info)
	}
	if info.Turns != 3 {
		t.Fatalf("Turns = %d, want 3", info.Turns)
	}
}

func TestFirstLookupCountsTheWholeTranscript(t *testing.T) {
	p, home := newProvider(t)
	path := transcriptFile(home)

	var b strings.Builder
	b.WriteString(`{"type":"assistant","message":{"model":"old-model","usage":{"input_tokens":999999}}}` + "\n")
	filler := `{"type":"progress","data":"` + strings.Repeat("x", 900) + `"}` + "\n"
	for i := 0; i < 300; i++ {
		b.WriteString(filler)
	}
	b.WriteString(`{"type":"user","message":{"role":"user","content":"t1"}}` + "\n")
	b.WriteString(`{"type":"assistant","message":{"model":"new-model","usage":{"input_tokens":5}}}` + "\n")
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

	info, ok := p.Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	want := harness.Info{
		Model:     "new-model",
		Turns:     1,
		CtxPct:    0,
		TokensIn:  1000004,
		TokensOut: 0,
		Cache:     0,
		Approx:    false,
	}
	if info != want {
		t.Fatalf("info = %+v, want %+v", info, want)
	}
	if got := p.BadLines(); got != 0 {
		t.Fatalf("BadLines = %d, want 0: the tail's partial line is not corruption", got)
	}
}

// padLine builds a valid, ignored JSONL line of exactly n bytes.
func padLine(t *testing.T, n int) string {
	t.Helper()
	head, tail := `{"type":"progress","data":"`, `"}`+"\n"
	if n < len(head)+len(tail) {
		t.Fatalf("padLine(%d) too short", n)
	}
	return head + strings.Repeat("x", n-len(head)-len(tail)) + tail
}

func TestFirstLookupStartsOnLineBoundary(t *testing.T) {
	home := t.TempDir()
	install(t, home, "testdata/session.json", "sessions/4242.json")

	prefix := padLine(t, 100)
	first := `{"type":"assistant","message":{"model":"boundary-model","usage":{"input_tokens":11}}}` + "\n"
	last := `{"type":"user","message":{"role":"user","content":"x"}}` + "\n" +
		`{"type":"assistant","message":{"model":"boundary-model-2","usage":{"input_tokens":7}}}` + "\n"
	filler := padLine(t, 256<<10-len(first)-len(last))
	writeFile(t, home, "projects/-work-proj/"+sessionID+".jsonl", []byte(prefix+first+filler+last))

	info, ok := claude.New(home).Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info.TokensIn != 18 || info.Turns != 1 || info.Model != "boundary-model-2" || info.Approx {
		t.Fatalf("info = %+v", info)
	}
}

func TestLookupSkipsMalformedLines(t *testing.T) {
	home := t.TempDir()
	install(t, home, "testdata/session.json", "sessions/4242.json")
	writeFile(t, home, "projects/-work-proj/"+sessionID+".jsonl", []byte(
		`{"type":"user","message":{"role":"user","content":"hi"}}`+"\n"+
			`{"type":"broken"`+"\n"+
			`{"type":"assistant","message":{"model":"m1","usage":{"input_tokens":10,"output_tokens":2}}}`+"\n"+
			`[]`+"\n"+
			`{"type":"assistant","message":{"model":"m2","usage":{"input_tokens":5,"output_tokens":1}}}`+"\n"))
	p := claude.New(home)

	info, ok := p.Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info.TokensIn != 15 || info.TokensOut != 3 || info.Model != "m2" || info.Approx {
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

func TestLookupSanitizesModel(t *testing.T) {
	home := t.TempDir()
	install(t, home, "testdata/session.json", "sessions/4242.json")
	writeFile(t, home, "projects/-work-proj/"+sessionID+".jsonl", []byte(
		`{"type":"assistant","message":{"model":"x\u001b]0;evil\u0007y","usage":{}}}`+"\n"))
	p := claude.New(home)

	info, ok := p.Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info.Model != "xy" {
		t.Fatalf("Model = %q, want sanitized %q", info.Model, "xy")
	}
}

// TestLookupFollowsAContinuedSession covers the live capture: Claude keeps the
// pid file on the old session id after continuing into a new transcript.
func TestLookupFollowsAContinuedSession(t *testing.T) {
	home := t.TempDir()
	install(t, home, "testdata/session.json", "sessions/4242.json")
	writeFile(t, home, "projects/-work-proj/"+sessionID+".jsonl", []byte(
		`{"type":"last-prompt","sessionId":"`+sessionID+`"}`+"\n"+
			`{"type":"continued-in","sessionId":"`+sessionID+`","continuedInSessionId":"next-session"}`+"\n"))
	writeFile(t, home, "projects/-work-proj/next-session.jsonl", []byte(
		`{"type":"user","message":{"role":"user","content":"go"}}`+"\n"+
			`{"type":"assistant","message":{"id":"m1","model":"next-model","usage":{"input_tokens":21,"output_tokens":4}}}`+"\n"))

	info, ok := claude.New(home).Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info.Model != "next-model" || info.Turns != 1 || info.TokensIn != 21 || info.TokensOut != 4 {
		t.Fatalf("info = %+v, want usage from the continued transcript", info)
	}
}

func TestLookupKeepsAStubWhenTheContinuationIsMissing(t *testing.T) {
	home := t.TempDir()
	install(t, home, "testdata/session.json", "sessions/4242.json")
	writeFile(t, home, "projects/-work-proj/"+sessionID+".jsonl", []byte(
		`{"type":"continued-in","sessionId":"`+sessionID+`","continuedInSessionId":"not-on-disk"}`+"\n"))

	info, ok := claude.New(home).Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info != harness.Unknown() {
		t.Fatalf("info = %+v, want unknown counters for a stub with no messages", info)
	}
}

func TestLookupAnEmptyTranscriptShowsUnknownNotZeros(t *testing.T) {
	home := t.TempDir()
	install(t, home, "testdata/session.json", "sessions/4242.json")
	writeFile(t, home, "projects/-work-proj/"+sessionID+".jsonl", []byte(
		`{"type":"last-prompt","sessionId":"`+sessionID+`"}`+"\n"+
			`{"type":"system","subtype":"init"}`+"\n"))

	info, ok := claude.New(home).Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info != harness.Unknown() {
		t.Fatalf("info = %+v, want unknown counters, not zeros", info)
	}
}

func TestLookupRejectsABadContinuationID(t *testing.T) {
	home := t.TempDir()
	install(t, home, "testdata/session.json", "sessions/4242.json")
	writeFile(t, home, "projects/-work-proj/"+sessionID+".jsonl", []byte(
		`{"type":"continued-in","continuedInSessionId":"../../escape"}`+"\n"))

	info, ok := claude.New(home).Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info != harness.Unknown() {
		t.Fatalf("info = %+v, want the stub unchanged as unknown", info)
	}
}

func TestLookupMissingTranscriptKeepsSession(t *testing.T) {
	home := t.TempDir()
	install(t, home, "testdata/session.json", "sessions/4242.json")
	p := claude.New(home)

	info, ok := p.Lookup(pid)
	if !ok {
		t.Fatal("Lookup must still recognize a session whose transcript is missing")
	}
	want := harness.Info{
		Turns:     model.NA,
		CtxPct:    model.NA,
		TokensIn:  model.NA,
		TokensOut: model.NA,
		Cache:     model.NA,
	}
	if info != want {
		t.Fatalf("info = %+v, want %+v", info, want)
	}
}

func TestLookupRejectsBadSessionFiles(t *testing.T) {
	cases := map[string]string{
		"malformed":     `{"pid":4242,`,
		"no session id": `{"pid":4242,"cwd":"/work/proj"}`,
		"no cwd":        `{"pid":4242,"sessionId":"abc"}`,
		"traversal":     `{"pid":4242,"sessionId":"../../escape","cwd":"/work/proj"}`,
		"pid mismatch":  `{"pid":1,"sessionId":"abc","cwd":"/work/proj"}`,
		"long id":       `{"pid":4242,"sessionId":"` + strings.Repeat("a", 129) + `","cwd":"/work/proj"}`,
		"oversized":     strings.Repeat(" ", 64<<10) + `{"pid":4242,"sessionId":"abc","cwd":"/work/proj"}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			writeFile(t, home, "sessions/4242.json", []byte(body))
			if _, ok := claude.New(home).Lookup(pid); ok {
				t.Fatalf("Lookup accepted %s", name)
			}
		})
	}
}

func TestLookupCwdSlug(t *testing.T) {
	cases := map[string]string{
		"/work/my.proj": "-work-my-proj",
		"/work/café":    "-work-caf-",
	}
	for cwd, dir := range cases {
		t.Run(cwd, func(t *testing.T) {
			home := t.TempDir()
			writeFile(t, home, "sessions/4242.json", []byte(`{"pid":4242,"sessionId":"abc","cwd":"`+cwd+`"}`))
			writeFile(t, home, "projects/"+dir+"/abc.jsonl", []byte(
				`{"type":"user","message":{"role":"user","content":"hi"}}`+"\n"+
					`{"type":"assistant","message":{"model":"m","usage":{"input_tokens":1}}}`+"\n"))

			info, ok := claude.New(home).Lookup(pid)
			if !ok {
				t.Fatalf("Lookup failed for cwd %q", cwd)
			}
			if info.Turns != 1 {
				t.Fatalf("Turns = %d, want 1", info.Turns)
			}
		})
	}
}

func TestLookupWaitsForCompleteLine(t *testing.T) {
	home := t.TempDir()
	install(t, home, "testdata/session.json", "sessions/4242.json")
	full := `{"type":"assistant","message":{"model":"m","usage":{"input_tokens":5}}}`
	writeFile(t, home, "projects/-work-proj/"+sessionID+".jsonl", []byte(
		`{"type":"user","message":{"role":"user","content":"x"}}`+"\n"+full[:20]))
	p := claude.New(home)

	info, ok := p.Lookup(pid)
	if !ok {
		t.Fatal("first Lookup failed")
	}
	if info != harness.Unknown() {
		t.Fatalf("partial line was consumed: %+v", info)
	}

	f, err := os.OpenFile(transcriptFile(home), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(full[20:] + "\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	info, ok = p.Lookup(pid)
	if !ok {
		t.Fatal("second Lookup failed")
	}
	if info.Turns != 1 || info.TokensIn != 5 || info.Model != "m" {
		t.Fatalf("completed line not read: %+v", info)
	}
}

func TestLookupResetsOnTruncation(t *testing.T) {
	p, home := newProvider(t)
	if _, ok := p.Lookup(pid); !ok {
		t.Fatal("first Lookup failed")
	}
	if err := os.WriteFile(transcriptFile(home), []byte(
		`{"type":"user","message":{"role":"user","content":"fresh"}}`+"\n"+
			`{"type":"assistant","message":{"model":"fresh-model","usage":{"input_tokens":42}}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	info, ok := p.Lookup(pid)
	if !ok {
		t.Fatal("Lookup after truncation failed")
	}
	if info.Model != "fresh-model" || info.Turns != 1 || info.TokensIn != 42 {
		t.Fatalf("stale offsets after truncation: %+v", info)
	}
}

// A transcript over the old 256 KB window is counted from byte zero.
func TestBigTranscriptCountsTheWholeFile(t *testing.T) {
	home := t.TempDir()
	install(t, home, "testdata/session.json", "sessions/4242.json")
	var b strings.Builder
	b.WriteString(`{"type":"user","message":{"role":"user","content":"first prompt"}}` + "\n")
	for i := 0; i < 400; i++ {
		b.WriteString(padLine(t, 900))
	}
	b.WriteString(`{"type":"assistant","message":{"id":"m1","model":"big-model","usage":{"input_tokens":10}}}` + "\n")
	// The same message id on a second content block must count once.
	b.WriteString(`{"type":"assistant","message":{"id":"m1","model":"big-model","usage":{"input_tokens":999}}}` + "\n")
	b.WriteString(`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"ok"}]}}` + "\n")
	b.WriteString(`{"type":"assistant","message":{"id":"m2","model":"big-model","usage":{"input_tokens":5,"output_tokens":3,"cache_read_input_tokens":7}}}` + "\n")
	writeFile(t, home, "projects/-work-proj/"+sessionID+".jsonl", []byte(b.String()))
	fi, err := os.Stat(transcriptFile(home))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() < 256<<10 {
		t.Fatalf("fixture is %d bytes, want over the old tail window", fi.Size())
	}

	info, ok := claude.New(home).Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info.Turns != 1 || info.TokensIn != 15 || info.TokensOut != 3 || info.Cache != 7 {
		t.Fatalf("info = %+v, want the exact totals over the whole file", info)
	}
	if info.Model != "big-model" || info.CtxPct != 0 || info.Approx {
		t.Fatalf("info = %+v, want model, context and an exact scan", info)
	}
}

// A later lookup adds only the appended bytes.
func TestAppendCountsOnlyNewBytes(t *testing.T) {
	p, home := newProvider(t)
	first, ok := p.Lookup(pid)
	if !ok {
		t.Fatal("first Lookup failed")
	}
	appendFile(t, transcriptFile(home),
		`{"type":"user","message":{"role":"user","content":"third"}}`+"\n"+
			`{"type":"assistant","message":{"id":"new","model":"claude-opus-4-1","usage":{"input_tokens":5,"output_tokens":1}}}`+"\n")
	second, ok := p.Lookup(pid)
	if !ok {
		t.Fatal("second Lookup failed")
	}
	if second.TokensIn != first.TokensIn+5 || second.TokensOut != first.TokensOut+1 || second.Turns != first.Turns+1 {
		t.Fatalf("second = %+v, first = %+v, want only the appended bytes", second, first)
	}
	if second.Approx {
		t.Fatal("a fully read append must stay exact")
	}
}

// The first prompt of a new session sits before the old tail window; it still
// counts as a turn.
func TestFirstPromptOutsideTheOldTailIsATurn(t *testing.T) {
	home := t.TempDir()
	install(t, home, "testdata/session.json", "sessions/4242.json")
	var b strings.Builder
	b.WriteString(`{"type":"user","message":{"role":"user","content":"hello"}}` + "\n")
	for i := 0; i < 500; i++ {
		b.WriteString(padLine(t, 800))
	}
	b.WriteString(`{"type":"assistant","message":{"id":"a","model":"m","usage":{"input_tokens":2}}}` + "\n")
	writeFile(t, home, "projects/-work-proj/"+sessionID+".jsonl", []byte(b.String()))
	info, ok := claude.New(home).Lookup(pid)
	if !ok {
		t.Fatal("Lookup failed")
	}
	if info.Turns != 1 {
		t.Fatalf("Turns = %d, want the first prompt counted", info.Turns)
	}
}

func BenchmarkLookup33MB(b *testing.B) {
	home := b.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".claude", "sessions"), 0o755); err != nil {
		b.Fatal(err)
	}
	session, err := os.ReadFile("testdata/session.json")
	if err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".claude", "sessions", "4242.json"), session, 0o644); err != nil {
		b.Fatal(err)
	}
	dir := filepath.Join(home, ".claude", "projects", "-work-proj")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		b.Fatal(err)
	}
	path := filepath.Join(dir, sessionID+".jsonl")
	b.StopTimer()
	f, err := os.Create(path)
	if err != nil {
		b.Fatal(err)
	}
	line := `{"type":"assistant","message":{"id":"%d","model":"claude-sonnet-5-5","usage":{"input_tokens":3,"output_tokens":2,"cache_read_input_tokens":7}}}` + "\n"
	for i := 0; i < 220000; i++ {
		if _, err := fmt.Fprintf(f, line, i); err != nil {
			b.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		b.Fatal(err)
	}
	if fi, err := os.Stat(path); err != nil || fi.Size() < 30<<20 {
		b.Fatalf("fixture size = %v, err = %v, want over 30 MB", fi.Size(), err)
	}
	b.StartTimer()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		p := claude.New(home)
		if _, ok := p.Lookup(pid); !ok {
			b.Fatal("Lookup failed")
		}
	}
}

func BenchmarkLookupNoChange(b *testing.B) {
	p, _ := newProvider(b)
	if _, ok := p.Lookup(pid); !ok {
		b.Fatal("warm-up Lookup failed")
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		p.Lookup(pid)
	}
}
