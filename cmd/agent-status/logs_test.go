package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// stateLogFile writes body to the log under a synthetic XDG state root.
func stateLogFile(t *testing.T, body string) string {
	t.Helper()
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	dir := filepath.Join(state, "rex-agent-status")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "agent-status.log")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// TestLogsSanitizesOnRead proves a control sequence written into the file by
// another process cannot reach the terminal through `logs`.
func TestLogsSanitizesOnRead(t *testing.T) {
	stateLogFile(t, "keep one\ntime=x level=WARN msg=ok\n"+
		"time=x level=WARN msg=forged\x1b]52;c;QQ==\x07\x1b[2J\x1b]0;pwn\x07\n")
	var out, errOut bytes.Buffer
	if err := runLogs([]string{"-n", "5"}, &out, &errOut); err != nil {
		t.Fatalf("logs: %v", err)
	}
	if strings.ContainsAny(out.String(), "\x1b\x07") {
		t.Fatalf("logs printed a control sequence: %q", out.String())
	}
	if !strings.Contains(out.String(), "forged") {
		t.Fatalf("logs dropped the whole line instead of the escape: %q", out.String())
	}
}

// recordWriter keeps what it is given and fails on the nth write, so followLog
// returns instead of polling forever.
type recordWriter struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	writes int
	failAt int
	fired  chan struct{}
	once   sync.Once
}

func (w *recordWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	w.buf.Write(p)
	w.writes++
	n := w.writes
	w.mu.Unlock()
	if w.fired != nil {
		w.once.Do(func() { close(w.fired) })
	}
	if w.failAt > 0 && n >= w.failAt {
		return 0, io.ErrClosedPipe
	}
	return len(p), nil
}

func (w *recordWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

// TestFollowSanitizesOnRead proves --follow passes new bytes through the same
// sanitizer as the tail, so an escape split across polls cannot paint.
func TestFollowSanitizesOnRead(t *testing.T) {
	path := stateLogFile(t, "start\n")
	old := followInterval
	followInterval = time.Millisecond
	t.Cleanup(func() { followInterval = old })

	w := &recordWriter{failAt: 2, fired: make(chan struct{})}
	done := make(chan error, 1)
	go func() { done <- followLog(path, 1, w) }()
	<-w.fired // the initial tail has printed; the loop is about to stat
	time.Sleep(20 * time.Millisecond)

	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("\x1b]0;pwn\x07late\x1b[2J\n"); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	select {
	case err := <-done:
		if err == nil {
			t.Fatal("followLog swallowed the writer error")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("followLog did not return")
	}
	if got := w.String(); strings.ContainsAny(got, "\x1b\x07") {
		t.Fatalf("follow printed a control sequence: %q", got)
	} else if !strings.Contains(got, "late") {
		t.Fatalf("follow dropped the line text: %q", got)
	}
}
