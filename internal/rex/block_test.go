package rex_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/rex"
)

func TestBlockReadsOnlyThatBlock(t *testing.T) {
	f := newFake()
	f.out["block call -s s1 --block b1 program_status --timeout 3s"] = `{"records":[{"id":"","state":"blocked","app":"codex","owner":{"pid":7}}]}`
	c := rex.New(f, rex.Config{Now: func() time.Time { return time.Unix(1000, 0) }})
	a, ok := c.Block(context.Background(), "s1", "S", "Tab", "b1")
	if !ok {
		t.Fatal("Block returned no agent")
	}
	if a.ID != "b1" || a.SessionID != "s1" || a.Session != "S" || a.Tab != "Tab" || a.State != model.Blocked || a.PID != 7 {
		t.Fatalf("agent = %+v", a)
	}
	f.mu.Lock()
	calls := f.outputs
	f.mu.Unlock()
	// One program_status read, one title read and one process read for the cwd.
	if calls != 3 {
		t.Fatalf("Block made %d rex calls, want 3", calls)
	}
	if !strings.Contains(strings.Join(f.calls, "\n"), "--block b1") {
		t.Fatalf("Block read another block: %v", f.calls)
	}
}

func TestBlockNeedsSessionAndBlock(t *testing.T) {
	f := newFake()
	c := rex.New(f, rex.Config{})
	for _, tc := range [][2]string{{"", "b1"}, {"s1", ""}} {
		if _, ok := c.Block(context.Background(), tc[0], "S", "Tab", tc[1]); ok {
			t.Fatalf("Block(%q, %q) reported an agent", tc[0], tc[1])
		}
	}
	f.mu.Lock()
	calls := f.outputs
	f.mu.Unlock()
	if calls != 0 {
		t.Fatalf("Block with missing ids made %d rex calls", calls)
	}
}
