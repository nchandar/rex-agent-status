package obs

import (
	"fmt"
	"time"
)

// Panel renders the debug overlay content. The UI adds its own size and layout
// line and clips every line to the pane width. This is only called while the
// panel is visible, so the closed pane pays nothing.
func Panel() []string {
	b := BuildInfo()
	rt := SampleRuntime()
	rex := RexDur.Snapshot()
	frame := FrameDur.Snapshot()
	lookups := LookupDur.Snapshot()

	commit := b.Commit
	if commit == "" {
		commit = "unknown"
	}
	out := []string{
		fmt.Sprintf("%s (%s) built %s", b.Version, commit, dateOrUnknown(b.Date)),
		RuntimeLine(),
		fmt.Sprintf("rex %d calls, %d errors, %d timeouts; snapshots %d, reads %d",
			Counters.RexCalls.Load(), Counters.RexErrors.Load(), Counters.RexTimeouts.Load(),
			Counters.Snapshots.Load(), Counters.TargetReads.Load()),
		fmt.Sprintf("rex p50 %s p95 %s max %s", ms(rex.P50), ms(rex.P95), ms(rex.Max)),
		fmt.Sprintf("events %d, drops %d, reconnects %d",
			Counters.Events.Load(), Counters.StreamDrops.Load(), Counters.Reconnects.Load()),
		fmt.Sprintf("lines skipped: bad %d, parse %d, ignored %d",
			Counters.BadLines.Load(), Counters.ParseErrors.Load(), Counters.Ignored.Load()),
		fmt.Sprintf("lookups %d hit %d, %d bytes, avg %s",
			Counters.Lookups.Load(), Counters.LookupHits.Load(), Counters.HarnessBytes.Load(),
			avg(lookups)),
		fmt.Sprintf("frames %d slow %d skipped %d, p50 %s max %s",
			Counters.Frames.Load(), Counters.SlowFrames.Load(), Counters.FrameSkips.Load(),
			ms(frame.P50), ms(frame.Max)),
		fmt.Sprintf("publish %d coalesced %d, cache hit %d miss %d",
			Counters.PublishCalls.Load(), Counters.PublishCoalesced.Load(),
			Counters.CacheHits.Load(), Counters.CacheMisses.Load()),
		fmt.Sprintf("panics %d, config errs %d, theme errs %d, jump fails %d, place fails %d",
			Counters.Panics.Load(), Counters.ConfigErrors.Load(), Counters.ThemeErrors.Load(),
			Counters.JumpFails.Load(), Counters.PlaceFails.Load()),
		fmt.Sprintf("goroutines %d, heap %.1f MB", rt.Goroutines, float64(rt.HeapBytes)/(1<<20)),
		"log " + HomePath(Path()),
	}
	if recent := Recent(10); len(recent) > 0 {
		out = append(out, "recent warnings and errors:")
		for _, line := range recent {
			out = append(out, "  "+clip(line, 200))
		}
	} else {
		out = append(out, "no warnings or errors logged")
	}
	return out
}

func dateOrUnknown(s string) string {
	if s == "" {
		return "unknown"
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC().Format("2006-01-02")
	}
	return s
}

func ms(d time.Duration) string {
	if d <= 0 {
		return "0ms"
	}
	if d < time.Millisecond {
		return d.Round(time.Microsecond).String()
	}
	return d.Round(time.Millisecond).String()
}

func avg(h HistSnapshot) string {
	if h.Count == 0 {
		return "0ms"
	}
	return ms(h.Sum / time.Duration(h.Count))
}
