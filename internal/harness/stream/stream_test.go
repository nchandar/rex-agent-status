package stream_test

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nchandar/rex-agent-status/internal/harness/stream"
)

var limits = stream.Limits{Budget: 50 * time.Millisecond, MaxScan: 512 << 20, MaxLine: 8 << 20}

func open(t *testing.T, path string) (*os.File, os.FileInfo) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		t.Fatal(err)
	}
	return f, fi
}

// scan reads the file through st, resuming across calls until it is done.
func scan(t *testing.T, st *stream.State, path string, lim stream.Limits, apply func([]byte)) bool {
	t.Helper()
	resetAny := false
	for i := 0; i < 100000; i++ {
		f, fi := open(t, path)
		reset, err := st.Prepare(f, fi)
		if err != nil {
			f.Close()
			t.Fatal(err)
		}
		resetAny = resetAny || reset
		if st.Done() {
			f.Close()
			break
		}
		if err := st.Read(f, fi, lim, apply); err != nil {
			f.Close()
			t.Fatal(err)
		}
		f.Close()
	}
	if !st.Done() {
		t.Fatalf("scan did not finish: complete=%v capped=%v offset=%d", st.Complete(), st.Capped(), st.Offset())
	}
	return resetAny
}

func appendLines(t *testing.T, path string, from, to int) {
	t.Helper()
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var b strings.Builder
	for i := from; i < to; i++ {
		fmt.Fprintf(&b, "{\"n\":%d}\n", i)
	}
	if _, err := f.WriteString(b.String()); err != nil {
		t.Fatal(err)
	}
}

func count(n *int) func([]byte) { return func([]byte) { *n++ } }

// A fresh full scan and a scan built from random appends must agree.
func TestIncrementalEqualsFullScan(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for round := 0; round < 20; round++ {
		path := filepath.Join(t.TempDir(), "t.jsonl")
		var st stream.State
		total := 0
		cursor := 0
		for step := 0; step < 30; step++ {
			n := rng.Intn(40)
			appendLines(t, path, cursor, cursor+n)
			cursor += n
			if reset := scan(t, &st, path, limits, count(&total)); reset && step > 0 {
				t.Fatalf("round %d step %d: append-only scan reset", round, step)
			}
			if total != cursor {
				t.Fatalf("round %d step %d: counted %d, want %d", round, step, total, cursor)
			}
		}
	}
}

func TestAppendOnlyKeepsState(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.jsonl")
	appendLines(t, path, 0, 10)
	var st stream.State
	var n int
	scan(t, &st, path, limits, count(&n))
	offset := st.Offset()
	appendLines(t, path, 10, 20)
	f, fi := open(t, path)
	defer f.Close()
	reset, err := st.Prepare(f, fi)
	if err != nil || reset {
		t.Fatalf("Prepare reset=%v err=%v on an append", reset, err)
	}
	if err := st.Read(f, fi, limits, count(&n)); err != nil {
		t.Fatal(err)
	}
	if n != 20 {
		t.Fatalf("counted %d after append, want 20", n)
	}
	if st.Offset() <= offset {
		t.Fatalf("offset did not advance: %d", st.Offset())
	}
}

func TestTruncationAndRewriteRescan(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.jsonl")
	appendLines(t, path, 0, 10)
	var st stream.State
	var n int
	scan(t, &st, path, limits, count(&n))

	// Truncate: the file is shorter than the saved offset.
	if err := os.WriteFile(path, []byte("{\"n\":1}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, fi := open(t, path)
	reset, err := st.Prepare(f, fi)
	f.Close()
	if err != nil || !reset {
		t.Fatalf("truncation reset=%v err=%v, want a rescan", reset, err)
	}
	n = 0
	if reset := scan(t, &st, path, limits, count(&n)); reset {
		t.Fatal("second Prepare reset after the first rescan")
	}
	if n != 1 {
		t.Fatalf("counted %d after truncation, want 1", n)
	}

	// Rewrite to the same length with a different head.
	if err := os.WriteFile(path, []byte("{\"n\":9}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, fi = open(t, path)
	reset, err = st.Prepare(f, fi)
	f.Close()
	if err != nil || !reset {
		t.Fatalf("rewrite reset=%v err=%v, want a rescan", reset, err)
	}
	n = 0
	scan(t, &st, path, limits, count(&n))
	if n != 1 {
		t.Fatalf("counted %d after rewrite, want 1", n)
	}
}

func TestSeenKeepsDuplicatesOutAndStaysBounded(t *testing.T) {
	var st stream.State
	if st.Seen("a") {
		t.Fatal("first Seen reported a duplicate")
	}
	if !st.Seen("a") {
		t.Fatal("second Seen missed the duplicate")
	}
	if st.Seen("") {
		t.Fatal("an empty id must never be deduped")
	}
	for i := 0; i < stream.DefaultMaxSeen+10; i++ {
		st.Seen(fmt.Sprint(i))
	}
	if got := st.SeenIDCount(); got > stream.DefaultMaxSeen {
		t.Fatalf("seen ids = %d, want at most %d", got, stream.DefaultMaxSeen)
	}
}

// A file far over the old 256 KB tail still ends exact when read in budgeted
// slices.
func TestFortyMegabyteScanResumesAndEndsExact(t *testing.T) {
	path := filepath.Join(t.TempDir(), "big.jsonl")
	line := `{"n":1,"pad":"` + strings.Repeat("x", 1000) + `"}` + "\n"
	const size = 40 << 20
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	for written := 0; written < size; written += len(line) {
		if _, err := f.WriteString(line); err != nil {
			t.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	var st stream.State
	var n int
	reads := 0
	small := stream.Limits{Budget: 500 * time.Microsecond, MaxScan: 512 << 20, MaxLine: 8 << 20}
	for !st.Done() {
		f, fi := open(t, path)
		reset, err := st.Prepare(f, fi)
		if err != nil || (reset && reads > 0) {
			f.Close()
			t.Fatalf("Prepare reset=%v err=%v", reset, err)
		}
		start := time.Now()
		if err := st.Read(f, fi, small, count(&n)); err != nil {
			f.Close()
			t.Fatal(err)
		}
		f.Close()
		if d := time.Since(start); d > 250*time.Millisecond {
			t.Fatalf("one budgeted read took %v", d)
		}
		reads++
	}
	want := (size + len(line) - 1) / len(line)
	if n != want {
		t.Fatalf("counted %d lines, want %d", n, want)
	}
	if reads < 2 {
		t.Fatalf("reads = %d, want the scan split across resumes", reads)
	}
}

// A 600 MiB virtual file must stop at the cap, without reading past it.
func TestCapFreezesWithoutReadingPastIt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "huge.jsonl")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("{\"n\":1}\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Truncate(600 << 20); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	var st stream.State
	var n int
	cap := int64(1 << 20)
	scan(t, &st, path, stream.Limits{Budget: 50 * time.Millisecond, MaxScan: cap, MaxLine: 8 << 20}, count(&n))
	if !st.Capped() || st.Complete() {
		t.Fatalf("capped=%v complete=%v, want a frozen capped scan", st.Capped(), st.Complete())
	}
	if st.Scanned() > cap {
		t.Fatalf("scanned %d bytes, want at most %d", st.Scanned(), cap)
	}
}

func TestHostileLinesAreSkippedNotBuffered(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hostile.jsonl")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	// One 10 MiB line over the cap, then a valid line.
	if _, err := f.WriteString(strings.Repeat("a", 10<<20) + "\n{\"n\":1}\n"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	var st stream.State
	got := 0
	scan(t, &st, path, limits, func([]byte) { got++ })
	if got != 1 {
		t.Fatalf("apply called %d times, want only the valid line", got)
	}
	if st.Skipped() != 1 {
		t.Fatalf("skipped = %d, want 1", st.Skipped())
	}
}

func TestInvalidUTF8AndESCReachTheCallerWithoutPanic(t *testing.T) {
	path := filepath.Join(t.TempDir(), "hostile.jsonl")
	if err := os.WriteFile(path, []byte("{\"n\":\"\xff\x1b[31mred\"}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var st stream.State
	saw := 0
	scan(t, &st, path, limits, func(line []byte) {
		saw++
		if len(line) == 0 {
			t.Fatal("empty line reached the caller")
		}
	})
	if saw != 1 {
		t.Fatalf("apply called %d times, want 1", saw)
	}
}

func BenchmarkFullScan33MB(b *testing.B) {
	path := filepath.Join(b.TempDir(), "33.jsonl")
	line := `{"type":"assistant","message":{"id":"m","usage":{"input_tokens":1,"output_tokens":1}}}` + "\n"
	f, err := os.Create(path)
	if err != nil {
		b.Fatal(err)
	}
	for written := 0; written < 33<<20; written += len(line) {
		if _, err := f.WriteString(line); err != nil {
			b.Fatal(err)
		}
	}
	if err := f.Close(); err != nil {
		b.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		b.Fatal(err)
	}

	b.SetBytes(fi.Size())
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		f, err := os.Open(path)
		if err != nil {
			b.Fatal(err)
		}
		var st stream.State
		if _, err := st.Prepare(f, fi); err != nil {
			b.Fatal(err)
		}
		if err := st.Read(f, fi, stream.Limits{Budget: time.Second, MaxScan: 512 << 20, MaxLine: 8 << 20}, func([]byte) {}); err != nil {
			b.Fatal(err)
		}
		f.Close()
	}
}
