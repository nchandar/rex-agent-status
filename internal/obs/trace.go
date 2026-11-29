package obs

import (
	"time"
)

// RexCall records one rex CLI call: the class, duration, exit class, exit code
// and reply size. Full argv values are never logged.
func RexCall(kind string, d time.Duration, err error, outBytes, code int) {
	Counters.RexCalls.Add(1)
	idx := RexKindIndex(kind)
	rexKindCounts[idx].Add(1)
	RexDur.Observe(d)
	if err != nil {
		Counters.RexErrors.Add(1)
		rexKindErrors[idx].Add(1)
		if Classify(err) == "timeout" {
			Counters.RexTimeouts.Add(1)
		}
		Warn("rex.call", Str("kind", kind), Dur("dur", d), Int("bytes", outBytes),
			Int("code", code), Err("err", err))
		return
	}
	if Enabled(LevelDebug) {
		Debug("rex.call", Str("kind", kind), Dur("dur", d), Int("bytes", outBytes), Int("code", 0))
	}
}

// SnapshotDone records a full snapshot: its shape, duration and outcome.
func SnapshotDone(sessions, blocks, agents int, d time.Duration, err error) {
	Counters.Snapshots.Add(1)
	SnapshotDur.Observe(d)
	if err != nil {
		Counters.SnapshotErr.Add(1)
		Warn("rex.snapshot", Dur("dur", d), Str("err", Classify(err)))
		return
	}
	if Enabled(LevelDebug) {
		Debug("rex.snapshot", Int("sessions", sessions), Int("blocks", blocks),
			Int("agents", agents), Dur("dur", d))
	}
}

// TargetRead records one event-driven block read.
func TargetRead(d time.Duration, ok bool) {
	Counters.TargetReads.Add(1)
	if Enabled(LevelDebug) {
		Debug("rex.block", Dur("dur", d), Bool("hit", ok))
	}
}

// StreamOpen records one event stream connection.
func StreamOpen() {
	if Enabled(LevelDebug) {
		Debug("rex.stream", Str("state", "connected"))
	}
}

// StreamDropped records a stream disconnect and the backoff before the retry.
func StreamDropped(err error, backoff time.Duration) {
	Counters.StreamDrops.Add(1)
	Warn("rex.stream", Str("state", "dropped"), Str("err", Classify(err)), Dur("backoff", backoff))
}

// StreamReconnect records a retry attempt.
func StreamReconnect() { Counters.Reconnects.Add(1) }

// BadLine records one skipped over-long event line.
func BadLine() {
	Counters.BadLines.Add(1)
	if Enabled(LevelDebug) {
		Debug("rex.stream", Str("state", "line_skipped"))
	}
}

// ParseError records one unparsable event line.
func ParseError() {
	Counters.ParseErrors.Add(1)
	if Enabled(LevelDebug) {
		Debug("rex.stream", Str("state", "parse_error"))
	}
}

// IgnoredEvent records a valid JSON line the pane does not act on. That is
// normal (rex sends many record kinds), so it is not an error.
func IgnoredEvent() { Counters.Ignored.Add(1) }

// Event records one delivered event.
func Event(kind string) {
	Counters.Events.Add(1)
	if Enabled(LevelDebug) {
		Debug("rex.event", Str("kind", kind))
	}
}

// HarnessLookup records one provider lookup and the bytes it read.
func HarnessLookup(provider string, hit, approx bool, d time.Duration, bytes int64) {
	Counters.Lookups.Add(1)
	LookupDur.Observe(d)
	if hit {
		Counters.LookupHits.Add(1)
	}
	if Enabled(LevelDebug) {
		Debug("harness.lookup", Str("provider", provider), Bool("hit", hit),
			Bool("approx", approx), Dur("dur", d), Int64("bytes", bytes))
	}
}

// HarnessBytes records JSONL bytes read by the adapters.
func HarnessBytes(n int64) { Counters.HarnessBytes.Add(n) }

// HarnessNameLookup records one session-name lookup. The name itself never
// reaches the log, only the outcome.
func HarnessNameLookup(provider string, hit, approx bool, d time.Duration, bytes int64) {
	Counters.Lookups.Add(1)
	LookupDur.Observe(d)
	if hit {
		Counters.LookupHits.Add(1)
	}
	if Enabled(LevelDebug) {
		Debug("harness.name_lookup", Str("provider", provider), Bool("hit", hit),
			Bool("approx", approx), Dur("dur", d), Int64("bytes", bytes))
	}
}

// FrameBuild records one frame build; over 16 ms is a warning users can feel.
func FrameBuild(d time.Duration, width, height, agents int) {
	Counters.Frames.Add(1)
	FrameDur.Observe(d)
	if d > 16*time.Millisecond {
		Counters.SlowFrames.Add(1)
		Warn("ui.frame", Str("state", "slow"), Dur("dur", d),
			Int("w", width), Int("h", height), Int("agents", agents))
		return
	}
	if Enabled(LevelDebug) {
		Debug("ui.frame", Dur("dur", d), Int("w", width), Int("h", height), Int("agents", agents))
	}
}

// FrameSkipped records a SetData that changed nothing.
func FrameSkipped() { Counters.FrameSkips.Add(1) }

// Publish records one paint.
func Publish() { Counters.PublishCalls.Add(1) }

// PublishCoalesced records an enrichment result folded into a pending paint.
func PublishCoalesced() { Counters.PublishCoalesced.Add(1) }

// CacheHit and CacheMiss record rex client cache behaviour.
func CacheHit()  { Counters.CacheHits.Add(1) }
func CacheMiss() { Counters.CacheMisses.Add(1) }

// ConfigLoaded records the config result; a bad config is a warning. The path
// is redacted at write time so a raw log can be attached to an issue.
func ConfigLoaded(path string, err error) {
	path = HomePath(path)
	if err != nil {
		Counters.ConfigErrors.Add(1)
		Warn("config.load", Str("path", path), Str("err", Classify(err)))
		return
	}
	if Enabled(LevelDebug) {
		Debug("config.load", Str("path", path), Str("state", "ok"))
	}
}

// ThemeLoaded records the theme result; the name is redacted like a path.
func ThemeLoaded(name string, err error) {
	name = HomePath(name)
	if err != nil {
		Counters.ThemeErrors.Add(1)
		Warn("theme.load", Str("name", name), Str("err", Classify(err)))
		return
	}
	if Enabled(LevelDebug) {
		Debug("theme.load", Str("name", name), Str("state", "ok"))
	}
}

// JumpResult records a jump with its typed class.
func JumpResult(class string, d time.Duration, err error) {
	if err != nil {
		Counters.JumpFails.Add(1)
		Warn("jump.result", Str("result", class), Dur("dur", d), Err("err", err))
		return
	}
	if Enabled(LevelDebug) {
		Debug("jump.result", Str("result", class), Dur("dur", d))
	}
}

// PlaceResult records one placement command with its typed class.
func PlaceResult(op, class string, d time.Duration, err error) {
	if err != nil {
		Counters.PlaceFails.Add(1)
		Warn("place.result", Str("op", op), Str("result", class), Dur("dur", d), Err("err", err))
		return
	}
	if Enabled(LevelDebug) {
		Debug("place.result", Str("op", op), Str("result", class), Dur("dur", d))
	}
}
