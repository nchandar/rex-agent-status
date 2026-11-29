package rex_test

import (
	"context"
	"fmt"
	"io"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nchandar/rex-agent-status/internal/rex"
)

// latencyRunner serves a synthetic Rex world and sleeps per call to mimic the
// cost of spawning the rex CLI.
type latencyRunner struct {
	out      map[string]string
	latency  time.Duration
	calls    atomic.Int64
	inflight atomic.Int64
	peak     atomic.Int64
}

func (r *latencyRunner) Output(_ context.Context, args ...string) ([]byte, error) {
	r.calls.Add(1)
	n := r.inflight.Add(1)
	defer r.inflight.Add(-1)
	for {
		p := r.peak.Load()
		if n <= p || r.peak.CompareAndSwap(p, n) {
			break
		}
	}
	time.Sleep(r.latency)
	if s, ok := r.out[strings.Join(args, " ")]; ok {
		return []byte(s), nil
	}
	return []byte("{}"), nil
}

func (r *latencyRunner) Stream(context.Context, ...string) (io.ReadCloser, error) {
	return nil, io.EOF
}

// world builds sessions x blocksPer blocks, every block a working claude.
func world(sessions, blocksPer int, latency time.Duration) (*latencyRunner, []string) {
	r := &latencyRunner{out: map[string]string{}, latency: latency}
	var ls, sess []string
	var blocks []string
	for s := 0; s < sessions; s++ {
		sid := fmt.Sprintf("session:%04d", s)
		sess = append(sess, sid)
		ls = append(ls, fmt.Sprintf(`{"session_id":%q,"label":"s%d"}`, sid, s))
		var bl, wl []string
		for b := 0; b < blocksPer; b++ {
			bid := fmt.Sprintf("block:%04d-%04d", s, b)
			blocks = append(blocks, bid)
			bl = append(bl, fmt.Sprintf(`{"block_id":%q,"window_id":"w"}`, bid))
			wl = append(wl, fmt.Sprintf(`{"window_id":"w%d","label":"tab %d","layers":[{"blocks":[{"block_id":%q}]}]}`, b, b, bid))
			r.out[fmt.Sprintf("block call -s %s --block %s program_status --timeout 3s", sid, bid)] = fmt.Sprintf(`{"records":[{"state":"working","app":"claude-code","updated_at":"2026-11-28T22:00:44-08:00","owner":{"pid":%d,"name":"claude"}}]}`, 1000+s*100+b)
			r.out[fmt.Sprintf("block call -s %s --block %s process --timeout 3s", sid, bid)] = `{"foreground":{"pid":1,"name":"claude","cwd":"/tmp"}}`
		}
		r.out["block ls -s "+sid+" --json"] = `{"blocks":[` + strings.Join(bl, ",") + `]}`
		r.out["window ls -s "+sid+" --json"] = `{"windows":[` + strings.Join(wl, ",") + `]}`
	}
	r.out["ls --json"] = `{"sessions":[` + strings.Join(ls, ",") + `]}`
	_ = sess
	return r, blocks
}

func noGit(context.Context, string, ...string) ([]byte, error) { return []byte("main\n"), nil }

// BenchmarkSnapshot is a full snapshot of 20 sessions and 100 blocks with a
// 30 ms rex call. It reports rex calls per snapshot and wall time.
func BenchmarkSnapshot(b *testing.B) {
	for _, lat := range []time.Duration{0, 30 * time.Millisecond} {
		b.Run(fmt.Sprintf("s20-b100-lat%s", lat), func(b *testing.B) {
			r, _ := world(20, 5, lat)
			var calls int64
			b.ReportAllocs()
			for range b.N {
				// A fresh client each time so the process cache is cold, like a first frame.
				c := rex.New(r, rex.Config{Git: noGit})
				before := r.calls.Load()
				if _, err := c.Snapshot(context.Background()); err != nil {
					b.Fatal(err)
				}
				calls = r.calls.Load() - before
			}
			b.ReportMetric(float64(calls), "rexcalls/op")
		})
	}
}

// BenchmarkSnapshotWarm repeats a snapshot on one client: process cache warm.
func BenchmarkSnapshotWarm(b *testing.B) {
	r, _ := world(20, 5, 30*time.Millisecond)
	c := rex.New(r, rex.Config{Git: noGit})
	if _, err := c.Snapshot(context.Background()); err != nil {
		b.Fatal(err)
	}
	var calls int64
	b.ReportAllocs()
	for range b.N {
		before := r.calls.Load()
		if _, err := c.Snapshot(context.Background()); err != nil {
			b.Fatal(err)
		}
		calls = r.calls.Load() - before
	}
	b.ReportMetric(float64(calls), "rexcalls/op")
	b.ReportMetric(float64(r.peak.Load()), "peak-inflight")
}

// BenchmarkBlockRead is the targeted path after one event.
func BenchmarkBlockRead(b *testing.B) {
	r, blocks := world(20, 5, 30*time.Millisecond)
	c := rex.New(r, rex.Config{Git: noGit})
	var calls int64
	b.ReportAllocs()
	for i := range b.N {
		before := r.calls.Load()
		blk := blocks[i%len(blocks)]
		sid := "session:" + strings.TrimPrefix(blk, "block:")[:4]
		c.Block(context.Background(), sid, "s", "t", blk)
		calls = r.calls.Load() - before
	}
	b.ReportMetric(float64(calls), "rexcalls/op")
}

// BenchmarkParseEvents is JSONL decode throughput for the event stream.
func BenchmarkParseEvents(b *testing.B) {
	line := `{"type":"session_event","payload":{"session_id":"session:01a2243c-75bd-7a21-b26d-cdc21bbd0103","event":{"type":"block_event","payload":{"block_id":"block:01a2247b-1c74-7334-8fe8-73b64e5a7a98","creator_name":"com.superlogical.terminal","name":"program_status_changed","payload":{"id":"","record":{"state":"working","app":"claude-code","updated_at":"2026-11-28T22:00:44-08:00","owner":{"pid":30289,"name":"claude"}},"reason":"report"}}}}}` + "\n"
	const n = 5000
	stream := strings.Repeat(line, n)
	runner := &streamRunner{data: stream}
	b.ReportAllocs()
	for range b.N {
		ctx, cancel := context.WithCancel(context.Background())
		c := rex.New(runner, rex.Config{PollEvery: time.Hour, MinBackoff: time.Hour})
		ch := c.Watch(ctx)
		got := 0
		for ev := range ch {
			if ev.Type == rex.EventProgramStatusChanged {
				got++
			}
			if got == n {
				cancel()
			}
		}
		cancel()
	}
	b.ReportMetric(float64(n), "events/op")
}

type streamRunner struct{ data string }

func (s *streamRunner) Output(context.Context, ...string) ([]byte, error) { return []byte("{}"), nil }

func (s *streamRunner) Stream(context.Context, ...string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader(s.data)), nil
}
