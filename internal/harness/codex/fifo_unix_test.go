//go:build unix

package codex_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/nchandar/rex-agent-status/internal/harness/codex"
)

// A FIFO named like a rollout must not hang Lookup when lsof points at it.
func TestLookupDoesNotBlockOnFIFORollout(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".codex", "sessions", "2026", "01", "01")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	fifo := filepath.Join(dir, "rollout-hostile.jsonl")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	p := codex.NewWithRunner(home, runner{
		openPath: fifo,
		cwd:      "/work/proj",
		comm:     "codex",
		lstart:   time.Date(2026, 1, 1, 11, 0, 1, 0, time.Local).Format("Mon Jan _2 15:04:05 2006"),
	}.run)

	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = p.Lookup(4242)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Lookup blocked on a FIFO rollout")
	}
}
