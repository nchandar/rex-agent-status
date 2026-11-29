//go:build unix

package claude_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/nchandar/rex-agent-status/internal/harness/claude"
)

// A FIFO where a transcript should be must not hang Lookup: the agent owns the
// directory it writes and can plant one.
func TestLookupDoesNotBlockOnFIFOTranscript(t *testing.T) {
	home := t.TempDir()
	sessions := filepath.Join(home, ".claude", "sessions")
	if err := os.MkdirAll(sessions, 0o700); err != nil {
		t.Fatal(err)
	}
	pidFile := filepath.Join(sessions, "4242.json")
	body := `{"pid":4242,"sessionId":"abc-123","cwd":"/work/proj"}`
	if err := os.WriteFile(pidFile, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, ".claude", "projects", "-work-proj")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	mkfifo(t, filepath.Join(dir, "abc-123.jsonl"))

	done := make(chan bool, 1)
	go func() {
		_, ok := claude.New(home).Lookup(4242)
		done <- ok
	}()
	select {
	case ok := <-done:
		if !ok {
			t.Fatal("Lookup dropped a known session")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Lookup blocked on a FIFO transcript")
	}
}

// A FIFO where the pid file should be must not hang either.
func TestLookupDoesNotBlockOnFIFOSessionFile(t *testing.T) {
	home := t.TempDir()
	sessions := filepath.Join(home, ".claude", "sessions")
	if err := os.MkdirAll(sessions, 0o700); err != nil {
		t.Fatal(err)
	}
	mkfifo(t, filepath.Join(sessions, "4242.json"))

	done := make(chan bool, 1)
	go func() {
		_, ok := claude.New(home).Lookup(4242)
		done <- ok
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Lookup blocked on a FIFO pid file")
	}
}

func mkfifo(t *testing.T, path string) {
	t.Helper()
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
}
