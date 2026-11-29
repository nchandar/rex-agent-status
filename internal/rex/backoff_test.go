package rex

import (
	"testing"
	"time"
)

func TestNextBackoffDoublesAndCaps(t *testing.T) {
	min, max := 10*time.Millisecond, 50*time.Millisecond
	cases := []struct {
		cur  time.Duration
		want time.Duration
	}{
		{0, min},
		{5 * time.Millisecond, min},
		{10 * time.Millisecond, 20 * time.Millisecond},
		{20 * time.Millisecond, 40 * time.Millisecond},
		{40 * time.Millisecond, max},
		{max, max},
	}
	for _, tc := range cases {
		if got := nextBackoff(tc.cur, min, max); got != tc.want {
			t.Fatalf("nextBackoff(%v) = %v, want %v", tc.cur, got, tc.want)
		}
	}
}
