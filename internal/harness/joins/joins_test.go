package joins

import (
	"testing"
	"time"
)

func TestCacheExpiresAndPrunes(t *testing.T) {
	c := New[string]()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return now }

	start := now.Add(-time.Hour)
	c.Set(1, start, "one", 10*time.Second)
	if got, ok := c.Get(1); !ok || got != "one" {
		t.Fatalf("Get = %q/%v, want one/true", got, ok)
	}
	if got, ok := c.Start(1); !ok || !got.Equal(start) {
		t.Fatalf("Start = %v/%v, want the recorded start", got, ok)
	}

	now = now.Add(9 * time.Second)
	if _, ok := c.Get(1); !ok {
		t.Fatal("entry expired before its TTL")
	}
	now = now.Add(2 * time.Second)
	if _, ok := c.Get(1); ok {
		t.Fatal("entry survived its TTL")
	}
}

func TestCacheEvictsAndReplacesOnPidReuse(t *testing.T) {
	c := New[string]()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c.now = func() time.Time { return now }

	oldStart := now.Add(-time.Hour)
	newStart := now
	c.Set(1, oldStart, "old", time.Minute)
	c.Set(1, newStart, "new", time.Minute)
	if got, ok := c.Get(1); !ok || got != "new" {
		t.Fatalf("Get = %q/%v, want the reused pid refetched", got, ok)
	}
	c.Evict(1)
	if _, ok := c.Get(1); ok {
		t.Fatal("Evict left the entry behind")
	}
}
