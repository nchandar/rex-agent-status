package app

import (
	"fmt"
	"io"
	"os"
	"runtime"
	"strconv"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nchandar/rex-agent-status/internal/harness"
	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/rex"
	"github.com/nchandar/rex-agent-status/internal/theme"
)

func benchApp(n int, src *fakeSource) *Model {
	m := New(Config{Source: src, Session: "session:a", Scope: model.ScopeAll, Palette: theme.Mocha})
	agents := make([]model.Agent, n)
	for i := range agents {
		agents[i] = model.Agent{ID: fmt.Sprintf("block:%d", i), PID: 100 + i, SessionID: "session:a", Session: "a", Tab: fmt.Sprintf("tab %d", i), Harness: "claude", State: model.Working, Turns: model.NA, CtxPct: model.NA, TokensIn: model.NA, TokensOut: model.NA, Cache: model.NA}
	}
	src.agents = agents
	src.blockResult = map[string]model.Agent{}
	for _, a := range agents {
		src.blockResult[a.ID] = a
	}
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = next.(*Model)
	next, _ = m.Update(snapshotMsg{Agents: agents})
	return next.(*Model)
}

// BenchmarkEventBurst feeds 5000 status events for 12 known blocks to the
// model and then fires the one debounce tick. It reports debounce timers armed
// and source reads issued: both should be tiny for coalescing to hold.
func BenchmarkEventBurst(b *testing.B) {
	const events = 5000
	b.ReportAllocs()
	var armed, reads float64
	for range b.N {
		src := &fakeSource{}
		m := benchApp(12, src)
		armedN := 0
		for i := range events {
			ev := rex.Event{Type: rex.EventProgramStatusChanged, SessionID: "session:a", BlockID: fmt.Sprintf("block:%d", i%12)}
			was := m.debounceArmed
			next, _ := m.Update(rexEventMsg{Event: ev})
			m = next.(*Model)
			if !was && m.debounceArmed {
				armedN++
			}
		}
		_, cmd := m.Update(refreshTickMsg{})
		if cmd != nil {
			if msg := cmd(); msg != nil {
				m.Update(msg)
			}
		}
		armed, reads = float64(armedN), float64(src.blockCalls+src.snap)
	}
	b.ReportMetric(float64(events), "events/op")
	b.ReportMetric(armed, "timers/op")
	b.ReportMetric(reads, "reads/op")
}

// BenchmarkEventUpdate is the per-event cost of Update alone.
func BenchmarkEventUpdate(b *testing.B) {
	src := &fakeSource{}
	m := benchApp(12, src)
	ev := rex.Event{Type: rex.EventProgramStatusChanged, SessionID: "session:a", BlockID: "block:3"}
	b.ReportAllocs()
	for range b.N {
		next, _ := m.Update(rexEventMsg{Event: ev})
		m = next.(*Model)
	}
}

// BenchmarkPublish is one applied refresh (receiveBlocks -> publish -> render).
func BenchmarkPublish(b *testing.B) {
	for _, n := range []int{6, 100, 500} {
		b.Run(fmt.Sprintf("n%d", n), func(b *testing.B) {
			src := &fakeSource{}
			m := benchApp(n, src)
			b.ReportAllocs()
			for range b.N {
				m.publish()
			}
		})
	}
}

// BenchmarkSnapshotIngest is applying a full snapshot of n agents.
func BenchmarkSnapshotIngest(b *testing.B) {
	for _, n := range []int{6, 100, 500} {
		b.Run(fmt.Sprintf("n%d", n), func(b *testing.B) {
			src := &fakeSource{}
			m := benchApp(n, src)
			agents := src.agents
			b.ReportAllocs()
			for range b.N {
				next, _ := m.Update(snapshotMsg{Agents: agents})
				m = next.(*Model)
			}
		})
	}
}

// TestPerfSoak runs the real Bubble Tea loop over a fake Rex source that flips
// two agents every PERF_FLIP_MS (default 1000) for PERF_SOAK_SECONDS and
// prints goroutines and heap every PERF_SAMPLE_SECONDS. It is skipped unless
// PERF_SOAK_SECONDS is set, so it never runs in make check.
func TestPerfSoak(t *testing.T) {
	secs, _ := strconv.Atoi(os.Getenv("PERF_SOAK_SECONDS"))
	if secs <= 0 {
		t.Skip("set PERF_SOAK_SECONDS to run the soak")
	}
	flip := time.Second
	if ms, _ := strconv.Atoi(os.Getenv("PERF_FLIP_MS")); ms > 0 {
		flip = time.Duration(ms) * time.Millisecond
	}
	sample := 5 * time.Second
	if s, _ := strconv.Atoi(os.Getenv("PERF_SAMPLE_SECONDS")); s > 0 {
		sample = time.Duration(s) * time.Second
	}

	events := make(chan rex.Event, 16)
	src := &fakeSource{events: events}
	mk := func(i int, st model.State) model.Agent {
		return model.Agent{ID: fmt.Sprintf("block:%d", i), PID: 0, SessionID: "session:a", Session: "a", Tab: fmt.Sprintf("tab %d", i), Harness: "pi", State: st, Turns: model.NA, CtxPct: model.NA, TokensIn: model.NA, TokensOut: model.NA, Cache: model.NA}
	}
	set := func(st model.State) {
		src.mu.Lock()
		defer src.mu.Unlock()
		src.agents = []model.Agent{mk(0, st), mk(1, st)}
		src.blockResult = map[string]model.Agent{"block:0": mk(0, st), "block:1": mk(1, st)}
	}
	set(model.Idle)

	m := New(Config{Source: src, Session: "session:a", Scope: model.ScopeAll, Palette: theme.Mocha})
	pr, pw := io.Pipe()
	defer pw.Close()
	p := tea.NewProgram(m, tea.WithInput(pr), tea.WithOutput(io.Discard), tea.WithWindowSize(100, 30))
	done := make(chan struct{})
	go func() { _, _ = p.Run(); close(done) }()

	stop := make(chan struct{})
	go func() {
		states := []model.State{model.Working, model.Idle, model.Done, model.Blocked}
		tk := time.NewTicker(flip)
		defer tk.Stop()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			case <-tk.C:
				set(states[i%len(states)])
				for b := 0; b < 2; b++ {
					select {
					case events <- rex.Event{Type: rex.EventProgramStatusChanged, SessionID: "session:a", BlockID: fmt.Sprintf("block:%d", b)}:
					default:
					}
				}
			}
		}
	}()

	var first runtime.MemStats
	deadline := time.Now().Add(time.Duration(secs) * time.Second)
	fmt.Printf("soak flip=%s duration=%ds\n t_s goroutines heap_kb sys_kb\n", flip, secs)
	start := time.Now()
	for time.Now().Before(deadline) {
		time.Sleep(sample)
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		if first.HeapAlloc == 0 {
			first = ms
		}
		fmt.Printf("%4d %4d %8d %8d\n", int(time.Since(start).Seconds()), runtime.NumGoroutine(), ms.HeapAlloc/1024, ms.Sys/1024)
	}
	close(stop)
	p.Quit()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Error("program did not stop within 5s of Quit")
	}
	m.Stop()
	src.mu.Lock()
	fmt.Printf("soak done: snapshots=%d block_reads=%d\n", src.snap, src.blockCalls)
	src.mu.Unlock()
}

// BenchmarkSnapshotThenEnrich is one snapshot of n working agents followed by
// one usage result per agent and the coalesced paint, as the real loop
// delivers them. It reports how many UI renders that costs through ui.Model,
// via total wall time per op.
func BenchmarkSnapshotThenEnrich(b *testing.B) {
	for _, n := range []int{6, 12, 100} {
		b.Run(fmt.Sprintf("n%d", n), func(b *testing.B) {
			src := &fakeSource{}
			m := benchApp(n, src)
			agents := src.agents
			b.ReportAllocs()
			for range b.N {
				next, _ := m.Update(snapshotMsg{Agents: agents})
				m = next.(*Model)
				for _, a := range agents {
					key := cacheKey{id: a.ID, pid: a.PID}
					m.inflight[key] = true
					next, _ = m.Update(enrichMsg{Key: key, Info: harness.Info{Model: "m", Turns: 3, CtxPct: 10}, OK: true})
					m = next.(*Model)
				}
				next, _ = m.Update(usageTickMsg{})
				m = next.(*Model)
			}
		})
	}
}
