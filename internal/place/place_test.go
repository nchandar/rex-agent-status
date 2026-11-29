package place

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

	"github.com/nchandar/rex-agent-status/internal/fakerex"
	"github.com/nchandar/rex-agent-status/internal/rex"
)

const (
	sessionID = "session:01a2243c-75bd-7a21-b26d-cdc21bbd0103"
	windowID  = "window:01a2247b-1c90-7ca6-8258-713f6cf52bdf"
	blockTab  = "block:01a2247b-1c74-7334-8fe8-73b64e5a7a98"
)

type fakeWindow struct {
	id      string
	label   string
	focused string
	blocks  []string
}

type fakeBlock struct {
	id     string
	label  string
	window string
}

// fakeRex models server state so a second open sees what the first created.
type fakeRex struct {
	mu      sync.Mutex
	calls   []string
	windows []fakeWindow
	active  string
	blocks  []fakeBlock
	procs   map[string]string
	next    int
	splits  int
	runs    int
	focuses int
	closes  int
	errs    map[string]error
}

func newFakeRex() *fakeRex {
	return &fakeRex{errs: map[string]error{}, procs: map[string]string{}}
}

// setProc names the foreground process rex reports for a block.
func (f *fakeRex) setProc(id, name string) { f.procs[id] = name }

func (f *fakeRex) addWindow(id, label, focused string) {
	f.windows = append(f.windows, fakeWindow{id: id, label: label, focused: focused, blocks: []string{focused}})
	if f.active == "" {
		f.active = id
	}
	f.blocks = append(f.blocks, fakeBlock{id: focused, label: "shell", window: id})
}

func (f *fakeRex) addBlock(id, label, window string) {
	f.blocks = append(f.blocks, fakeBlock{id: id, label: label, window: window})
	for i := range f.windows {
		if f.windows[i].id == window {
			f.windows[i].blocks = append(f.windows[i].blocks, id)
		}
	}
}

func (f *fakeRex) Output(_ context.Context, args ...string) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	call := strings.Join(args, " ")
	f.calls = append(f.calls, call)
	if err := f.errs[call]; err != nil {
		return nil, err
	}
	switch {
	case len(args) >= 2 && args[0] == "window" && args[1] == "ls":
		return f.windowJSON()
	case len(args) >= 2 && args[0] == "block" && args[1] == "ls":
		return f.blockJSON()
	case args[0] == "split":
		return f.createSplit(args)
	case args[0] == "run":
		return f.createRun(args)
	case args[0] == "focus":
		f.focuses++
		return nil, nil
	case len(args) > 6 && args[0] == "block" && args[1] == "call" && args[6] == "process":
		name, ok := f.procs[args[5]]
		if !ok {
			name = "agent-status"
		}
		return fmt.Appendf(nil, `{"foreground":{"pid":1,"name":%q}}`, name), nil
	case args[0] == "block" && len(args) >= 2 && args[1] == "close":
		f.closes++
		f.closeBlock(args[len(args)-1])
		return nil, nil
	}
	return nil, fmt.Errorf("fake rex: unexpected call %q", call)
}

func (f *fakeRex) Stream(context.Context, ...string) (io.ReadCloser, error) {
	return nil, errors.New("fake rex: placement does not stream")
}

func (f *fakeRex) windowJSON() ([]byte, error) {
	type jBlock struct {
		BlockID string `json:"block_id"`
	}
	type jLayer struct {
		Blocks []jBlock `json:"blocks"`
	}
	type jWindow struct {
		WindowID       string   `json:"window_id"`
		Label          string   `json:"label"`
		FocusedBlockID string   `json:"focused_block_id"`
		Layers         []jLayer `json:"layers"`
	}
	out := struct {
		ActiveWindowID string    `json:"active_window_id"`
		Windows        []jWindow `json:"windows"`
	}{ActiveWindowID: f.active}
	for _, w := range f.windows {
		layer := jLayer{}
		for _, id := range w.blocks {
			layer.Blocks = append(layer.Blocks, jBlock{BlockID: id})
		}
		out.Windows = append(out.Windows, jWindow{
			WindowID:       w.id,
			Label:          w.label,
			FocusedBlockID: w.focused,
			Layers:         []jLayer{layer},
		})
	}
	return json.Marshal(out)
}

func (f *fakeRex) blockJSON() ([]byte, error) {
	type jBlock struct {
		BlockID  string `json:"block_id"`
		Label    string `json:"label"`
		WindowID string `json:"window_id"`
	}
	out := struct {
		Blocks []jBlock `json:"blocks"`
	}{}
	for _, b := range f.blocks {
		out.Blocks = append(out.Blocks, jBlock{BlockID: b.id, Label: b.label, WindowID: b.window})
	}
	return json.Marshal(out)
}

func (f *fakeRex) createSplit(args []string) ([]byte, error) {
	f.splits++
	f.next++
	id := fmt.Sprintf("block:new%d", f.next)
	anchor := flagValue(args, "-b")
	window := f.active
	for _, b := range f.blocks {
		if b.id == anchor {
			window = b.window
		}
	}
	f.blocks = append(f.blocks, fakeBlock{id: id, label: flagValue(args, "--label"), window: window})
	for i := range f.windows {
		if f.windows[i].id == window {
			f.windows[i].blocks = append(f.windows[i].blocks, id)
		}
	}
	return nil, nil
}

func (f *fakeRex) createRun(args []string) ([]byte, error) {
	f.runs++
	f.next++
	id := fmt.Sprintf("block:new%d", f.next)
	window := fmt.Sprintf("window:new%d", f.next)
	f.blocks = append(f.blocks, fakeBlock{id: id, label: flagValue(args, "--label"), window: window})
	f.windows = append(f.windows, fakeWindow{id: window, label: "Window new", focused: id, blocks: []string{id}})
	return nil, nil
}

func (f *fakeRex) closeBlock(id string) {
	kept := f.blocks[:0]
	for _, b := range f.blocks {
		if b.id != id {
			kept = append(kept, b)
		}
	}
	f.blocks = kept
	for i := range f.windows {
		blocks := f.windows[i].blocks[:0]
		for _, bid := range f.windows[i].blocks {
			if bid != id {
				blocks = append(blocks, bid)
			}
		}
		f.windows[i].blocks = blocks
	}
}

func (f *fakeRex) callList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func (f *fakeRex) labelledCount(label string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, b := range f.blocks {
		if b.label == label {
			n++
		}
	}
	return n
}

func flagValue(args []string, flag string) string {
	for i, a := range args {
		if a == flag && i+1 < len(args) {
			return args[i+1]
		}
	}
	return ""
}

// privateDir is a 0700 lock dir; t.TempDir itself is 0755.
func privateDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "locks")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	return dir
}

func newPlacer(t *testing.T, r rex.Runner, cfg Config) *Placer {
	t.Helper()
	if cfg.LockDir == "" {
		cfg.LockDir = privateDir(t)
	}
	// A worker's real DEVKIT_DEPTH must not leak into placement tests.
	if cfg.Getenv == nil {
		cfg.Getenv = func(string) string { return "" }
	}
	p, err := New(r, cfg)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return p
}

func assertCalls(t *testing.T, got, want []string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("calls = %q\nwant   %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("call %d = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestOpenPaneCreatesSplit(t *testing.T) {
	f := newFakeRex()
	f.addWindow(windowID, "Tab 1", blockTab)
	p := newPlacer(t, f, Config{Session: sessionID, Origin: blockTab, Program: []string{"sleep", "300"}})

	if err := p.Open(context.Background(), Pane); err != nil {
		t.Fatalf("Open: %v", err)
	}
	assertCalls(t, f.callList(), []string{
		"window ls -s " + sessionID + " --json",
		"block ls -s " + sessionID + " --json",
		"split -s " + sessionID + " -b " + blockTab + " --split=right --ratio 30 --focus=false --label " + Label + " -- sleep 300",
	})
	if f.splits != 1 {
		t.Fatalf("splits = %d, want 1", f.splits)
	}
	if n := f.labelledCount(Label); n != 1 {
		t.Fatalf("labelled blocks = %d, want 1", n)
	}
}

func TestOpenPaneAnchorsFocusedBlockWhenOriginEmpty(t *testing.T) {
	f := newFakeRex()
	f.addWindow(windowID, "Tab 1", blockTab)
	p := newPlacer(t, f, Config{Session: sessionID})

	if err := p.Open(context.Background(), Pane); err != nil {
		t.Fatalf("Open: %v", err)
	}
	calls := f.callList()
	want := "split -s " + sessionID + " -b " + blockTab + " --split=right --ratio 30 --focus=false --label " + Label + " -- agent-status"
	if calls[len(calls)-1] != want {
		t.Fatalf("split call = %q, want %q", calls[len(calls)-1], want)
	}
}

func TestOpenFocusesExistingPane(t *testing.T) {
	f := newFakeRex()
	f.addWindow(windowID, "Tab 1", blockTab)
	f.addBlock("block:pane", Label, windowID)
	f.setProc("block:pane", "sleep")
	p := newPlacer(t, f, Config{Session: sessionID, Origin: blockTab, Program: []string{"sleep", "300"}})

	if err := p.Open(context.Background(), Pane); err != nil {
		t.Fatalf("Open: %v", err)
	}
	assertCalls(t, f.callList(), []string{
		"window ls -s " + sessionID + " --json",
		"block ls -s " + sessionID + " --json",
		"block call -s " + sessionID + " --block block:pane process --timeout 3s",
		"focus -s " + sessionID + " block:pane",
	})
	if f.splits != 0 || f.runs != 0 {
		t.Fatalf("existing pane must not be created again: splits=%d runs=%d", f.splits, f.runs)
	}
}

func TestOpenTabCreatesWindowPane(t *testing.T) {
	f := newFakeRex()
	f.addWindow(windowID, "Tab 1", blockTab)
	p := newPlacer(t, f, Config{Session: sessionID, Origin: blockTab, Program: []string{"sleep", "300"}})

	if err := p.Open(context.Background(), Tab); err != nil {
		t.Fatalf("Open: %v", err)
	}
	assertCalls(t, f.callList(), []string{
		"window ls -s " + sessionID + " --json",
		"block ls -s " + sessionID + " --json",
		"run -s " + sessionID + " --label " + Label + " --focus=false -- sleep 300",
	})
	if f.runs != 1 {
		t.Fatalf("runs = %d, want 1", f.runs)
	}
	if n := f.labelledCount(Label); n != 1 {
		t.Fatalf("labelled blocks = %d, want 1", n)
	}
}

func TestOpenRejectsUnknownMode(t *testing.T) {
	f := newFakeRex()
	p := newPlacer(t, f, Config{Session: sessionID})
	if err := p.Open(context.Background(), Mode("sideways")); err == nil {
		t.Fatal("Open accepted an unknown mode")
	}
	if len(f.callList()) != 0 {
		t.Fatalf("unknown mode reached rex: %q", f.callList())
	}
}

func TestOpenRefusesWorkerEnv(t *testing.T) {
	cases := []struct {
		depth string
		want  bool
	}{
		{"", false},
		{"0", false},
		{"1", true},
		{"2", true},
		{"yes", true},
	}
	for _, tc := range cases {
		t.Run("depth="+tc.depth, func(t *testing.T) {
			f := newFakeRex()
			f.addWindow(windowID, "Tab 1", blockTab)
			f.addBlock("block:pane", Label, windowID)
			p := newPlacer(t, f, Config{
				Session: sessionID,
				Origin:  blockTab,
				Getenv:  func(key string) string { return tc.depth },
			})
			err := p.Open(context.Background(), Pane)
			if tc.want {
				if !errors.Is(err, ErrWorkerTab) {
					t.Fatalf("err = %v, want ErrWorkerTab", err)
				}
				if len(f.callList()) != 0 {
					t.Fatalf("refusal reached rex: %q", f.callList())
				}
				if got := ExitCode(err); got != ExitRefused {
					t.Fatalf("ExitCode = %d, want %d", got, ExitRefused)
				}
				return
			}
			if err != nil {
				t.Fatalf("Open: %v", err)
			}
		})
	}
}

func TestOpenRefusesWorkerWindowLabel(t *testing.T) {
	cases := []struct {
		label string
		want  bool
	}{
		{"agent-status-v1-261128-213945-3282 · claude", true},
		{"agent-status-v1-261128-213945-3282 · codex · ship", true},
		{"my-task-261128-213945-3282 · opencode · place", true},
		{"agent-status-v1-261128-213945-3282 · pi", true},
		{"logs · claude", false},
		{"agent-status-v1-261128-213945-3282 · vim", false},
		{"Window 6cf52bdf", false},
		{"", false},
	}
	for _, tc := range cases {
		t.Run(tc.label, func(t *testing.T) {
			f := newFakeRex()
			f.addWindow(windowID, tc.label, blockTab)
			f.addBlock("block:pane", Label, windowID)
			p := newPlacer(t, f, Config{Session: sessionID, Origin: blockTab})
			err := p.Open(context.Background(), Pane)
			if !tc.want {
				if err != nil {
					t.Fatalf("Open: %v", err)
				}
				return
			}
			if !errors.Is(err, ErrWorkerTab) {
				t.Fatalf("err = %v, want ErrWorkerTab", err)
			}
			assertCalls(t, f.callList(), []string{"window ls -s " + sessionID + " --json"})
		})
	}
}

func TestWorkerLabel(t *testing.T) {
	cases := map[string]bool{
		"agent-status-v1-261128-213945-3282 · claude":           true,
		"agent-status-v1-261128-213945-3282 · codex · ship":     true,
		"agent-status-v1-261128-213945-3282 · pi":               true,
		"agent-status-v1-261128-213945-3282 · opencode · place": true,
		"agent-status-v1-261128-213945-3282 · vim":              false,
		"agent-status-v1-261128-213945-3282 · ":                 false,
		"agent-status-v1-261128-213945-3282 · claude · ":        false,
		"agent-status-v1-261128-213945-3282":                    false,
		"logs · claude":                                         false,
		"agent-status-v1-261128-213945-3282· claude":            false,
		"": false,
	}
	for label, want := range cases {
		if got := isWorkerLabel(label); got != want {
			t.Errorf("isWorkerLabel(%q) = %v, want %v", label, got, want)
		}
	}
}

func TestOpenRefusesOriginWorkerWindowNotActiveWindow(t *testing.T) {
	f := newFakeRex()
	f.addWindow(windowID, "Tab 1", blockTab)
	f.addBlock("block:other", "shell", windowID)
	f.addWindow("window:worker", "agent-status-v1-261128-213945-3282 · claude", "block:worker")
	f.active = windowID
	p := newPlacer(t, f, Config{Session: sessionID, Origin: "block:worker"})

	err := p.Open(context.Background(), Pane)
	if !errors.Is(err, ErrWorkerTab) {
		t.Fatalf("err = %v, want ErrWorkerTab", err)
	}
	assertCalls(t, f.callList(), []string{"window ls -s " + sessionID + " --json"})
}

func TestOpenRejectsUnknownOrigin(t *testing.T) {
	f := newFakeRex()
	f.addWindow(windowID, "Tab 1", blockTab)
	p := newPlacer(t, f, Config{Session: sessionID, Origin: "block:gone"})

	err := p.Open(context.Background(), Pane)
	if err == nil || !strings.Contains(err.Error(), "block:gone") {
		t.Fatalf("err = %v, want an unknown-origin error", err)
	}
	if f.splits != 0 {
		t.Fatalf("unknown origin created a split")
	}
}

func TestCloseClosesLabelledBlock(t *testing.T) {
	f := newFakeRex()
	f.addWindow(windowID, "Tab 1", blockTab)
	f.addBlock("block:pane", Label, windowID)
	p := newPlacer(t, f, Config{Session: sessionID, Origin: blockTab})

	if err := p.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	assertCalls(t, f.callList(), []string{
		"block ls -s " + sessionID + " --json",
		"block call -s " + sessionID + " --block block:pane process --timeout 3s",
		"block close -s " + sessionID + " block:pane",
	})
	if n := f.labelledCount(Label); n != 0 {
		t.Fatalf("labelled blocks after close = %d, want 0", n)
	}
}

// A foreign block that happens to use the same label is not our pane.
func TestCloseIgnoresForeignLabelledBlock(t *testing.T) {
	f := newFakeRex()
	f.addWindow(windowID, "Tab 1", blockTab)
	f.addBlock("block:foreign", Label, windowID)
	f.setProc("block:foreign", "claude")
	p := newPlacer(t, f, Config{Session: sessionID, Origin: blockTab})

	if err := p.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if f.closes != 0 {
		t.Fatal("Close closed a foreign block with our label")
	}
	if n := f.labelledCount(Label); n != 1 {
		t.Fatalf("labelled blocks after close = %d, want the foreign one left alone", n)
	}
}

// Open focuses our pane, but creates one beside a foreign block with our label.
func TestOpenDoesNotFocusForeignLabelledBlock(t *testing.T) {
	f := newFakeRex()
	f.addWindow(windowID, "Tab 1", blockTab)
	f.addBlock("block:foreign", Label, windowID)
	f.setProc("block:foreign", "claude")
	p := newPlacer(t, f, Config{Session: sessionID, Origin: blockTab})

	if err := p.Open(context.Background(), Pane); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if f.focuses != 0 {
		t.Fatal("Open focused a foreign block with our label")
	}
	if f.splits != 1 {
		t.Fatalf("splits = %d, want a new pane", f.splits)
	}
}

func TestCloseIsIdempotent(t *testing.T) {
	f := newFakeRex()
	f.addWindow(windowID, "Tab 1", blockTab)
	p := newPlacer(t, f, Config{Session: sessionID, Origin: blockTab})

	if err := p.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	assertCalls(t, f.callList(), []string{"block ls -s " + sessionID + " --json"})
}

func TestToggleClosesWhenPresent(t *testing.T) {
	f := newFakeRex()
	f.addWindow(windowID, "Tab 1", blockTab)
	f.addBlock("block:pane", Label, windowID)
	p := newPlacer(t, f, Config{Session: sessionID, Origin: blockTab})

	if err := p.Toggle(context.Background(), Pane); err != nil {
		t.Fatalf("Toggle: %v", err)
	}
	assertCalls(t, f.callList(), []string{
		"block ls -s " + sessionID + " --json",
		"block call -s " + sessionID + " --block block:pane process --timeout 3s",
		"block close -s " + sessionID + " block:pane",
	})
}

func TestToggleOpensWhenAbsent(t *testing.T) {
	f := newFakeRex()
	f.addWindow(windowID, "Tab 1", blockTab)
	p := newPlacer(t, f, Config{Session: sessionID, Origin: blockTab, Program: []string{"sleep", "300"}})

	if err := p.Toggle(context.Background(), Pane); err != nil {
		t.Fatalf("Toggle: %v", err)
	}
	assertCalls(t, f.callList(), []string{
		"block ls -s " + sessionID + " --json",
		"window ls -s " + sessionID + " --json",
		"split -s " + sessionID + " -b " + blockTab + " --split=right --ratio 30 --focus=false --label " + Label + " -- sleep 300",
	})
}

func TestToggleFromWorkerTabClosesButDoesNotOpen(t *testing.T) {
	worker := func(string) string { return "1" }

	f := newFakeRex()
	f.addWindow(windowID, "Tab 1", blockTab)
	f.addBlock("block:pane", Label, windowID)
	p := newPlacer(t, f, Config{Session: sessionID, Origin: blockTab, Getenv: worker})
	if err := p.Toggle(context.Background(), Pane); err != nil {
		t.Fatalf("Toggle close: %v", err)
	}

	f2 := newFakeRex()
	f2.addWindow(windowID, "Tab 1", blockTab)
	p2 := newPlacer(t, f2, Config{Session: sessionID, Origin: blockTab, Getenv: worker})
	if err := p2.Toggle(context.Background(), Pane); !errors.Is(err, ErrWorkerTab) {
		t.Fatalf("Toggle open err = %v, want ErrWorkerTab", err)
	}
	if f2.splits != 0 || f2.runs != 0 {
		t.Fatalf("refused toggle created a pane: splits=%d runs=%d", f2.splits, f2.runs)
	}
}

func TestConcurrentOpenCreatesOnePane(t *testing.T) {
	f := newFakeRex()
	f.addWindow(windowID, "Tab 1", blockTab)
	p := newPlacer(t, f, Config{Session: sessionID, Origin: blockTab})

	const opens = 8
	var wg sync.WaitGroup
	errs := make([]error, opens)
	for i := 0; i < opens; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = p.Open(context.Background(), Pane)
		}(i)
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Fatalf("open %d: %v", i, err)
		}
	}
	if f.splits != 1 {
		t.Fatalf("splits = %d, want exactly 1", f.splits)
	}
	if n := f.labelledCount(Label); n != 1 {
		t.Fatalf("labelled blocks = %d, want exactly 1", n)
	}
	if f.focuses != opens-1 {
		t.Fatalf("focuses = %d, want %d", f.focuses, opens-1)
	}
}

func TestOpenPaneWithFakeRex(t *testing.T) {
	fk := fakerex.Install(t)
	fk.Respond([]string{"window", "ls", "-s", sessionID, "--json"}, fmt.Sprintf(
		`{"active_window_id":%q,"windows":[{"window_id":%q,"label":"Tab 1","focused_block_id":%q,"layers":[{"blocks":[{"block_id":%q}]}]}]}`,
		windowID, windowID, blockTab, blockTab))
	fk.Respond([]string{"block", "ls", "-s", sessionID, "--json"}, `{"blocks":[]}`)
	fk.Respond([]string{"split", "-s", sessionID, "-b", blockTab, "--split=right", "--ratio", "30", "--focus=false", "--label", Label, "--", "sleep", "300"}, "")

	p := newPlacer(t, &rex.Exec{Bin: "rex"}, Config{Session: sessionID, Origin: blockTab, Program: []string{"sleep", "300"}})
	if err := p.Open(context.Background(), Pane); err != nil {
		t.Fatalf("Open: %v", err)
	}
	assertCalls(t, fk.Calls(), []string{
		"window ls -s " + sessionID + " --json",
		"block ls -s " + sessionID + " --json",
		"split -s " + sessionID + " -b " + blockTab + " --split=right --ratio 30 --focus=false --label " + Label + " -- sleep 300",
	})
}

func TestCloseWithFakeRex(t *testing.T) {
	fk := fakerex.Install(t)
	fk.Respond([]string{"block", "ls", "-s", sessionID, "--json"}, fmt.Sprintf(
		`{"blocks":[{"block_id":"block:pane","label":%q,"window_id":%q}]}`, Label, windowID))
	fk.Respond([]string{"block", "call", "-s", sessionID, "--block", "block:pane", "process", "--timeout", "3s"}, `{"foreground":{"pid":1,"name":"agent-status"}}`)
	fk.Respond([]string{"block", "close", "-s", sessionID, "block:pane"}, "")

	p := newPlacer(t, &rex.Exec{Bin: "rex"}, Config{Session: sessionID, Origin: blockTab})
	if err := p.Close(context.Background()); err != nil {
		t.Fatalf("Close: %v", err)
	}
	assertCalls(t, fk.Calls(), []string{
		"block ls -s " + sessionID + " --json",
		"block call -s " + sessionID + " --block block:pane process --timeout 3s",
		"block close -s " + sessionID + " block:pane",
	})
}

func TestNewRequiresSession(t *testing.T) {
	if _, err := New(newFakeRex(), Config{}); err == nil {
		t.Fatal("New accepted an empty session")
	}
}

func TestNewRejectsMalformedIDs(t *testing.T) {
	cases := map[string]Config{
		"bare session":                 {Session: "session"},
		"session with a flag":          {Session: "session:a --force"},
		"session with a space":         {Session: "session:a b"},
		"session without a kind":       {Session: ":a"},
		"origin with a shell fragment": {Session: sessionID, Origin: "block:1; rm -rf /"},
		"origin without a kind":        {Session: sessionID, Origin: blockTab[len("block:"):]},
	}
	for name, cfg := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := New(newFakeRex(), cfg); err == nil {
				t.Fatalf("New accepted %+v", cfg)
			}
		})
	}
}

func TestOpenRejectsMalformedRexBlockID(t *testing.T) {
	f := newFakeRex()
	f.addWindow(windowID, "Tab 1", blockTab)
	f.addBlock("block:1; rm -rf /", Label, windowID)
	p := newPlacer(t, f, Config{Session: sessionID, Origin: blockTab})

	if err := p.Open(context.Background(), Pane); err == nil {
		t.Fatal("Open accepted a malformed block id from rex")
	}
	if f.splits != 0 {
		t.Fatalf("malformed block id created a split")
	}
	assertCalls(t, f.callList(), []string{
		"window ls -s " + sessionID + " --json",
		"block ls -s " + sessionID + " --json",
	})
}

func TestOpenRejectsMalformedAnchor(t *testing.T) {
	f := newFakeRex()
	f.addWindow(windowID, "Tab 1", "block:bad --force")
	p := newPlacer(t, f, Config{Session: sessionID})

	if err := p.Open(context.Background(), Pane); err == nil {
		t.Fatal("Open accepted a malformed anchor id")
	}
	if f.splits != 0 {
		t.Fatalf("malformed anchor created a split")
	}
}

func TestCloseRejectsMalformedRexBlockID(t *testing.T) {
	f := newFakeRex()
	f.addWindow(windowID, "Tab 1", blockTab)
	f.addBlock("block:1; rm -rf /", Label, windowID)
	p := newPlacer(t, f, Config{Session: sessionID, Origin: blockTab})

	if err := p.Close(context.Background()); err == nil {
		t.Fatal("Close accepted a malformed block id from rex")
	}
	if f.closes != 0 {
		t.Fatalf("malformed block id closed a block")
	}
}

func TestOpenPropagatesRexFailure(t *testing.T) {
	f := newFakeRex()
	f.errs["window ls -s "+sessionID+" --json"] = rex.ErrUnreachable
	p := newPlacer(t, f, Config{Session: sessionID})
	if err := p.Open(context.Background(), Pane); !errors.Is(err, rex.ErrUnreachable) {
		t.Fatalf("err = %v, want rex.ErrUnreachable", err)
	}
}
