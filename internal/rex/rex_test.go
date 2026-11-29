package rex_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/nchandar/rex-agent-status/internal/fakerex"
	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/rex"
)

const (
	sessionMorning = "session:01a2243c-75bd-7a21-b26d-cdc21bbd0103"
	blockAgent     = "block:01a2247b-1c74-7334-8fe8-73b64e5a7a98"
	blockShell     = "block:01a2243c-75bd-7ca6-8249-30cbb5031355"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// fakeRunner serves canned CLI output keyed by the exact argument list.
type fakeRunner struct {
	mu          sync.Mutex
	out         map[string]string
	errs        map[string]error
	stream      string
	streamErr   error
	streams     int
	streamCalls []time.Time
	outputs     int
	calls       []string
}

func newFake() *fakeRunner {
	return &fakeRunner{out: map[string]string{}, errs: map[string]error{}}
}

func (f *fakeRunner) Output(_ context.Context, args ...string) ([]byte, error) {
	k := strings.Join(args, " ")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.outputs++
	f.calls = append(f.calls, k)
	if err := f.errs[k]; err != nil {
		return nil, err
	}
	s, ok := f.out[k]
	if !ok {
		return nil, fmt.Errorf("fake runner: unexpected call %q", k)
	}
	return []byte(s), nil
}

func (f *fakeRunner) callsWith(word string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if strings.Contains(c, word) {
			n++
		}
	}
	return n
}

func (f *fakeRunner) Stream(_ context.Context, args ...string) (io.ReadCloser, error) {
	f.mu.Lock()
	f.streams++
	f.streamCalls = append(f.streamCalls, time.Now())
	f.mu.Unlock()
	if f.streamErr != nil {
		return nil, f.streamErr
	}
	return io.NopCloser(strings.NewReader(f.stream)), nil
}

func TestSnapshotMapsEveryStateWord(t *testing.T) {
	cases := []struct {
		word string
		want model.State
	}{
		{"working", model.Working},
		{"idle", model.Idle},
		{"blocked", model.Blocked},
		{"done", model.Done},
		{"error", model.Error},
		{"starting", model.Unknown},
		{"", model.Unknown},
	}
	for _, tc := range cases {
		t.Run(tc.word, func(t *testing.T) {
			f := newFake()
			f.out["ls --json"] = `{"sessions":[{"session_id":"s1","label":"S"}]}`
			f.out["block ls -s s1 --json"] = `{"blocks":[{"block_id":"b1","window_id":"w1"}]}`
			f.out["window ls -s s1 --json"] = `{"windows":[{"window_id":"w1","label":"Tab","layers":[{"blocks":[{"block_id":"b1"}]}]}]}`
			f.out["block call -s s1 --block b1 program_status --timeout 3s"] = fmt.Sprintf(
				`{"records":[{"id":"","state":%q,"app":"claude-code","effective_app":"claude","owner":{"pid":7,"name":"claude"}}]}`, tc.word)
			agents, err := rex.New(f, rex.Config{}).Snapshot(context.Background())
			if err != nil {
				t.Fatalf("Snapshot: %v", err)
			}
			if len(agents) != 1 {
				t.Fatalf("got %d agents, want 1", len(agents))
			}
			if agents[0].State != tc.want {
				t.Fatalf("state %q = %v, want %v", tc.word, agents[0].State, tc.want)
			}
		})
	}
}

func TestSnapshotRealProgramStatus(t *testing.T) {
	f := newFake()
	f.out["ls --json"] = fixture(t, "ls.json")
	f.out["block ls -s "+sessionMorning+" --json"] = fixture(t, "block_ls_agents.json")
	f.out["window ls -s "+sessionMorning+" --json"] = fixture(t, "window_ls_agents.json")
	f.out["block call -s "+sessionMorning+" --block "+blockAgent+" program_status --timeout 3s"] = fixture(t, "program_status_agents.json")
	f.out["block call -s "+sessionMorning+" --block "+blockShell+" program_status --timeout 3s"] = fixture(t, "program_status_empty.json")
	f.out["block call -s "+sessionMorning+" --block "+blockShell+" process --timeout 3s"] = fixture(t, "process.json")

	updated, err := time.Parse(time.RFC3339, "2026-11-28T22:00:44.147402-08:00")
	if err != nil {
		t.Fatal(err)
	}
	c := rex.New(f, rex.Config{Now: func() time.Time { return updated.Add(3 * time.Second) }})
	agents, err := c.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(agents) != 1 {
		t.Fatalf("got %d agents, want 1 (plain shell must not be a row): %+v", len(agents), agents)
	}
	a := agents[0]
	if a.ID != blockAgent || a.SessionID != sessionMorning || a.Session != "morning-brook" {
		t.Fatalf("identity = %q %q %q", a.ID, a.SessionID, a.Session)
	}
	if a.Tab != "Window 6cf52bdf" {
		t.Fatalf("tab = %q", a.Tab)
	}
	if a.Harness != "claude-code" || a.PID != 30289 {
		t.Fatalf("harness/pid = %q/%d", a.Harness, a.PID)
	}
	if a.State != model.Working {
		t.Fatalf("state = %v", a.State)
	}
	if a.Age != 3*time.Second {
		t.Fatalf("age = %v", a.Age)
	}
	if a.Doing != "" {
		t.Fatalf("block-level record has no title, doing = %q", a.Doing)
	}
	if a.Turns != model.NA || a.CtxPct != model.NA || a.TokensIn != model.NA {
		t.Fatalf("usage must be NA before a harness adapter fills it: %+v", a)
	}
}

func TestSnapshotFallsBackToProcessName(t *testing.T) {
	f := newFake()
	f.out["ls --json"] = `{"sessions":[{"session_id":"s1","label":"S"}]}`
	f.out["block ls -s s1 --json"] = `{"blocks":[{"block_id":"b1","window_id":"w1"}]}`
	f.out["window ls -s s1 --json"] = `{"windows":[{"window_id":"w1","label":"Tab","layers":[{"blocks":[{"block_id":"b1"}]}]}]}`
	f.out["block call -s s1 --block b1 program_status --timeout 3s"] = `{"records":[]}`
	f.out["block call -s s1 --block b1 process --timeout 3s"] = `{"foreground":{"pid":42,"name":"pi","path":"/usr/local/bin/pi","cwd":"/work"}}`

	agents, err := rex.New(f, rex.Config{}).Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(agents) != 1 {
		t.Fatalf("got %d agents", len(agents))
	}
	a := agents[0]
	if a.Harness != "pi" || a.State != model.Unknown || a.PID != 42 || a.Cwd != "/work" {
		t.Fatalf("agent = %+v", a)
	}
}

func TestSnapshotSkipsNonAgentProcess(t *testing.T) {
	f := newFake()
	f.out["ls --json"] = `{"sessions":[{"session_id":"s1","label":"S"}]}`
	f.out["block ls -s s1 --json"] = `{"blocks":[{"block_id":"b1","window_id":"w1"}]}`
	f.out["window ls -s s1 --json"] = `{"windows":[]}`
	f.out["block call -s s1 --block b1 program_status --timeout 3s"] = `{"records":[]}`
	f.out["block call -s s1 --block b1 process --timeout 3s"] = `{"foreground":{"pid":1,"name":"zsh"}}`

	agents, err := rex.New(f, rex.Config{}).Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(agents) != 0 {
		t.Fatalf("shell must not be listed: %+v", agents)
	}
}

func TestSnapshotSkipsNodeProcess(t *testing.T) {
	f := newFake()
	f.out["ls --json"] = `{"sessions":[{"session_id":"s1","label":"S"}]}`
	f.out["block ls -s s1 --json"] = `{"blocks":[{"block_id":"b1","window_id":"w1"}]}`
	f.out["window ls -s s1 --json"] = `{"windows":[]}`
	f.out["block call -s s1 --block b1 program_status --timeout 3s"] = `{"records":[]}`
	f.out["block call -s s1 --block b1 process --timeout 3s"] = `{"foreground":{"pid":7,"name":"node","cwd":"/work"}}`

	agents, err := rex.New(f, rex.Config{}).Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(agents) != 0 {
		t.Fatalf("a node dev server must not be an agent: %+v", agents)
	}
}

func TestSnapshotUnreachable(t *testing.T) {
	f := newFake()
	f.errs["ls --json"] = errors.New("dial unix: no such file")
	_, err := rex.New(f, rex.Config{}).Snapshot(context.Background())
	if !errors.Is(err, rex.ErrUnreachable) {
		t.Fatalf("err = %v, want ErrUnreachable", err)
	}
}

func TestSnapshotBlockClosedMidRead(t *testing.T) {
	f := newFake()
	f.out["ls --json"] = `{"sessions":[{"session_id":"s1","label":"S"}]}`
	f.out["block ls -s s1 --json"] = `{"blocks":[{"block_id":"b1","window_id":"w1"},{"block_id":"b2","window_id":"w1"}]}`
	f.out["window ls -s s1 --json"] = `{"windows":[{"window_id":"w1","label":"Tab","layers":[{"blocks":[{"block_id":"b1"},{"block_id":"b2"}]}]}]}`
	f.out["block call -s s1 --block b1 program_status --timeout 3s"] = `{"records":[{"state":"idle","app":"codex","owner":{"pid":11}}]}`
	f.errs["block call -s s1 --block b2 program_status --timeout 3s"] = errors.New("block_closed")

	agents, err := rex.New(f, rex.Config{}).Snapshot(context.Background())
	if err != nil {
		t.Fatalf("a closing block must not fail the snapshot: %v", err)
	}
	if len(agents) != 1 || agents[0].ID != "b1" {
		t.Fatalf("agents = %+v", agents)
	}
}

func TestSnapshotMapsEachBlockToItsWindow(t *testing.T) {
	f := newFake()
	f.out["ls --json"] = `{"sessions":[{"session_id":"s1","label":"S"}]}`
	f.out["block ls -s s1 --json"] = `{"blocks":[{"block_id":"b1","window_id":"window:w1"},{"block_id":"b2","window_id":"window:w2"}]}`
	f.out["window ls -s s1 --json"] = `{"windows":[
		{"window_id":"window:w1","label":"One","layers":[{"blocks":[{"block_id":"b1"}]}]},
		{"window_id":"window:w2","label":"Two","layers":[{"blocks":[{"block_id":"b2"}]}]}
	]}`
	f.out["block call -s s1 --block b1 program_status --timeout 3s"] = `{"records":[{"state":"idle","app":"codex","owner":{"pid":11}}]}`
	f.out["block call -s s1 --block b2 program_status --timeout 3s"] = `{"records":[{"state":"working","app":"claude","owner":{"pid":12}}]}`

	agents, err := rex.New(f, rex.Config{}).Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(agents) != 2 {
		t.Fatalf("got %d agents", len(agents))
	}
	for i, want := range []struct{ window, tab string }{{"window:w1", "One"}, {"window:w2", "Two"}} {
		if agents[i].WindowID != want.window || agents[i].Tab != want.tab {
			t.Fatalf("agent %d = window %q tab %q, want %q %q", i, agents[i].WindowID, agents[i].Tab, want.window, want.tab)
		}
	}
}

func TestSnapshotSanitizesWindowID(t *testing.T) {
	f := newFake()
	f.out["ls --json"] = `{"sessions":[{"session_id":"s1","label":"S"}]}`
	f.out["block ls -s s1 --json"] = `{"blocks":[{"block_id":"b1","window_id":"window:w1"}]}`
	f.out["window ls -s s1 --json"] = `{"windows":[{"window_id":"window:w1\u001b[31mred","label":"Tab","layers":[{"blocks":[{"block_id":"b1"}]}]}]}`
	f.out["block call -s s1 --block b1 program_status --timeout 3s"] = `{"records":[{"state":"idle","app":"codex","owner":{"pid":11}}]}`

	agents, err := rex.New(f, rex.Config{}).Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(agents) != 1 {
		t.Fatalf("got %d agents", len(agents))
	}
	if got := agents[0].WindowID; strings.ContainsAny(got, "\x1b\x07") || got != "window:w1red" {
		t.Fatalf("window id = %q, want the escape stripped", got)
	}
}

func TestSnapshotSanitizesUntrustedText(t *testing.T) {
	f := newFake()
	f.out["ls --json"] = "{\"sessions\":[{\"session_id\":\"s1\",\"label\":\"S\\u001b]0;owned\\u0007\"}]}"
	f.out["block ls -s s1 --json"] = `{"blocks":[{"block_id":"b1","window_id":"w1"}]}`
	f.out["window ls -s s1 --json"] = `{"windows":[{"window_id":"w1","label":"T\u001b[31mred","layers":[{"blocks":[{"block_id":"b1"}]}]}]}`
	f.out["block call -s s1 --block b1 program_status --timeout 3s"] = `{"records":[{"state":"working","app":"claude-code","title":"do \u001b[2Jit\u0007 now","owner":{"pid":12}}]}`

	agents, err := rex.New(f, rex.Config{}).Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(agents) != 1 {
		t.Fatalf("got %d agents", len(agents))
	}
	a := agents[0]
	for _, got := range []string{a.Session, a.Tab, a.Doing} {
		if strings.ContainsAny(got, "\x1b\x07") || strings.Contains(got, "owned") {
			t.Fatalf("unsanitized text %q in %+v", got, a)
		}
	}
	if a.Session != "S" || a.Doing != "do it now" {
		t.Fatalf("session/doing = %q/%q", a.Session, a.Doing)
	}
}

func TestSnapshotRunsCallsConcurrentlyInOrder(t *testing.T) {
	r, _ := world(4, 3, 2*time.Millisecond)
	git := &fakeGit{out: "main"}
	c := rex.New(r, rex.Config{Git: git.run})
	agents, err := c.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if want := 1 + 4*2 + 12*3; r.calls.Load() != int64(want) {
		t.Fatalf("rex calls = %d, want %d", r.calls.Load(), want)
	}
	if peak := r.peak.Load(); peak < 2 || peak > 6 {
		t.Fatalf("peak in-flight = %d, want 2..6", peak)
	}
	if got := git.count(); got != 1 {
		t.Fatalf("git execs = %d, want 1 for one cwd despite concurrency", got)
	}
	if len(agents) != 12 {
		t.Fatalf("agents = %d, want 12", len(agents))
	}
	for i, a := range agents {
		want := fmt.Sprintf("block:%04d-%04d", i/3, i%3)
		if a.ID != want {
			t.Fatalf("agent %d = %q, want %q (result order must follow Rex)", i, a.ID, want)
		}
	}
}

func TestSnapshotReadsPaneTitle(t *testing.T) {
	f := newFake()
	f.out["ls --json"] = fixture(t, "ls.json")
	f.out["block ls -s "+sessionMorning+" --json"] = fixture(t, "block_ls_agents.json")
	f.out["window ls -s "+sessionMorning+" --json"] = fixture(t, "window_ls_agents.json")
	f.out["block call -s "+sessionMorning+" --block "+blockAgent+" program_status --timeout 3s"] = fixture(t, "program_status_agents.json")
	f.out["block call -s "+sessionMorning+" --block "+blockAgent+" title --timeout 3s"] = `{"title":"Herder plugin research and plan for Rex","owner":{"pid":30289,"name":"claude"}}`
	f.out["block call -s "+sessionMorning+" --block "+blockShell+" program_status --timeout 3s"] = fixture(t, "program_status_empty.json")
	f.out["block call -s "+sessionMorning+" --block "+blockShell+" process --timeout 3s"] = fixture(t, "process.json")

	agents, err := rex.New(f, rex.Config{}).Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(agents) != 1 {
		t.Fatalf("got %d agents, want 1", len(agents))
	}
	a := agents[0]
	if a.WindowLabel != "Window 6cf52bdf" {
		t.Fatalf("window label = %q, want the raw Rex label", a.WindowLabel)
	}
	if a.Title != "Herder plugin research and plan for Rex" {
		t.Fatalf("title = %q", a.Title)
	}
}

func TestSnapshotSanitizesHostileTitle(t *testing.T) {
	f := newFake()
	f.out["ls --json"] = `{"sessions":[{"session_id":"s1","label":"S"}]}`
	f.out["block ls -s s1 --json"] = `{"blocks":[{"block_id":"b1","window_id":"w1"}]}`
	f.out["window ls -s s1 --json"] = `{"windows":[{"window_id":"w1","label":"Window 6cf52bdf","layers":[{"blocks":[{"block_id":"b1"}]}]}]}`
	f.out["block call -s s1 --block b1 program_status --timeout 3s"] = `{"records":[{"state":"idle","app":"claude","owner":{"pid":1}}]}`
	f.out["block call -s s1 --block b1 process --timeout 3s"] = `{"foreground":{"pid":1,"name":"claude","cwd":"/work"}}`

	hostile := strings.Repeat("a", 10<<20) + "\x1b[31mred\u202e\nnext"
	title, err := json.Marshal(map[string]string{"title": hostile})
	if err != nil {
		t.Fatal(err)
	}
	f.out["block call -s s1 --block b1 title --timeout 3s"] = string(title)

	agents, err := rex.New(f, rex.Config{}).Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(agents) != 1 {
		t.Fatalf("got %d agents", len(agents))
	}
	got := agents[0].Title
	if n := utf8.RuneCountInString(got); n > 200 {
		t.Fatalf("title keeps %d runes, want at most 200", n)
	}
	if strings.ContainsAny(got, "\x1b\u202e\n") || strings.Contains(got, "red") {
		t.Fatalf("hostile title reached the model: %q", got)
	}
	if !strings.HasSuffix(got, "…") {
		t.Fatalf("clipped title has no ellipsis: %q", got)
	}
}

func TestSnapshotKeepsRowWhenTitleCallFails(t *testing.T) {
	f := newFake()
	f.out["ls --json"] = `{"sessions":[{"session_id":"s1","label":"S"}]}`
	f.out["block ls -s s1 --json"] = `{"blocks":[{"block_id":"b1","window_id":"w1"}]}`
	f.out["window ls -s s1 --json"] = `{"windows":[{"window_id":"w1","label":"Window 6cf52bdf","layers":[{"blocks":[{"block_id":"b1"}]}]}]}`
	f.out["block call -s s1 --block b1 program_status --timeout 3s"] = `{"records":[{"state":"idle","app":"claude","owner":{"pid":1}}]}`
	f.out["block call -s s1 --block b1 process --timeout 3s"] = `{"foreground":{"pid":1,"name":"claude","cwd":"/work"}}`
	f.errs["block call -s s1 --block b1 title --timeout 3s"] = errors.New("title unavailable")

	agents, err := rex.New(f, rex.Config{}).Snapshot(context.Background())
	if err != nil {
		t.Fatalf("a failing title read must not fail the snapshot: %v", err)
	}
	if len(agents) != 1 {
		t.Fatalf("got %d agents, want the row drawn without a title", len(agents))
	}
	if agents[0].Title != "" {
		t.Fatalf("failed title read kept %q", agents[0].Title)
	}
}

func TestTitleCachedWithinTTL(t *testing.T) {
	clock := &testClock{t: time.Unix(1000, 0)}
	f := newFake()
	f.out["ls --json"] = `{"sessions":[{"session_id":"s1","label":"S"}]}`
	f.out["block ls -s s1 --json"] = `{"blocks":[{"block_id":"b1","window_id":"w1"}]}`
	f.out["window ls -s s1 --json"] = `{"windows":[{"window_id":"w1","label":"Window 6cf52bdf","layers":[{"blocks":[{"block_id":"b1"}]}]}]}`
	f.out["block call -s s1 --block b1 program_status --timeout 3s"] = `{"records":[{"state":"idle","app":"claude","owner":{"pid":1}}]}`
	f.out["block call -s s1 --block b1 process --timeout 3s"] = `{"foreground":{"pid":1,"name":"claude","cwd":"/work"}}`
	f.out["block call -s s1 --block b1 title --timeout 3s"] = `{"title":"fix login bug"}`
	c := rex.New(f, rex.Config{Now: clock.Now})
	for i := 0; i < 3; i++ {
		if _, err := c.Snapshot(context.Background()); err != nil {
			t.Fatalf("Snapshot %d: %v", i, err)
		}
		clock.Advance(time.Second)
	}
	if got := f.callsWith(" title "); got != 1 {
		t.Fatalf("title calls = %d, want 1 inside the TTL", got)
	}
	clock.Advance(10 * time.Second)
	if _, err := c.Snapshot(context.Background()); err != nil {
		t.Fatalf("Snapshot after TTL: %v", err)
	}
	if got := f.callsWith(" title "); got != 2 {
		t.Fatalf("title calls = %d, want 2 after the TTL", got)
	}
}

func TestForgetBlockDropsTitle(t *testing.T) {
	clock := &testClock{t: time.Unix(1000, 0)}
	f := newFake()
	f.out["block call -s s1 --block b1 program_status --timeout 3s"] = `{"records":[{"state":"idle","app":"claude","owner":{"pid":1}}]}`
	f.out["block call -s s1 --block b1 title --timeout 3s"] = `{"title":"old title"}`
	c := rex.New(f, rex.Config{Now: clock.Now})
	if _, ok := c.Block(context.Background(), "s1", "S", "Tab", "b1"); !ok {
		t.Fatal("Block returned no agent")
	}
	f.out["block call -s s1 --block b1 title --timeout 3s"] = `{"title":"new title"}`
	c.ForgetBlock("s1", "b1")
	a, ok := c.Block(context.Background(), "s1", "S", "Tab", "b1")
	if !ok || a.Title != "new title" {
		t.Fatalf("title after a rename = %q, want the fresh read", a.Title)
	}
}

func TestSnapshotWithFakeRex(t *testing.T) {
	fk := fakerex.Install(t)
	fk.Respond([]string{"ls", "--json"}, `{"sessions":[{"session_id":"s1","label":"S"}]}`)
	fk.Respond([]string{"block", "ls", "-s", "s1", "--json"}, `{"blocks":[{"block_id":"b1","window_id":"w1"}]}`)
	fk.Respond([]string{"window", "ls", "-s", "s1", "--json"}, `{"windows":[{"window_id":"w1","label":"Tab","layers":[{"blocks":[{"block_id":"b1"}]}]}]}`)
	fk.Respond([]string{"block", "call", "-s", "s1", "--block", "b1", "program_status", "--timeout", "3s"}, `{"records":[{"state":"blocked","app":"opencode","owner":{"pid":9}}]}`)
	fk.Respond([]string{"block", "call", "-s", "s1", "--block", "b1", "process", "--timeout", "3s"}, `{"foreground":{"pid":9,"name":"opencode","cwd":"/work"}}`)

	agents, err := rex.New(&rex.Exec{Bin: "rex", Timeout: 3 * time.Second}, rex.Config{}).Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(agents) != 1 || agents[0].Harness != "opencode" || agents[0].State != model.Blocked || agents[0].Cwd != "/work" {
		t.Fatalf("agents = %+v", agents)
	}
}

func TestExecCommandErrorIsNotUnreachable(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "error-rex")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\necho 'Error: Rex has no window to act in' >&2\nexit 1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := &rex.Exec{Bin: bin, Timeout: time.Second}
	_, err := r.Output(context.Background(), "client", "ls", "--json")
	if !errors.Is(err, rex.ErrCommand) {
		t.Fatalf("err = %v, want ErrCommand", err)
	}
	if errors.Is(err, rex.ErrUnreachable) {
		t.Fatalf("a rex error answer must not claim rex is unreachable: %v", err)
	}
}

func TestExecTimeoutIsUnreachable(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "slow-rex")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nsleep 2\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := &rex.Exec{Bin: bin, Timeout: 50 * time.Millisecond}
	start := time.Now()
	_, err := r.Output(context.Background(), "ls", "--json")
	if !errors.Is(err, rex.ErrUnreachable) {
		t.Fatalf("err = %v, want ErrUnreachable", err)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("timeout not enforced: took %v", d)
	}
}

func TestExecCapsHugeOutput(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "loud-rex")
	script := "#!/bin/sh\ndd if=/dev/zero bs=1024 count=9000 2>/dev/null\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	r := &rex.Exec{Bin: bin, Timeout: 5 * time.Second}
	start := time.Now()
	out, err := r.Output(context.Background(), "ls", "--json")
	if !errors.Is(err, rex.ErrUnreachable) {
		t.Fatalf("err = %v, want ErrUnreachable", err)
	}
	if len(out) != 0 {
		t.Fatalf("kept %d bytes from an oversized reply", len(out))
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("oversized output took %v to reject", d)
	}
}

func readEvents(t *testing.T, ch <-chan rex.Event, n int) []rex.Event {
	t.Helper()
	var got []rex.Event
	deadline := time.After(2 * time.Second)
	for len(got) < n {
		select {
		case e, ok := <-ch:
			if !ok {
				t.Fatalf("channel closed after %d events, want %d", len(got), n)
			}
			got = append(got, e)
		case <-deadline:
			t.Fatalf("timed out after %d events, want %d", len(got), n)
		}
	}
	return got
}

func TestWatchParsesEvents(t *testing.T) {
	f := newFake()
	f.stream = strings.Join([]string{
		strings.TrimSpace(fixture(t, "events.jsonl")),
		`{"type":"session_event","payload":{"session_id":"s2","event":{"type":"window_event","payload":{"window_id":"w2","name":"window_label_changed","payload":{"label":"Build"}}}}}`,
		`{"type":"session_event","payload":{"session_id":"s2","event":{"type":"block_event","payload":{"block_id":"b2","name":"block_closed","payload":{}}}}}`,
		`{"type":"session_event","payload":{"session_id":"s3","event":{"type":"block_event","payload":{"block_id":"b3","creator_name":"com.superlogical.terminal","name":"title_changed","payload":{"title":"fix login bug","owner":{"pid":7,"name":"claude"}}}}}}`,
		`{"type":"client_connected","payload":{"client_id":"c1"}}`,
	}, "\n")
	// A huge backoff keeps polling out of this test's way.
	c := rex.New(f, rex.Config{PollEvery: time.Hour, MinBackoff: time.Hour, MaxBackoff: time.Hour})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	got := readEvents(t, c.Watch(ctx), 5)
	want := []string{
		rex.EventProgramStatusChanged,
		rex.EventWindowLabelChanged,
		rex.EventBlockClosed,
		rex.EventTitleChanged,
		rex.EventStreamLost,
	}
	for i := range want {
		if got[i].Type != want[i] {
			t.Fatalf("event %d = %q, want %q", i, got[i].Type, want[i])
		}
	}
	if got[0].SessionID != sessionMorning || got[0].BlockID != blockAgent {
		t.Fatalf("program status ids = %+v", got[0])
	}
	if got[1].SessionID != "s2" || got[1].WindowID != "w2" || got[1].Label != "Build" {
		t.Fatalf("label event = %+v", got[1])
	}
	if got[2].BlockID != "b2" {
		t.Fatalf("close event = %+v", got[2])
	}
	if got[3].Type != rex.EventTitleChanged || got[3].SessionID != "s3" || got[3].BlockID != "b3" {
		t.Fatalf("title event = %+v", got[3])
	}
}

func TestWatchPollsWhenStreamDrops(t *testing.T) {
	f := newFake()
	f.stream = ""
	f.out["ls --json"] = `{"sessions":[{"session_id":"s1","label":"S"}]}`
	f.out["block ls -s s1 --json"] = `{"blocks":[{"block_id":"b1","window_id":"w1"}]}`
	f.out["window ls -s s1 --json"] = `{"windows":[]}`
	f.out["block call -s s1 --block b1 program_status --timeout 3s"] = `{"records":[{"state":"idle","app":"codex","owner":{"pid":1}}]}`
	c := rex.New(f, rex.Config{PollEvery: 5 * time.Millisecond, MinBackoff: time.Hour, MaxBackoff: time.Hour})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := c.Watch(ctx)

	var polls int
	deadline := time.After(2 * time.Second)
	for polls < 2 {
		select {
		case e := <-ch:
			if e.Type == rex.EventPoll {
				polls++
			}
			if e.Type == rex.EventUnreachable {
				t.Fatalf("unexpected unreachable: %v", e.Err)
			}
		case <-deadline:
			t.Fatalf("got %d polls, want 2", polls)
		}
	}
}

func TestWatchPollSignalsWithoutSnapshot(t *testing.T) {
	// The app decides reachability from its own refresh, so a poll tick must
	// not pay for a second full snapshot just to test the connection.
	f := newFake()
	f.stream = ""
	c := rex.New(f, rex.Config{PollEvery: 5 * time.Millisecond, MinBackoff: time.Hour, MaxBackoff: time.Hour})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := c.Watch(ctx)
	deadline := time.After(2 * time.Second)
	var polls int
	for polls < 3 {
		select {
		case e := <-ch:
			if e.Type == rex.EventUnreachable {
				t.Fatalf("poll must not probe rex: %v", e.Err)
			}
			if e.Type == rex.EventPoll {
				polls++
			}
		case <-deadline:
			t.Fatalf("got %d polls, want 3", polls)
		}
	}
	f.mu.Lock()
	calls := f.outputs
	f.mu.Unlock()
	if calls != 0 {
		t.Fatalf("poll ticks ran %d rex calls, want 0", calls)
	}
}

func TestWatchReconnects(t *testing.T) {
	f := newFake()
	f.stream = ""
	c := rex.New(f, rex.Config{PollEvery: time.Hour, MinBackoff: 5 * time.Millisecond, MaxBackoff: 10 * time.Millisecond})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch := c.Watch(ctx)
	deadline := time.After(2 * time.Second)
	for {
		f.mu.Lock()
		n := f.streams
		f.mu.Unlock()
		if n >= 3 {
			break
		}
		select {
		case <-ch:
		case <-deadline:
			t.Fatalf("stream attempts = %d, want >= 3", n)
		}
	}
	cancel()
	deadline = time.After(2 * time.Second)
	for range ch {
		select {
		case <-deadline:
			t.Fatal("channel did not close on cancel")
		default:
		}
	}
}

func TestWatchClosesOnCancel(t *testing.T) {
	f := newFake()
	f.stream = ""
	c := rex.New(f, rex.Config{PollEvery: time.Hour, MinBackoff: time.Hour, MaxBackoff: time.Hour})
	ctx, cancel := context.WithCancel(context.Background())
	ch := c.Watch(ctx)
	// Let the stream attempt and its first event go through.
	<-ch
	cancel()
	select {
	case _, ok := <-ch:
		if ok {
			// Drain any buffered event, then expect closure.
			for range ch {
			}
		}
	case <-time.After(2 * time.Second):
		t.Fatal("channel did not close")
	}
}
