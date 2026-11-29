// Package place opens, closes and toggles the agent-status pane in a Rex
// session. Placement is idempotent: a session holds at most one block labelled
// agent-status, and concurrent opens meet at a per-session lock.
package place

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/nchandar/rex-agent-status/internal/rex"
)

// Label marks the agent-status block. Open, Close and Toggle find a pane by
// this label plus its foreground process, so a pane restored by Rex is still
// found while a foreign block reusing the label is left alone.
const Label = "agent-status"

// Exit statuses a CLI reports for placement results.
const (
	ExitOK      = 0
	ExitError   = 1
	ExitRefused = 3
)

var (
	// ErrWorkerTab refuses placement from a dev-kit worker tab; the UI pane
	// would otherwise be created inside another agent's tab.
	ErrWorkerTab = errors.New("refusing to place agent-status from a worker tab")
	// ErrBusy means another placement held the session lock too long.
	ErrBusy = errors.New("agent-status placement is already in progress")
	// ErrUnsafeLock refuses a lock path another user could control.
	ErrUnsafeLock = errors.New("place: lock path is not private to this user")
	// errLockHeld marks a lock another opener still holds.
	errLockHeld = errors.New("place: lock held")
)

// Mode is where Open puts a new pane.
type Mode string

const (
	// Pane splits the caller's window beside the origin block.
	Pane Mode = "pane"
	// Tab opens a new window (tab) holding the pane.
	Tab Mode = "tab"
)

func (m Mode) valid() bool { return m == Pane || m == Tab }

// Config is the placement input. Zero optional fields take defaults.
type Config struct {
	// Session is the Rex session id, required.
	Session string
	// Origin is the caller's block id (REX_BLOCK). It picks the window whose
	// worker label is checked and is the split anchor; empty means the active
	// window and its focused block.
	Origin string
	// Program is the command the pane runs; default agent-status.
	Program []string
	// Getenv reads the environment for the worker check; default os.Getenv.
	Getenv func(string) string
	// LockDir holds the per-session locks; default under os.UserCacheDir.
	LockDir string
	// LockWait bounds lock contention; default 5s covers a slow split.
	LockWait time.Duration
}

// Placer drives placement over a Rex Runner.
type Placer struct {
	runner rex.Runner
	cfg    Config
}

// New validates the session and fills config defaults.
func New(r rex.Runner, cfg Config) (*Placer, error) {
	if strings.TrimSpace(cfg.Session) == "" {
		return nil, errors.New("place: session is required")
	}
	if !sessionIDPattern.MatchString(cfg.Session) {
		return nil, fmt.Errorf("place: invalid session id %q", cfg.Session)
	}
	if cfg.Origin != "" && !blockIDPattern.MatchString(cfg.Origin) {
		return nil, fmt.Errorf("place: invalid origin block id %q", cfg.Origin)
	}
	if len(cfg.Program) == 0 {
		cfg.Program = []string{"agent-status"}
	}
	if cfg.Getenv == nil {
		cfg.Getenv = os.Getenv
	}
	if cfg.LockDir == "" {
		cache, err := os.UserCacheDir()
		if err != nil {
			return nil, fmt.Errorf("place: lock dir: %w", err)
		}
		cfg.LockDir = filepath.Join(cache, "rex-agent-status")
	}
	if cfg.LockWait <= 0 {
		cfg.LockWait = 5 * time.Second
	}
	return &Placer{runner: r, cfg: cfg}, nil
}

// Open focuses an existing agent-status block, or creates one in mode.
func (p *Placer) Open(ctx context.Context, mode Mode) error {
	if !mode.valid() {
		return fmt.Errorf("place: unknown mode %q", mode)
	}
	if err := p.workerEnvErr(); err != nil {
		return err
	}
	return p.withLock(ctx, func() error {
		win, err := p.callerWindow(ctx)
		if err != nil {
			return err
		}
		if isWorkerLabel(win.Label) {
			return refusal(win.Label)
		}
		blocks, err := p.listBlocks(ctx)
		if err != nil {
			return err
		}
		return p.openWith(ctx, mode, win, blocks)
	})
}

// Close closes the agent-status block when present and is otherwise a no-op.
func (p *Placer) Close(ctx context.Context) error {
	return p.withLock(ctx, func() error {
		blocks, err := p.listBlocks(ctx)
		if err != nil {
			return err
		}
		b, ok, err := p.ourBlock(ctx, blocks)
		if err != nil {
			return err
		}
		if !ok {
			return nil
		}
		return p.closeBlock(ctx, b.ID)
	})
}

// Toggle closes the agent-status block when present, else opens it. Closing
// from a worker tab is allowed; creating there refuses, like Open.
func (p *Placer) Toggle(ctx context.Context, mode Mode) error {
	if !mode.valid() {
		return fmt.Errorf("place: unknown mode %q", mode)
	}
	return p.withLock(ctx, func() error {
		blocks, err := p.listBlocks(ctx)
		if err != nil {
			return err
		}
		b, ok, err := p.ourBlock(ctx, blocks)
		if err != nil {
			return err
		}
		if ok {
			return p.closeBlock(ctx, b.ID)
		}
		if err := p.workerEnvErr(); err != nil {
			return err
		}
		win, err := p.callerWindow(ctx)
		if err != nil {
			return err
		}
		if isWorkerLabel(win.Label) {
			return refusal(win.Label)
		}
		return p.openWith(ctx, mode, win, blocks)
	})
}

// ExitCode maps a placement error to a CLI exit status.
func ExitCode(err error) int {
	switch {
	case err == nil:
		return ExitOK
	case errors.Is(err, ErrWorkerTab):
		return ExitRefused
	default:
		return ExitError
	}
}

// ownBlock reports whether b is the pane this program put there. The label
// alone is not enough: any program in the session can reuse it.
func (p *Placer) ownBlock(ctx context.Context, b block) (bool, error) {
	if !blockIDPattern.MatchString(b.ID) {
		return false, fmt.Errorf("place: invalid block id %q from rex", b.ID)
	}
	var proc struct {
		Foreground struct {
			Name string `json:"name"`
		} `json:"foreground"`
	}
	if err := p.query(ctx, &proc, "block", "call", "-s", p.cfg.Session, "--block", b.ID, "process", "--timeout", "3s"); err != nil {
		return false, err
	}
	name := strings.ToLower(filepath.Base(strings.TrimSpace(proc.Foreground.Name)))
	return name == p.programName(), nil
}

func (p *Placer) programName() string {
	return strings.ToLower(filepath.Base(p.cfg.Program[0]))
}

// ourBlock returns the labelled block only when its foreground process is the
// pane program. A labelled foreign block is reported as absent.
func (p *Placer) ourBlock(ctx context.Context, blocks []block) (block, bool, error) {
	for _, b := range blocks {
		if b.Label != Label {
			continue
		}
		ok, err := p.ownBlock(ctx, b)
		if err != nil {
			return block{}, false, err
		}
		if ok {
			return b, true, nil
		}
	}
	return block{}, false, nil
}

func (p *Placer) openWith(ctx context.Context, mode Mode, win window, blocks []block) error {
	b, ok, err := p.ourBlock(ctx, blocks)
	if err != nil {
		return err
	}
	if ok {
		_, err := p.runner.Output(ctx, "focus", "-s", p.cfg.Session, b.ID)
		return err
	}
	return p.create(ctx, mode, win)
}

func (p *Placer) create(ctx context.Context, mode Mode, win window) error {
	var args []string
	switch mode {
	case Pane:
		anchor := p.cfg.Origin
		if anchor == "" {
			anchor = win.FocusedBlockID
		}
		if anchor == "" {
			return fmt.Errorf("place: window %s has no focused block to split", win.ID)
		}
		if !blockIDPattern.MatchString(anchor) {
			return fmt.Errorf("place: invalid anchor block id %q", anchor)
		}
		args = []string{
			"split", "-s", p.cfg.Session, "-b", anchor,
			"--split=right", "--ratio", "30", "--focus=false",
			"--label", Label, "--",
		}
	case Tab:
		// run creates a window and labels the block in one call; window new
		// only labels the tab and would need a second rename.
		args = []string{"run", "-s", p.cfg.Session, "--label", Label, "--focus=false", "--"}
	default:
		return fmt.Errorf("place: unknown mode %q", mode)
	}
	args = append(args, p.cfg.Program...)
	_, err := p.runner.Output(ctx, args...)
	return err
}

func (p *Placer) closeBlock(ctx context.Context, id string) error {
	if !blockIDPattern.MatchString(id) {
		return fmt.Errorf("place: invalid block id %q from rex", id)
	}
	_, err := p.runner.Output(ctx, "block", "close", "-s", p.cfg.Session, id)
	return err
}

// workerEnvErr catches a dev-kit worker even when its tab label is not one.
func (p *Placer) workerEnvErr() error {
	depth := strings.TrimSpace(p.cfg.Getenv("DEVKIT_DEPTH"))
	if depth != "" && depth != "0" {
		return fmt.Errorf("%w: DEVKIT_DEPTH=%s", ErrWorkerTab, depth)
	}
	return nil
}

func refusal(label string) error {
	return fmt.Errorf("%w: window %q", ErrWorkerTab, label)
}

// taskIDPattern is the id dev-kit spawn puts in front of a worker tab label.
var taskIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*-\d{6}-\d{6}-\d{4}$`)

// Session and block ids are passed to rex as positionals; anything outside
// this shape is refused rather than risk rex reading it as a flag.
var (
	sessionIDPattern = regexp.MustCompile(`^session:[A-Za-z0-9-]+$`)
	blockIDPattern   = regexp.MustCompile(`^block:[A-Za-z0-9-]+$`)
)

var workerCLIs = map[string]bool{"claude": true, "codex": true, "opencode": true, "pi": true}

// isWorkerLabel matches the "<id> · <cli>[ · <shape>]" labels dev-kit spawns.
func isWorkerLabel(label string) bool {
	parts := strings.Split(label, " · ")
	if len(parts) != 2 && len(parts) != 3 {
		return false
	}
	if !taskIDPattern.MatchString(parts[0]) || !workerCLIs[parts[1]] {
		return false
	}
	return len(parts) == 2 || (parts[2] != "" && isShape(parts[2]))
}

func isShape(s string) bool {
	for i, r := range s {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= '0' && r <= '9', r == '-':
			if i == 0 {
				return false
			}
		default:
			return false
		}
	}
	return true
}

type block struct {
	ID       string
	Label    string
	WindowID string
}

type window struct {
	ID             string
	Label          string
	FocusedBlockID string
	Blocks         []string
}

type blockListJSON struct {
	Blocks []struct {
		BlockID  string `json:"block_id"`
		Label    string `json:"label"`
		WindowID string `json:"window_id"`
	} `json:"blocks"`
}

type windowListJSON struct {
	ActiveWindowID string `json:"active_window_id"`
	Windows        []struct {
		WindowID       string `json:"window_id"`
		Label          string `json:"label"`
		FocusedBlockID string `json:"focused_block_id"`
		Layers         []struct {
			Blocks []struct {
				BlockID string `json:"block_id"`
			} `json:"blocks"`
		} `json:"layers"`
	} `json:"windows"`
}

func (p *Placer) listBlocks(ctx context.Context) ([]block, error) {
	var out blockListJSON
	if err := p.query(ctx, &out, "block", "ls", "-s", p.cfg.Session, "--json"); err != nil {
		return nil, err
	}
	blocks := make([]block, 0, len(out.Blocks))
	for _, b := range out.Blocks {
		blocks = append(blocks, block{ID: b.BlockID, Label: b.Label, WindowID: b.WindowID})
	}
	return blocks, nil
}

// callerWindow finds the tab the command runs in: the origin block's window,
// else the session's active window.
func (p *Placer) callerWindow(ctx context.Context) (window, error) {
	var out windowListJSON
	if err := p.query(ctx, &out, "window", "ls", "-s", p.cfg.Session, "--json"); err != nil {
		return window{}, err
	}
	var windows []window
	for _, w := range out.Windows {
		windows = append(windows, window{
			ID:             w.WindowID,
			Label:          w.Label,
			FocusedBlockID: w.FocusedBlockID,
			Blocks:         layerBlocks(w.Layers),
		})
	}
	if p.cfg.Origin != "" {
		for _, w := range windows {
			for _, id := range w.Blocks {
				if id == p.cfg.Origin {
					return w, nil
				}
			}
		}
		return window{}, fmt.Errorf("place: origin block %s is not in session %s", p.cfg.Origin, p.cfg.Session)
	}
	for _, w := range windows {
		if w.ID == out.ActiveWindowID {
			return w, nil
		}
	}
	if len(windows) == 1 {
		return windows[0], nil
	}
	return window{}, fmt.Errorf("place: session %s has no active window", p.cfg.Session)
}

func layerBlocks(layers []struct {
	Blocks []struct {
		BlockID string `json:"block_id"`
	} `json:"blocks"`
},
) []string {
	var ids []string
	for _, l := range layers {
		for _, b := range l.Blocks {
			ids = append(ids, b.BlockID)
		}
	}
	return ids
}

func (p *Placer) query(ctx context.Context, v any, args ...string) error {
	out, err := p.runner.Output(ctx, args...)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(out, v); err != nil {
		return fmt.Errorf("rex %s: decode: %w", strings.Join(args, " "), err)
	}
	return nil
}

func (p *Placer) withLock(ctx context.Context, fn func() error) error {
	release, err := p.acquire(ctx)
	if err != nil {
		return err
	}
	defer release()
	return fn()
}

// acquire takes the session's advisory lock. The kernel drops a flock when its
// holder exits, so a crashed opener cannot block the session; the file itself
// is left in place because unlinking it would let a waiter and a new opener
// lock two different inodes at once.
func (p *Placer) acquire(ctx context.Context) (func(), error) {
	dir := p.cfg.LockDir
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("place: lock dir: %w", err)
	}
	if err := verifyLockDir(dir, os.Getuid()); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, lockName(p.cfg.Session))
	deadline := time.Now().Add(p.cfg.LockWait)
	for {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
		if err != nil {
			return nil, fmt.Errorf("place: lock: %w", err)
		}
		if err := verifyLockFile(path, f); err != nil {
			_ = f.Close()
			return nil, err
		}
		if held := flockExclusive(f); held != nil {
			_ = f.Close()
			if !errors.Is(held, errLockHeld) {
				return nil, fmt.Errorf("place: lock: %w", held)
			}
		} else {
			writeOwner(f)
			return func() {
				flockRelease(f)
				_ = f.Close()
			}, nil
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("%w: %s", ErrBusy, path)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(20 * time.Millisecond):
		}
	}
}

// verifyLockDir refuses a directory another user created, can replace, or can
// read: a shared lock dir would let them hold or delete this session's lock.
func verifyLockDir(path string, uid int) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("place: lock dir: %w", err)
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() || fi.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("%w: %s", ErrUnsafeLock, path)
	}
	if owner, ok := fileUID(fi); !ok || owner != uid {
		return fmt.Errorf("%w: %s", ErrUnsafeLock, path)
	}
	return nil
}

// verifyLockFile keeps the opened lock on the exact private file at path; a
// symlink or a swapped inode could redirect the token outside our dir.
func verifyLockFile(path string, f *os.File) error {
	fi, err := os.Lstat(path)
	if err != nil {
		return fmt.Errorf("place: lock: %w", err)
	}
	opened, err := f.Stat()
	if err != nil {
		return fmt.Errorf("place: lock: %w", err)
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.Mode().IsRegular() ||
		fi.Mode().Perm()&0o077 != 0 || !os.SameFile(fi, opened) {
		return fmt.Errorf("%w: %s", ErrUnsafeLock, path)
	}
	if owner, ok := fileUID(fi); !ok || owner != os.Getuid() {
		return fmt.Errorf("%w: %s", ErrUnsafeLock, path)
	}
	return nil
}

// writeOwner records the holder for diagnostics; the flock, not the token,
// decides who owns the lock.
func writeOwner(f *os.File) {
	var nonce [8]byte
	_, _ = rand.Read(nonce[:])
	token := fmt.Sprintf("pid=%d\nstarted=%s\nnonce=%s\n",
		os.Getpid(), time.Now().UTC().Format(time.RFC3339Nano), hex.EncodeToString(nonce[:]))
	_ = f.Truncate(0)
	_, _ = f.WriteAt([]byte(token), 0)
}

func lockName(session string) string {
	sum := sha256.Sum256([]byte(session))
	return "agent-status-" + hex.EncodeToString(sum[:8]) + ".lock"
}
