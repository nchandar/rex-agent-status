package model

import (
	"fmt"
	"strings"
	"testing"
)

// BenchmarkSanitize covers the three untrusted-text shapes: clean ASCII, a
// title with an escape sequence, and a long transcript-like string.
func BenchmarkSanitize(b *testing.B) {
	cases := map[string]string{
		"clean-short": "build slice 1",
		"escapes":     "\x1b[31mfailed\x1b[0m \x1b]0;title\x07 retry in 4m",
		"long-4k":     strings.Repeat("Editing bin/spawn: write run/<id>.meta ", 100),
	}
	for name, s := range cases {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				_ = Sanitize(s)
			}
		})
	}
}

// BenchmarkSortedFilter is the per-publish list prep at 500 agents.
func BenchmarkSortedFilter(b *testing.B) {
	in := make([]Agent, 500)
	for i := range in {
		in[i] = Agent{ID: fmt.Sprint(i), SessionID: fmt.Sprint(i % 7), State: State(i % 6)}
	}
	b.ReportAllocs()
	for range b.N {
		_ = Sorted(Filter(in, ScopeAll, ""))
	}
}
