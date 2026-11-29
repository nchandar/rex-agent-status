package rex

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/nchandar/rex-agent-status/internal/model"
)

// Config tunes polling and reconnect timing. Zero fields take defaults.
type Config struct {
	PollEvery  time.Duration // fallback refresh while the stream is down, default 2s
	MinBackoff time.Duration // first reconnect delay, default 500ms
	MaxBackoff time.Duration // reconnect delay cap, default 30s
	// Now is the clock for ages, caches and the snapshot rate limit.
	Now func() time.Time
	// Git reads the branch for a cwd; nil uses the git binary.
	Git GitExec
}

func (c Config) withDefaults() Config {
	if c.PollEvery <= 0 {
		c.PollEvery = 2 * time.Second
	}
	if c.MinBackoff <= 0 {
		c.MinBackoff = 500 * time.Millisecond
	}
	if c.MaxBackoff <= 0 {
		c.MaxBackoff = 30 * time.Second
	}
	if c.MaxBackoff < c.MinBackoff {
		c.MaxBackoff = c.MinBackoff
	}
	if c.Now == nil {
		c.Now = time.Now
	}
	if c.Git == nil {
		c.Git = execGit
	}
	return c
}

// Client reads Rex state. It is safe for concurrent use if the Runner is.
type Client struct {
	runner Runner
	cfg    Config

	mu       sync.Mutex
	procs    map[string]cachedProcess
	titles   map[string]cachedTitle
	branches map[string]cachedBranch
	flights  map[string]*branchFlight
}

// maxCacheEntries bounds the per-client caches. A process that cds through
// many directories or closes many blocks must not grow the pane forever.
const maxCacheEntries = 256

// ForgetBlock drops the cached process and title for a block Rex reported
// closed or renamed, so the next read sees the new state.
func (c *Client) ForgetBlock(sessionID, blockID string) {
	key := sessionID + "\x00" + blockID
	c.mu.Lock()
	delete(c.procs, key)
	delete(c.titles, key)
	c.mu.Unlock()
}

// pruneTitles is pruneProcs for the title cache.
func pruneTitles(m map[string]cachedTitle, now time.Time) {
	for k, e := range m {
		if !fresh(now, e.at, titleTTL) {
			delete(m, k)
		}
	}
	for len(m) >= maxCacheEntries {
		oldest := ""
		var oldestAt time.Time
		for k, e := range m {
			if oldest == "" || e.at.Before(oldestAt) {
				oldest, oldestAt = k, e.at
			}
		}
		delete(m, oldest)
	}
}

// pruneProcs drops expired entries and keeps the newest maxCacheEntries; the
// caller holds mu.
func pruneProcs(m map[string]cachedProcess, now time.Time) {
	for k, e := range m {
		if !fresh(now, e.at, processTTL) {
			delete(m, k)
		}
	}
	for len(m) >= maxCacheEntries {
		oldest := ""
		var oldestAt time.Time
		for k, e := range m {
			if oldest == "" || e.at.Before(oldestAt) {
				oldest, oldestAt = k, e.at
			}
		}
		delete(m, oldest)
	}
}

// pruneBranches is pruneProcs for the branch cache.
func pruneBranches(m map[string]cachedBranch, now time.Time) {
	for k, e := range m {
		if !fresh(now, e.at, branchTTL) {
			delete(m, k)
		}
	}
	for len(m) >= maxCacheEntries {
		oldest := ""
		var oldestAt time.Time
		for k, e := range m {
			if oldest == "" || e.at.Before(oldestAt) {
				oldest, oldestAt = k, e.at
			}
		}
		delete(m, oldest)
	}
}

// Source is the read side the UI depends on.
type Source interface {
	Snapshot(ctx context.Context) ([]model.Agent, error)
	Watch(ctx context.Context) <-chan Event
}

var _ Source = (*Client)(nil)

// New builds a client over the given Runner.
func New(r Runner, cfg Config) *Client {
	return &Client{
		runner:   r,
		cfg:      cfg.withDefaults(),
		procs:    map[string]cachedProcess{},
		titles:   map[string]cachedTitle{},
		branches: map[string]cachedBranch{},
		flights:  map[string]*branchFlight{},
	}
}

func (c *Client) query(ctx context.Context, v any, args ...string) error {
	out, err := c.runner.Output(ctx, args...)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(out, v); err != nil {
		return fmt.Errorf("rex %s: decode: %w", strings.Join(args, " "), err)
	}
	return nil
}
