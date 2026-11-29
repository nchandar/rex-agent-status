//go:build unix

package pi_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/nchandar/rex-agent-status/internal/harness/pi"
)

// A FIFO in the cwd's session directory must not hang Lookup: the head reader
// scans the newest files there.
func TestLookupDoesNotBlockOnFIFOSession(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".pi", "agent", "sessions", "--work-proj--")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(dir, "hostile.jsonl"), 0o600); err != nil {
		t.Fatal(err)
	}
	p := pi.NewWithRunner(home, runner{
		args:   "pi",
		cwd:    "/work/proj",
		lstart: localStart(11, 0, 1),
	}.run)

	done := make(chan bool, 1)
	go func() {
		_, ok := p.Lookup(6260)
		done <- ok
	}()
	select {
	case ok := <-done:
		if !ok {
			t.Fatal("Lookup dropped a known pi process")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Lookup blocked on a FIFO session file")
	}
}
