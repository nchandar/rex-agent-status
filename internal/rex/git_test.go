package rex_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nchandar/rex-agent-status/internal/fakerex"
	"github.com/nchandar/rex-agent-status/internal/rex"
)

// fakeGit records one call per read-only branch lookup.
type fakeGit struct {
	mu    sync.Mutex
	calls []string
	out   string
	err   error
}

func (g *fakeGit) run(_ context.Context, dir string, args ...string) ([]byte, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.calls = append(g.calls, strings.Join(append([]string{dir}, args...), " "))
	if g.err != nil {
		return nil, g.err
	}
	return []byte(g.out), nil
}

func (g *fakeGit) count() int {
	g.mu.Lock()
	defer g.mu.Unlock()
	return len(g.calls)
}

type testClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *testClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

// scripted puts one agent block in the fake rex, with program_status deciding
// whether the row comes from the status record or the process fallback.
func scripted(t *testing.T, f *fakeRunner, state, app string, cwd string) {
	t.Helper()
	f.out["ls --json"] = `{"sessions":[{"session_id":"s1","label":"S"}]}`
	f.out["block ls -s s1 --json"] = `{"blocks":[{"block_id":"b1","window_id":"w1"}]}`
	f.out["window ls -s s1 --json"] = `{"windows":[{"window_id":"w1","label":"Tab","layers":[{"blocks":[{"block_id":"b1"}]}]}]}`
	if state == "" {
		f.out["block call -s s1 --block b1 program_status --timeout 3s"] = `{"records":[]}`
	} else {
		f.out["block call -s s1 --block b1 program_status --timeout 3s"] = fmt.Sprintf(
			`{"records":[{"id":"","state":%q,"app":%q,"owner":{"pid":7}}]}`, state, app)
	}
	f.out["block call -s s1 --block b1 process --timeout 3s"] = fmt.Sprintf(
		`{"foreground":{"pid":7,"name":"claude","cwd":%s}}`, quoteJSON(cwd))
}

func quoteJSON(s string) string {
	b, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return string(b)
}

func TestSnapshotFillsCwdAndBranch(t *testing.T) {
	dir := t.TempDir()
	f := newFake()
	scripted(t, f, "working", "claude-code", dir)
	git := &fakeGit{out: "feat/live\n"}
	agents, err := rex.New(f, rex.Config{Git: git.run}).Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(agents) != 1 {
		t.Fatalf("got %d agents", len(agents))
	}
	a := agents[0]
	if a.Cwd != dir {
		t.Fatalf("cwd = %q, want %q", a.Cwd, dir)
	}
	if a.Branch != "feat/live" {
		t.Fatalf("branch = %q", a.Branch)
	}
	want := dir + " rev-parse --abbrev-ref HEAD"
	if git.count() != 1 || git.calls[0] != want {
		t.Fatalf("git calls = %v, want [%q]", git.calls, want)
	}
}

func TestCwdCachedPerBlock(t *testing.T) {
	dir := t.TempDir()
	clock := &testClock{t: time.Unix(1000, 0)}
	f := newFake()
	scripted(t, f, "working", "claude-code", dir)
	c := rex.New(f, rex.Config{Now: clock.Now, Git: (&fakeGit{out: "main"}).run})
	for i := 0; i < 3; i++ {
		if _, err := c.Snapshot(context.Background()); err != nil {
			t.Fatalf("Snapshot %d: %v", i, err)
		}
		clock.Advance(time.Second)
	}
	if got := f.callsWith(" process "); got != 1 {
		t.Fatalf("process calls = %d, want 1 inside the cwd TTL", got)
	}

	clock.Advance(10 * time.Second)
	if _, err := c.Snapshot(context.Background()); err != nil {
		t.Fatalf("Snapshot after TTL: %v", err)
	}
	if got := f.callsWith(" process "); got != 2 {
		t.Fatalf("process calls = %d, want 2 after the cwd TTL", got)
	}
}

func TestBranchCacheHitAvoidsSecondExec(t *testing.T) {
	dir := t.TempDir()
	clock := &testClock{t: time.Unix(1000, 0)}
	f := newFake()
	scripted(t, f, "working", "claude-code", dir)
	git := &fakeGit{out: "main"}
	c := rex.New(f, rex.Config{Now: clock.Now, Git: git.run})
	for i := 0; i < 3; i++ {
		if _, err := c.Snapshot(context.Background()); err != nil {
			t.Fatalf("Snapshot %d: %v", i, err)
		}
		clock.Advance(time.Second)
	}
	if got := git.count(); got != 1 {
		t.Fatalf("git execs = %d, want 1 inside the branch TTL", got)
	}

	clock.Advance(30 * time.Second)
	if _, err := c.Snapshot(context.Background()); err != nil {
		t.Fatalf("Snapshot after TTL: %v", err)
	}
	if got := git.count(); got != 2 {
		t.Fatalf("git execs = %d, want 2 after the branch TTL", got)
	}
}

func TestBranchFailureLeavesEmpty(t *testing.T) {
	dir := t.TempDir()
	f := newFake()
	scripted(t, f, "working", "claude-code", dir)
	git := &fakeGit{err: errors.New("not a git repository")}
	agents, err := rex.New(f, rex.Config{Git: git.run}).Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(agents) != 1 || agents[0].Branch != "" {
		t.Fatalf("agents = %+v, want one row with an empty branch", agents)
	}
}

func TestBranchSkippedForMissingCwd(t *testing.T) {
	f := newFake()
	scripted(t, f, "working", "claude-code", filepath.Join(t.TempDir(), "gone"))
	git := &fakeGit{out: "main"}
	agents, err := rex.New(f, rex.Config{Git: git.run}).Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(agents) != 1 || agents[0].Branch != "" {
		t.Fatalf("agents = %+v", agents)
	}
	if got := git.count(); got != 0 {
		t.Fatalf("git ran %d times for a missing cwd", got)
	}
}

func TestHostileCwdIsSanitized(t *testing.T) {
	dir := t.TempDir()
	f := newFake()
	scripted(t, f, "working", "claude-code", dir+"\x1b[31m")
	git := &fakeGit{out: "main"}
	agents, err := rex.New(f, rex.Config{Git: git.run}).Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(agents) != 1 {
		t.Fatalf("got %d agents", len(agents))
	}
	a := agents[0]
	if strings.ContainsAny(a.Cwd, "\x1b") || a.Cwd != dir {
		t.Fatalf("cwd = %q, want %q without escapes", a.Cwd, dir)
	}
	// The escape is part of the real name, so no branch resolves for it.
	if a.Branch != "" {
		t.Fatalf("branch = %q, want empty for a raw cwd that does not exist", a.Branch)
	}
}

func TestProcessFallbackCwdIsSanitized(t *testing.T) {
	dir := t.TempDir()
	f := newFake()
	scripted(t, f, "", "", dir+"\x1b]0;owned\x07")
	git := &fakeGit{out: "main"}
	agents, err := rex.New(f, rex.Config{Git: git.run}).Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(agents) != 1 {
		t.Fatalf("got %d agents", len(agents))
	}
	if got := agents[0].Cwd; got != dir || strings.Contains(got, "owned") {
		t.Fatalf("cwd = %q, want %q", got, dir)
	}
}

func TestDefaultGitSeamPassesCwdAfterDashC(t *testing.T) {
	fk := fakerex.Install(t)
	log := filepath.Join(t.TempDir(), "git.log")
	t.Setenv("GIT_LOG", log)
	script := "#!/bin/sh\nprintf '%s' \"$*\" > \"$GIT_LOG\"\necho main\n"
	if err := os.WriteFile(filepath.Join(fk.Dir(), "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	f := newFake()
	scripted(t, f, "working", "claude-code", dir)
	agents, err := rex.New(f, rex.Config{}).Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(agents) != 1 || agents[0].Branch != "main" {
		t.Fatalf("agents = %+v", agents)
	}
	got, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	want := "-C " + dir + " rev-parse --abbrev-ref HEAD"
	if string(got) != want {
		t.Fatalf("git argv = %q, want %q", got, want)
	}
}
