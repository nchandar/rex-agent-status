//go:build unix

package place

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"
)

// holdLock keeps an exclusive flock on the session lock, as a live opener does.
func holdLock(t *testing.T, dir, session string) *os.File {
	t.Helper()
	f, err := os.OpenFile(filepath.Join(dir, lockName(session)), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatalf("hold lock: %v", err)
	}
	t.Cleanup(func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	})
	return f
}

// staleLockFile leaves a lock behind like a crashed process would.
func staleLockFile(t *testing.T, dir, session string) string {
	t.Helper()
	path := filepath.Join(dir, lockName(session))
	body := fmt.Sprintf("pid=999999\nstarted=%s\nnonce=stale\n",
		time.Now().Add(-2*time.Minute).Format(time.RFC3339Nano))
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Minute)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	return path
}

// A live holder keeps its lock no matter how old the file looks; only the
// kernel releasing the flock makes it available.
func TestLiveLockIsNotStolenWhenOld(t *testing.T) {
	f := newFakeRex()
	f.addWindow(windowID, "Tab 1", blockTab)
	dir := privateDir(t)
	held := holdLock(t, dir, sessionID)
	old := time.Now().Add(-2 * time.Minute)
	if err := os.Chtimes(held.Name(), old, old); err != nil {
		t.Fatal(err)
	}
	p := newPlacer(t, f, Config{Session: sessionID, Origin: blockTab, LockDir: dir, LockWait: 100 * time.Millisecond})

	err := p.Open(context.Background(), Pane)
	if !errors.Is(err, ErrBusy) {
		t.Fatalf("err = %v, want ErrBusy while the live holder keeps its lock", err)
	}
	if len(f.callList()) != 0 {
		t.Fatalf("busy lock reached rex: %q", f.callList())
	}
}

func TestStaleLockFileIsClaimed(t *testing.T) {
	f := newFakeRex()
	f.addWindow(windowID, "Tab 1", blockTab)
	dir := privateDir(t)
	p := newPlacer(t, f, Config{Session: sessionID, Origin: blockTab, LockDir: dir})

	staleLockFile(t, dir, sessionID)

	if err := p.Open(context.Background(), Pane); err != nil {
		t.Fatalf("Open with stale lock: %v", err)
	}
	if f.splits != 1 {
		t.Fatalf("splits = %d, want 1", f.splits)
	}
	release, err := p.acquire(context.Background())
	if err != nil {
		t.Fatalf("lock still held after Open: %v", err)
	}
	release()
}

func TestLockTimesOutWhileHeld(t *testing.T) {
	f := newFakeRex()
	f.addWindow(windowID, "Tab 1", blockTab)
	dir := privateDir(t)
	holdLock(t, dir, sessionID)
	p := newPlacer(t, f, Config{Session: sessionID, Origin: blockTab, LockDir: dir, LockWait: 60 * time.Millisecond})

	start := time.Now()
	err := p.Open(context.Background(), Pane)
	if !errors.Is(err, ErrBusy) {
		t.Fatalf("err = %v, want ErrBusy", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("busy wait took %v", elapsed)
	}
	if len(f.callList()) != 0 {
		t.Fatalf("busy lock reached rex: %q", f.callList())
	}
}

func TestLockWaitHonorsContext(t *testing.T) {
	f := newFakeRex()
	f.addWindow(windowID, "Tab 1", blockTab)
	dir := privateDir(t)
	holdLock(t, dir, sessionID)
	p := newPlacer(t, f, Config{Session: sessionID, Origin: blockTab, LockDir: dir})

	ctx, cancel := context.WithTimeout(context.Background(), 40*time.Millisecond)
	defer cancel()
	err := p.Open(ctx, Pane)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context deadline", err)
	}
}

// A stale lock left by a dead process must not split the pane twice under a
// crowd of openers.
func TestConcurrentOpenWithStaleLockCreatesOnePane(t *testing.T) {
	f := newFakeRex()
	f.addWindow(windowID, "Tab 1", blockTab)
	dir := privateDir(t)
	staleLockFile(t, dir, sessionID)
	p := newPlacer(t, f, Config{Session: sessionID, Origin: blockTab, LockDir: dir})

	const opens = 16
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

func TestOpenTabFocusesExistingPane(t *testing.T) {
	f := newFakeRex()
	f.addWindow(windowID, "Tab 1", blockTab)
	f.addBlock("block:pane", Label, windowID)
	p := newPlacer(t, f, Config{Session: sessionID, Origin: blockTab})

	if err := p.Open(context.Background(), Tab); err != nil {
		t.Fatalf("Open: %v", err)
	}
	if f.runs != 0 {
		t.Fatalf("tab open created a second pane: runs=%d", f.runs)
	}
	assertCalls(t, f.callList(), []string{
		"window ls -s " + sessionID + " --json",
		"block ls -s " + sessionID + " --json",
		"block call -s " + sessionID + " --block block:pane process --timeout 3s",
		"focus -s " + sessionID + " block:pane",
	})
}
