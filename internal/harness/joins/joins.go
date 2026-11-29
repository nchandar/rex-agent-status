// Package joins caches per-pid process lookups so adapters do not run ps and
// lsof on every poll.
package joins

import (
	"sync"
	"time"
)

type entry[V any] struct {
	start   time.Time
	value   V
	expires time.Time
}

// Cache maps a pid to a joined value with a fixed per-entry TTL. The process
// start time is kept so a caller can tell a reused pid apart after a refresh.
type Cache[V any] struct {
	mu      sync.Mutex
	now     func() time.Time
	entries map[int]entry[V]
}

// New returns an empty cache.
func New[V any]() *Cache[V] {
	return &Cache[V]{now: time.Now, entries: make(map[int]entry[V])}
}

// Get returns a fresh value for pid. Expired entries are dropped.
func (c *Cache[V]) Get(pid int) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[pid]
	if !ok {
		var zero V
		return zero, false
	}
	if !e.expires.After(c.now()) {
		delete(c.entries, pid)
		var zero V
		return zero, false
	}
	return e.value, true
}

// Set records value for pid and sweeps entries whose TTL has passed.
func (c *Cache[V]) Set(pid int, start time.Time, value V, ttl time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	for id, e := range c.entries {
		if !e.expires.After(now) {
			delete(c.entries, id)
		}
	}
	c.entries[pid] = entry[V]{start: start, value: value, expires: now.Add(ttl)}
}

// Start returns the process start stored with a fresh pid entry.
func (c *Cache[V]) Start(pid int) (time.Time, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[pid]
	if !ok || !e.expires.After(c.now()) {
		return time.Time{}, false
	}
	return e.start, true
}

// Evict drops one pid, for example when the app sees the process disappear.
func (c *Cache[V]) Evict(pid int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, pid)
}

// Prune drops expired entries so pids that disappeared do not accumulate.
func (c *Cache[V]) Prune() {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	for id, e := range c.entries {
		if !e.expires.After(now) {
			delete(c.entries, id)
		}
	}
}
