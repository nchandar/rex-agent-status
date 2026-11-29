package obs

import (
	"log/slog"
	"testing"
)

// BenchmarkDisabledPath is the hot-path proof: with logging off, a guarded call
// site allocates nothing and costs an atomic load.
func BenchmarkDisabledPath(b *testing.B) {
	Reset()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		if Enabled(LevelDebug) {
			Debug("rex.call", slog.String("kind", "ls"), slog.Int("ms", 3))
		}
	}
}

// BenchmarkRexCall measures the always-on counters plus one debug line.
func BenchmarkRexCall(b *testing.B) {
	InitForTest(discard{}, LevelDebug)
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		RexCall("ls", 3_000_000, nil, 512, 0)
	}
}

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }
