package rex

import (
	"context"
	"os"
	"os/exec"
	"time"

	"github.com/nchandar/rex-agent-status/internal/model"
)

const (
	// branchTTL keeps a changed branch visible without one git exec per frame.
	branchTTL = 30 * time.Second
	// gitTimeout bounds one read-only lookup; a hung git must not stall a refresh.
	gitTimeout = 2 * time.Second
)

// GitExec runs one read-only git command. The dir is always a separate argv
// entry after -C, never part of a shell string.
type GitExec func(ctx context.Context, dir string, args ...string) ([]byte, error)

func execGit(ctx context.Context, dir string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	argv := append([]string{"-C", dir}, args...)
	cmd := exec.CommandContext(ctx, "git", argv...)
	cmd.WaitDelay = 100 * time.Millisecond
	return cmd.Output()
}

type cachedBranch struct {
	name string
	at   time.Time
}

// branchFlight lets one goroutine read a branch while its peers wait, so a
// concurrent snapshot still runs git once per cwd.
type branchFlight struct {
	done chan struct{}
}

// branch reads the current branch for an existing directory. Any failure leaves
// it empty; the pane never blocks on or reports a git error.
func (c *Client) branch(ctx context.Context, cwd string, now time.Time) string {
	if cwd == "" {
		return ""
	}
	c.mu.Lock()
	if e, ok := c.branches[cwd]; ok && fresh(now, e.at, branchTTL) {
		c.mu.Unlock()
		return e.name
	}
	if f, ok := c.flights[cwd]; ok {
		c.mu.Unlock()
		select {
		case <-f.done:
		case <-ctx.Done():
			return ""
		}
		c.mu.Lock()
		name := c.branches[cwd].name
		c.mu.Unlock()
		return name
	}
	f := &branchFlight{done: make(chan struct{})}
	c.flights[cwd] = f
	c.mu.Unlock()
	name := ""
	if isDir(cwd) {
		if out, err := c.cfg.Git(ctx, cwd, "rev-parse", "--abbrev-ref", "HEAD"); err == nil {
			name = model.Sanitize(string(out))
		}
	}
	c.mu.Lock()
	pruneBranches(c.branches, now)
	c.branches[cwd] = cachedBranch{name: name, at: now}
	delete(c.flights, cwd)
	close(f.done)
	c.mu.Unlock()
	return name
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

// fresh treats a clock that moved backwards as stale.
func fresh(now, at time.Time, ttl time.Duration) bool {
	d := now.Sub(at)
	return d >= 0 && d < ttl
}
