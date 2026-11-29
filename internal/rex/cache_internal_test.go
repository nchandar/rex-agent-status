package rex

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// cacheRunner answers one process call with the block id as the cwd's owner.
type cacheRunner struct{ calls int }

func (r *cacheRunner) Output(_ context.Context, args ...string) ([]byte, error) {
	r.calls++
	return []byte(`{"foreground":{"pid":1,"name":"claude","cwd":"/work"}}`), nil
}

func (r *cacheRunner) Stream(context.Context, ...string) (io.ReadCloser, error) {
	return nil, fmt.Errorf("no stream")
}

func testClient(t *testing.T) (*Client, time.Time) {
	t.Helper()
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	c := New(&cacheRunner{}, Config{
		Now: func() time.Time { return now },
		Git: func(context.Context, string, ...string) ([]byte, error) { return []byte("main"), nil },
	})
	return c, now
}

func TestProcessCacheStaysBounded(t *testing.T) {
	c, now := testClient(t)
	for i := range 1000 {
		if _, ok := c.process(context.Background(), "session:s", fmt.Sprintf("block:%d", i), now); !ok {
			t.Fatal("process lookup failed")
		}
	}
	c.mu.Lock()
	n := len(c.procs)
	c.mu.Unlock()
	if n > maxCacheEntries {
		t.Fatalf("procs cache holds %d entries, want at most %d", n, maxCacheEntries)
	}
}

func TestBranchCacheStaysBounded(t *testing.T) {
	c, now := testClient(t)
	root := t.TempDir()
	for i := range maxCacheEntries + 100 {
		dir := filepath.Join(root, fmt.Sprintf("d%d", i))
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if got := c.branch(context.Background(), dir, now); got != "main" {
			t.Fatalf("branch(%s) = %q, want main", dir, got)
		}
	}
	c.mu.Lock()
	n := len(c.branches)
	c.mu.Unlock()
	if n > maxCacheEntries {
		t.Fatalf("branches cache holds %d entries, want at most %d", n, maxCacheEntries)
	}
}

func TestCacheDropsExpiredEntries(t *testing.T) {
	c, now := testClient(t)
	c.process(context.Background(), "session:s", "block:old", now)
	c.branch(context.Background(), t.TempDir(), now)

	later := now.Add(2 * time.Minute)
	c.process(context.Background(), "session:s", "block:new", later)
	if _, ok := c.procs["session:s\x00block:old"]; ok {
		t.Fatal("expired process entry survived a later insert")
	}
}

func TestForgetBlockDropsProcessEntry(t *testing.T) {
	c, now := testClient(t)
	c.process(context.Background(), "session:s", "block:gone", now)
	c.ForgetBlock("session:s", "block:gone")
	c.mu.Lock()
	_, ok := c.procs["session:s\x00block:gone"]
	c.mu.Unlock()
	if ok {
		t.Fatal("ForgetBlock left the closed block cached")
	}
}
