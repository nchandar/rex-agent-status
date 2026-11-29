package place

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestDefaultLockDirIsUnderUserCache(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	cache, err := os.UserCacheDir()
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(cache, "rex-agent-status")

	f := newFakeRex()
	f.addWindow(windowID, "Tab 1", blockTab)
	p, err := New(f, Config{Session: sessionID, Origin: blockTab, Getenv: func(string) string { return "" }})
	if err != nil {
		t.Fatal(err)
	}
	if p.cfg.LockDir != want {
		t.Fatalf("lock dir = %q, want %q", p.cfg.LockDir, want)
	}
	if err := p.Open(context.Background(), Pane); err != nil {
		t.Fatalf("Open: %v", err)
	}
	fi, err := os.Lstat(want)
	if err != nil {
		t.Fatal(err)
	}
	if !fi.IsDir() || fi.Mode().Perm() != 0o700 {
		t.Fatalf("lock dir mode = %v, want directory 0700", fi.Mode())
	}
}

func TestLockDirRejectsSymlink(t *testing.T) {
	f := newFakeRex()
	f.addWindow(windowID, "Tab 1", blockTab)
	root := t.TempDir()
	target := filepath.Join(root, "target")
	if err := os.Mkdir(target, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	p := newPlacer(t, f, Config{Session: sessionID, Origin: blockTab, LockDir: link})

	err := p.Open(context.Background(), Pane)
	if !errors.Is(err, ErrUnsafeLock) {
		t.Fatalf("err = %v, want ErrUnsafeLock", err)
	}
	if len(f.callList()) != 0 {
		t.Fatalf("unsafe lock dir reached rex: %q", f.callList())
	}
}

func TestLockDirRejectsLooseMode(t *testing.T) {
	f := newFakeRex()
	f.addWindow(windowID, "Tab 1", blockTab)
	dir := filepath.Join(t.TempDir(), "locks")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	p := newPlacer(t, f, Config{Session: sessionID, Origin: blockTab, LockDir: dir})

	if err := p.Open(context.Background(), Pane); !errors.Is(err, ErrUnsafeLock) {
		t.Fatalf("err = %v, want ErrUnsafeLock", err)
	}
	if len(f.callList()) != 0 {
		t.Fatalf("unsafe lock dir reached rex: %q", f.callList())
	}
}

func TestLockDirRejectsAnotherOwner(t *testing.T) {
	dir := privateDir(t)
	if err := verifyLockDir(dir, os.Getuid()); err != nil {
		t.Fatalf("own lock dir refused: %v", err)
	}
	if err := verifyLockDir(dir, os.Getuid()+1); !errors.Is(err, ErrUnsafeLock) {
		t.Fatalf("err = %v, want ErrUnsafeLock", err)
	}
}

func TestLockFileRejectsSymlink(t *testing.T) {
	f := newFakeRex()
	f.addWindow(windowID, "Tab 1", blockTab)
	dir := privateDir(t)
	victim := filepath.Join(dir, "victim")
	if err := os.WriteFile(victim, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, lockName(sessionID))
	if err := os.Symlink(victim, path); err != nil {
		t.Fatal(err)
	}
	p := newPlacer(t, f, Config{Session: sessionID, Origin: blockTab, LockDir: dir})

	if err := p.Open(context.Background(), Pane); !errors.Is(err, ErrUnsafeLock) {
		t.Fatalf("err = %v, want ErrUnsafeLock", err)
	}
	body, err := os.ReadFile(victim)
	if err != nil {
		t.Fatal(err)
	}
	if string(body) != "keep" {
		t.Fatalf("symlinked lock was written: %q", body)
	}
}

func TestLockFileRejectsLooseMode(t *testing.T) {
	f := newFakeRex()
	f.addWindow(windowID, "Tab 1", blockTab)
	dir := privateDir(t)
	path := filepath.Join(dir, lockName(sessionID))
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	p := newPlacer(t, f, Config{Session: sessionID, Origin: blockTab, LockDir: dir})

	if err := p.Open(context.Background(), Pane); !errors.Is(err, ErrUnsafeLock) {
		t.Fatalf("err = %v, want ErrUnsafeLock", err)
	}
}
