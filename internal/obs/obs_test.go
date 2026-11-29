package obs

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// capture installs a test logger and returns the buffer it writes to.
func capture(t *testing.T, lvl Level) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	ResetForTest(&buf, lvl)
	t.Cleanup(func() { Reset() })
	return &buf
}

func TestParseLevel(t *testing.T) {
	cases := map[string]Level{
		"off": LevelOff, "OFF": LevelOff, "": LevelWarn, "warn": LevelWarn,
		"error": LevelError, "info": LevelInfo, "debug": LevelDebug,
	}
	for in, want := range cases {
		got, err := ParseLevel(in)
		if in == "nope" {
			continue
		}
		if err != nil {
			t.Fatalf("ParseLevel(%q): %v", in, err)
		}
		if got != want {
			t.Fatalf("ParseLevel(%q) = %v, want %v", in, got, want)
		}
	}
	if _, err := ParseLevel("nope"); err == nil {
		t.Fatal("ParseLevel accepted an unknown level")
	}
}

func TestLevelFiltering(t *testing.T) {
	buf := capture(t, LevelWarn)
	Debug("debug.event")
	Info("info.event")
	Warn("warn.event")
	Error("error.event")

	out := buf.String()
	if strings.Contains(out, "debug.event") || strings.Contains(out, "info.event") {
		t.Fatalf("below-level events were written:\n%s", out)
	}
	if !strings.Contains(out, "warn.event") || !strings.Contains(out, "error.event") {
		t.Fatalf("warn or error missing:\n%s", out)
	}
}

// TestHarnessNameLookupLogsOnlyTheOutcome proves the debug event carries the
// provider and result, never the session name it matched on.
func TestHarnessNameLookupLogsOnlyTheOutcome(t *testing.T) {
	buf := capture(t, LevelDebug)
	lookups, hits := Counters.Lookups.Load(), Counters.LookupHits.Load()

	HarnessNameLookup("claude", true, true, 2*time.Millisecond, 128)

	out := buf.String()
	for _, want := range []string{"harness.name_lookup", "provider=claude", "hit=true", "approx=true"} {
		if !strings.Contains(out, want) {
			t.Fatalf("log missing %q: %q", want, out)
		}
	}
	if got := Counters.Lookups.Load(); got != lookups+1 {
		t.Fatalf("Lookups = %d, want %d", got, lookups+1)
	}
	if got := Counters.LookupHits.Load(); got != hits+1 {
		t.Fatalf("LookupHits = %d, want %d", got, hits+1)
	}
}

// TestSanitizesHostileText proves every string goes through model.Sanitize and
// stays on one line, so a hostile tab name cannot forge a log record or paint
// the terminal.
func TestSanitizesHostileText(t *testing.T) {
	buf := capture(t, LevelDebug)
	hostile := "evil\nINFO msg=forged \x1b[31mred\x1b[0m \x1b]0;title\x07 \u202eRTL\u202c \t tab"
	Warn("harness.lookup", slog.String("tab", hostile), slog.String("where", "line\nbreak"))

	out := buf.String()
	if n := strings.Count(out, "\n"); n != 1 {
		t.Fatalf("log record spans %d newlines:\n%q", n, out)
	}
	for _, bad := range []string{"\x1b", "\x07", "\u202e", "\u202c", "forged \u0000"} {
		if strings.Contains(out, bad) {
			t.Fatalf("log kept %q: %q", bad, out)
		}
	}
	if !strings.Contains(out, "INFO msg=forged") {
		t.Fatalf("newline should collapse to a space, not vanish: %q", out)
	}
	if !strings.Contains(out, "level=WARN") {
		t.Fatalf("level missing: %q", out)
	}
}

func TestClipsHugeValue(t *testing.T) {
	buf := capture(t, LevelDebug)
	big := strings.Repeat("A", 10<<20)
	start := time.Now()
	Warn("clip.test", slog.String("tab", big))
	if d := time.Since(start); d > 2*time.Second {
		t.Fatalf("clipping 10 MB took %v", d)
	}
	out := buf.String()
	if len(out) > 8<<10 {
		t.Fatalf("log line is %d bytes, want under 8 KiB", len(out))
	}
	if !strings.Contains(out, "…") && len(out) >= MaxValueBytes {
		t.Fatalf("clipped value has no marker: %q", out[:80])
	}
}

func TestPermissionsTighten(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "agent-status.log")
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	lg, err := Open(Options{Path: path, Level: LevelDebug})
	if err != nil {
		t.Fatal(err)
	}
	defer lg.Close()
	Warn("perm.test")

	di, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := di.Mode().Perm(); got != 0o700 {
		t.Fatalf("dir mode %o, want 700", got)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := fi.Mode().Perm(); got != 0o600 {
		t.Fatalf("file mode %o, want 600", got)
	}
}

func TestRotation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "agent-status.log")
	lg, err := Open(Options{Path: path, Level: LevelDebug, MaxBytes: 600, Keep: 2})
	if err != nil {
		t.Fatal(err)
	}
	defer lg.Close()
	line := strings.Repeat("x", 200)
	for i := 0; i < 20; i++ {
		Warn("rotate.test", slog.Int("i", i), slog.String("pad", line))
	}
	for _, name := range []string{"agent-status.log.1", "agent-status.log.2"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("%s missing: %v", name, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "agent-status.log.3")); err == nil {
		t.Fatal("kept more rotated files than Keep")
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Size() > 1200 {
		t.Fatalf("live log grew to %d bytes past the cap", fi.Size())
	}
}

func TestRefusesSymlinkAndDir(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target")
	if err := os.WriteFile(target, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(Options{Path: link, Level: LevelDebug}); err == nil {
		t.Fatal("Open followed a symlink")
	}
	sub := filepath.Join(dir, "a-directory")
	if err := os.Mkdir(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(Options{Path: sub, Level: LevelDebug}); err == nil {
		t.Fatal("Open accepted a directory")
	}
}

func TestXDGPath(t *testing.T) {
	t.Setenv("XDG_STATE_HOME", "/tmp/xdg-state-test")
	want := filepath.Join("/tmp/xdg-state-test", "rex-agent-status", "agent-status.log")
	if got := Path(); got != want {
		t.Fatalf("Path() = %q, want %q", got, want)
	}
}

// TestDisabledPathAllocatesNothing guards the hot call sites: a disabled level
// must cost one atomic read and no allocation.
func TestDisabledPathAllocatesNothing(t *testing.T) {
	Reset()
	allocs := testing.AllocsPerRun(1000, func() {
		if Enabled(LevelDebug) {
			Debug("rex.call", slog.String("kind", "ls"), slog.Int("ms", 3))
		}
	})
	if allocs != 0 {
		t.Fatalf("disabled path allocated %v objects per call", allocs)
	}
}

func TestPanicRecovery(t *testing.T) {
	buf := capture(t, LevelDebug)
	before := Counters.Panics.Load()
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer Recover("rex.watch")
		panic("boom\n\x1b[31m")
	}()
	<-done

	if got := Counters.Panics.Load() - before; got != 1 {
		t.Fatalf("panic count rose by %d, want 1", got)
	}
	out := buf.String()
	if !strings.Contains(out, "panic recovered") || !strings.Contains(out, "rex.watch") {
		t.Fatalf("panic not logged with its goroutine: %q", out)
	}
	if strings.Contains(out, "\x1b") {
		t.Fatalf("panic log kept a control character: %q", out)
	}
	select {
	case where := <-PanicCh:
		if where != "rex.watch" {
			t.Fatalf("banner source = %q", where)
		}
	default:
		t.Fatal("panic did not notify the banner")
	}
	where, seq := PanicMark()
	if seq == 0 || where != "rex.watch" {
		t.Fatalf("PanicMark = (%q, %d)", where, seq)
	}
}

func TestRecentKeepsLastWarnings(t *testing.T) {
	capture(t, LevelInfo)
	Info("not.kept")
	for i := 0; i < 12; i++ {
		Warn("warn.test", slog.Int("i", i))
	}
	for i := 0; i < 4; i++ {
		Error("error.test", slog.Int("i", i))
	}
	recent := Recent(10)
	if len(recent) != 10 {
		t.Fatalf("Recent(10) returned %d lines", len(recent))
	}
	if !strings.Contains(recent[len(recent)-1], "error.test") {
		t.Fatalf("newest line is not last: %q", recent[len(recent)-1])
	}
	for _, line := range recent {
		if strings.Contains(line, "not.kept") {
			t.Fatalf("info line entered the warning ring: %q", line)
		}
	}
}

// TestLevelComesFromLeadingToken proves a debug record whose value contains
// level=ERROR is not shown as a warning: the level is read only from the token
// slog writes after time=.
func TestLevelComesFromLeadingToken(t *testing.T) {
	capture(t, LevelDebug)
	Debug("harmless", Str("name", "x level=ERROR y"))
	if got := Recent(5); len(got) != 0 {
		t.Fatalf("debug value forged a warning: %q", got)
	}

	path := filepath.Join(t.TempDir(), "agent-status.log")
	body := "time=x level=DEBUG msg=harmless name=\"x level=ERROR y\"\n" +
		"time=x level=WARN msg=real\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	lines, err := ReadLevels(path, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 1 || !strings.Contains(lines[0], "msg=real") {
		t.Fatalf("ReadLevels = %q, want only the real warning", lines)
	}
}

// TestPathsRedactedAtWrite proves the log never stores the home directory:
// doctor and the panel redact on read, but an attached raw log must be clean
// too.
func TestPathsRedactedAtWrite(t *testing.T) {
	old := userHomeDir
	userHomeDir = func() (string, error) { return "/home/bob", nil }
	t.Cleanup(func() { userHomeDir = old })

	buf := capture(t, LevelDebug)
	ConfigLoaded("/home/bob/.config/rex-agent-status/config.toml", errors.New("bad"))
	ThemeLoaded("/home/bob/.config/rex-agent-status/themes/mine.toml", nil)

	out := buf.String()
	if strings.Contains(out, "/home/bob") {
		t.Fatalf("log kept the home directory: %q", out)
	}
	if !strings.Contains(out, "~/.config/rex-agent-status") {
		t.Fatalf("log did not rewrite the home path: %q", out)
	}
}

// TestTailSanitizesOnRead proves a control sequence already in the file is
// stripped by both the plain tail and the warning reader.
func TestTailSanitizesOnRead(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "agent-status.log")
	body := "keep one\n" +
		"time=x level=WARN msg=forged\x1b]52;c;QQ==\x07\x1b[2J\x1b]0;pwn\x07\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, read := range map[string]func() ([]string, error){
		"tail":   func() ([]string, error) { return Tail(path, 5) },
		"levels": func() ([]string, error) { return ReadLevels(path, 5) },
	} {
		lines, err := read()
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		joined := strings.Join(lines, "\n")
		if strings.ContainsAny(joined, "\x1b\x07") {
			t.Fatalf("%s kept a control sequence: %q", name, joined)
		}
	}
}

func TestReadLevelsFiltersAndCaps(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "agent-status.log")
	var b strings.Builder
	for i := 0; i < 50; i++ {
		fmt.Fprintf(&b, "time=x level=INFO msg=info key=%d\n", i)
		fmt.Fprintf(&b, "time=x level=WARN msg=warn key=%d\n", i)
		fmt.Fprintf(&b, "time=x level=ERROR msg=err key=%d\n", i)
	}
	if err := os.WriteFile(path, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	lines, err := ReadLevels(path, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 5 {
		t.Fatalf("got %d lines, want 5", len(lines))
	}
	for _, line := range lines {
		if !strings.Contains(line, "level=WARN") && !strings.Contains(line, "level=ERROR") {
			t.Fatalf("ReadLevels returned an info line: %q", line)
		}
	}

	link := filepath.Join(dir, "link")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadLevels(link, 5); err == nil {
		t.Fatal("ReadLevels followed a symlink")
	}
}

func TestCountersConcurrent(t *testing.T) {
	before := Counters.RexCalls.Load()
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 1000; i++ {
				Counters.RexCalls.Add(1)
				RexDur.Observe(time.Millisecond)
			}
		}()
	}
	wg.Wait()
	if got := Counters.RexCalls.Load() - before; got != 8000 {
		t.Fatalf("counter lost increments: %d", got)
	}
	if RexDur.Count() < 8000 {
		t.Fatalf("histogram count %d", RexDur.Count())
	}
}

func TestOpenReportsSafeError(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "agent-status.log")
	lg, err := Open(Options{Path: path, Level: LevelOff})
	if err != nil {
		t.Fatal(err)
	}
	if lg.Level() != LevelOff {
		t.Fatalf("level = %v", lg.Level())
	}
	if err := lg.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestErrorAttrIsClassified(t *testing.T) {
	buf := capture(t, LevelDebug)
	Warn("rex.call", Err("err", errors.New("exec: no such file\npath=/secret")))
	out := buf.String()
	if strings.Contains(out, "/secret") {
		t.Fatalf("error text leaked a path: %q", out)
	}
	if !strings.Contains(out, "err=exec") {
		t.Fatalf("error class missing: %q", out)
	}
}

func TestPanelShowsCountersAndRecent(t *testing.T) {
	capture(t, LevelDebug)
	Warn("warn.test", slog.Int("n", 1))
	lines := Panel()
	joined := strings.Join(lines, "\n")
	for _, want := range []string{"agent-status", "goroutines", "log ", "warn.test", "rex "} {
		if !strings.Contains(joined, want) {
			t.Fatalf("panel missing %q:\n%s", want, joined)
		}
	}
	for _, line := range lines {
		if strings.Contains(line, "\x1b") || strings.Contains(line, "\n") {
			t.Fatalf("panel line is not plain: %q", line)
		}
	}
}
