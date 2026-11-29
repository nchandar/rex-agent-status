package obs

import (
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

// Metrics are the in-process counters. They are always on: an atomic add is
// cheaper than deciding whether to count.
type Metrics struct {
	RexCalls    atomic.Int64
	RexErrors   atomic.Int64
	RexTimeouts atomic.Int64

	Snapshots   atomic.Int64
	SnapshotErr atomic.Int64
	TargetReads atomic.Int64

	Events      atomic.Int64
	BadLines    atomic.Int64
	ParseErrors atomic.Int64
	Ignored     atomic.Int64
	StreamDrops atomic.Int64
	Reconnects  atomic.Int64

	Lookups      atomic.Int64
	LookupHits   atomic.Int64
	HarnessBytes atomic.Int64

	Frames     atomic.Int64
	SlowFrames atomic.Int64
	FrameSkips atomic.Int64

	PublishCalls     atomic.Int64
	PublishCoalesced atomic.Int64

	CacheHits   atomic.Int64
	CacheMisses atomic.Int64

	Panics atomic.Int64

	ConfigErrors atomic.Int64
	ThemeErrors  atomic.Int64

	JumpFails  atomic.Int64
	PlaceFails atomic.Int64
}

// Counters is the process-wide metric set.
var Counters Metrics

// rexKindNames are the low-cardinality rex call classes.
var rexKindNames = [...]string{
	"ls", "block.ls", "window.ls", "program_status", "process", "focus", "place", "other",
}

var (
	rexKindCounts [len(rexKindNames)]atomic.Int64
	rexKindErrors [len(rexKindNames)]atomic.Int64
)

// RexKindIndex maps a call class to its counter slot. Unknown classes fold
// into "other" so a new subcommand cannot grow the label set.
func RexKindIndex(kind string) int {
	for i, name := range rexKindNames {
		if name == kind {
			return i
		}
	}
	return len(rexKindNames) - 1
}

// Histogram is a small fixed-bucket duration histogram. Buckets are upper
// bounds in milliseconds; the last bucket catches everything slower.
type Histogram struct {
	buckets [len(histEdges)]atomic.Int64
	count   atomic.Int64
	sumNs   atomic.Int64
	maxNs   atomic.Int64
}

var histEdges = [...]int64{1, 2, 5, 10, 25, 50, 100, 250, 500, 1000, 2500, 5000}

// Observe adds one duration.
func (h *Histogram) Observe(d time.Duration) {
	if d < 0 {
		d = 0
	}
	ms := d.Milliseconds()
	idx := len(histEdges) - 1
	for i, edge := range histEdges {
		if ms <= edge {
			idx = i
			break
		}
	}
	h.buckets[idx].Add(1)
	h.count.Add(1)
	h.sumNs.Add(d.Nanoseconds())
	for {
		cur := h.maxNs.Load()
		if d.Nanoseconds() <= cur || h.maxNs.CompareAndSwap(cur, d.Nanoseconds()) {
			break
		}
	}
}

// Count is the number of observations.
func (h *Histogram) Count() int64 { return h.count.Load() }

// HistSnapshot is a read-only view of one histogram.
type HistSnapshot struct {
	Count    int64
	Sum      time.Duration
	Max      time.Duration
	P50, P95 time.Duration
}

// Snapshot reads the histogram; percentiles are bucket upper bounds.
func (h *Histogram) Snapshot() HistSnapshot {
	n := h.count.Load()
	s := HistSnapshot{Count: n, Sum: time.Duration(h.sumNs.Load()), Max: time.Duration(h.maxNs.Load())}
	if n == 0 {
		return s
	}
	var counts [len(histEdges)]int64
	for i := range counts {
		counts[i] = h.buckets[i].Load()
	}
	pct := func(q float64) time.Duration {
		want := int64(float64(n) * q)
		if want < 1 {
			want = 1
		}
		var seen int64
		for i, c := range counts {
			seen += c
			if seen >= want {
				return time.Duration(histEdges[i]) * time.Millisecond
			}
		}
		return s.Max
	}
	s.P50, s.P95 = pct(0.5), pct(0.95)
	return s
}

// Duration histograms for the paths users feel.
var (
	RexDur      Histogram
	SnapshotDur Histogram
	FrameDur    Histogram
	LookupDur   Histogram
)

// RuntimeStats is a sampled view of the process.
type RuntimeStats struct {
	Goroutines int
	HeapBytes  uint64
}

var (
	runtimeMu   sync.Mutex
	lastRuntime time.Time
	lastStats   RuntimeStats
)

// SampleRuntime reports goroutines and heap, refreshed at most every 2s so a
// visible panel cannot turn a cheap read into a stop-the-world on every frame.
func SampleRuntime() RuntimeStats {
	runtimeMu.Lock()
	defer runtimeMu.Unlock()
	if time.Since(lastRuntime) < 2*time.Second && lastRuntime != (time.Time{}) {
		return lastStats
	}
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	lastStats = RuntimeStats{Goroutines: runtime.NumGoroutine(), HeapBytes: ms.HeapAlloc}
	lastRuntime = time.Now()
	return lastStats
}
