//go:build unix

package obs

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

// TestRefusesFIFO proves Open never blocks on a named pipe planted at the log
// path; a FIFO would hang the pane on the first warning.
func TestRefusesFIFO(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "agent-status.log")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	if _, err := Open(Options{Path: path, Level: LevelDebug}); err == nil {
		t.Fatal("Open accepted a FIFO")
	}
}

// TestRefusesHardlink proves a second name to another file is refused, so the
// log cannot be appended into a file the user keeps for something else.
func TestRefusesHardlink(t *testing.T) {
	dir := t.TempDir()
	victim := filepath.Join(dir, "precious.txt")
	if err := os.WriteFile(victim, []byte("precious\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "agent-status.log")
	if err := os.Link(victim, path); err != nil {
		t.Skipf("link: %v", err)
	}
	if _, err := Open(Options{Path: path, Level: LevelDebug}); err == nil ||
		!strings.Contains(err.Error(), "hardlink") {
		t.Fatalf("Open accepted a hardlink: err=%v", err)
	}
	if _, err := OpenRegular(path); err == nil {
		t.Fatal("OpenRegular accepted a hardlink")
	}
	body, err := os.ReadFile(victim)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "precious\n" {
		t.Fatalf("victim changed: %q", body)
	}
	if fi, err := os.Stat(victim); err == nil && fi.Mode().Perm() != 0o644 {
		t.Fatalf("victim mode changed to %o", fi.Mode().Perm())
	}
}

// TestOpenLogDoesNotBlockOnFIFO proves the open flags themselves are safe: a
// FIFO with no reader must fail at once, not wait inside OpenFile.
func TestOpenLogDoesNotBlockOnFIFO(t *testing.T) {
	path := filepath.Join(t.TempDir(), "agent-status.log")
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		f, err := openLog(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if f != nil {
			_ = f.Close()
		}
		done <- err
	}()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("openLog opened a FIFO")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("openLog blocked on a FIFO")
	}
}

// TestFIFOSwapDoesNotHang swaps a FIFO in and out under a writing rotator. The
// open carries O_NOFOLLOW|O_NONBLOCK so the swap cannot block inside the lock
// and stall every caller, the UI goroutine included.
func TestFIFOSwapDoesNotHang(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "agent-status.log")
	r := newRotator(path, 0, 0)
	defer r.Close()

	stop := make(chan struct{})
	swapped := make(chan struct{})
	go func() {
		defer close(swapped)
		for {
			select {
			case <-stop:
				return
			default:
			}
			_ = os.Remove(path)
			_ = syscall.Mkfifo(path, 0o600)
		}
	}()

	done := make(chan struct{})
	go func() {
		defer close(done)
		for i := 0; i < 500; i++ {
			_, _ = r.Write([]byte("time=x level=WARN msg=swap\n"))
			if i%50 == 0 {
				time.Sleep(time.Millisecond)
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		close(stop)
		t.Fatal("Write hung on a swapped-in FIFO")
	}
	close(stop)
	<-swapped
}
