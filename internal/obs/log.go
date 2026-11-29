package obs

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Options configures the process logger. Zero fields take defaults.
type Options struct {
	// Path is the log file; empty means Path().
	Path string
	// Level is the verbosity; LevelOff disables writes and touches no disk.
	Level Level
	// MaxBytes and Keep bound the rotated log; defaults 1 MiB and 3 backups.
	MaxBytes int64
	Keep     int
}

// Logger is the installed logger. Its handler sanitizes every string.
type Logger struct {
	level   Level
	handler slog.Handler
	rot     *rotator
	path    string
}

var (
	std      atomic.Pointer[Logger]
	stdLevel atomic.Int32
	initMu   sync.Mutex
)

// StateDir is the per-user state root. XDG_STATE_HOME wins on every OS because
// os.UserStateDir does not exist in the standard library.
func StateDir() string {
	if xdg := os.Getenv("XDG_STATE_HOME"); xdg != "" {
		return filepath.Join(xdg, "rex-agent-status")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = "."
	}
	return filepath.Join(home, ".local", "state", "rex-agent-status")
}

// Path is the log file location.
func Path() string { return filepath.Join(StateDir(), "agent-status.log") }

func envLevel() string { return os.Getenv("AGENT_STATUS_LOG") }

// Open validates the state directory and installs the process logger. The log
// file itself opens on the first record, so a quiet run creates no file.
func Open(o Options) (*Logger, error) {
	initMu.Lock()
	defer initMu.Unlock()
	path := o.Path
	if path == "" {
		path = Path()
	}
	if o.Level < LevelOff || o.Level > LevelDebug {
		o.Level = LevelWarn
	}
	lg := &Logger{level: o.Level, path: path}
	if o.Level != LevelOff {
		if err := ensureDir(filepath.Dir(path)); err != nil {
			return nil, err
		}
		if err := validatePath(path); err != nil {
			return nil, err
		}
		lg.rot = newRotator(path, o.MaxBytes, o.Keep)
	}
	lg.handler = newHandler(lg.writer(), o.Level)
	std.Store(lg)
	stdLevel.Store(int32(o.Level))
	return lg, nil
}

func (l *Logger) writer() io.Writer {
	if l.rot != nil {
		return &sink{w: l.rot}
	}
	return &sink{w: io.Discard}
}

func newHandler(w io.Writer, lvl Level) slog.Handler {
	return slog.NewTextHandler(w, &slog.HandlerOptions{
		Level:       lvl.slogLevel(),
		ReplaceAttr: replaceAttr,
	})
}

// InitForTest installs a logger that writes to w. Tests call Reset afterwards.
func InitForTest(w io.Writer, lvl Level) *Logger {
	initMu.Lock()
	defer initMu.Unlock()
	globalRing.reset()
	lg := &Logger{level: lvl, path: Path()}
	lg.handler = newHandler(&sink{w: w}, lvl)
	std.Store(lg)
	stdLevel.Store(int32(lvl))
	return lg
}

// ResetForTest is InitForTest with the usual capture buffer.
func ResetForTest(w io.Writer, lvl Level) { _ = InitForTest(w, lvl) }

// Reset removes the process logger; the disabled path is then free.
func Reset() {
	initMu.Lock()
	defer initMu.Unlock()
	std.Store(nil)
	stdLevel.Store(int32(LevelOff))
	globalRing.reset()
}

// Level reports the configured level.
func (l *Logger) Level() Level { return l.level }

// CurrentLevel reports the process level, off when logging is not configured.
func CurrentLevel() Level { return Level(stdLevel.Load()) }

// Path reports where this logger writes.
func (l *Logger) Path() string { return l.path }

// Close flushes and closes the file; safe to call twice.
func (l *Logger) Close() error {
	if l.rot == nil {
		return nil
	}
	return l.rot.Close()
}

func (l *Logger) log(level Level, msg string, attrs []slog.Attr) {
	if !Enabled(level) {
		return
	}
	rec := slog.NewRecord(time.Now(), level.slogLevel(), msg, 0)
	rec.AddAttrs(attrs...)
	_ = l.handler.Handle(context.Background(), rec)
}

// Log writes one record when the level is enabled.
func Log(level Level, msg string, attrs ...slog.Attr) {
	if !Enabled(level) {
		return
	}
	if lg := std.Load(); lg != nil {
		lg.log(level, msg, attrs)
	}
}

// Debug, Info, Warn and Error are the package entry points. Hot call sites
// guard with Enabled before building attributes.
func Debug(msg string, attrs ...slog.Attr) { Log(LevelDebug, msg, attrs...) }
func Info(msg string, attrs ...slog.Attr)  { Log(LevelInfo, msg, attrs...) }
func Warn(msg string, attrs ...slog.Attr)  { Log(LevelWarn, msg, attrs...) }
func Error(msg string, attrs ...slog.Attr) { Log(LevelError, msg, attrs...) }

// sink records warning and error lines in the in-process ring before writing
// them, so the debug panel and doctor can show them without re-reading a file.
type sink struct {
	w io.Writer
}

func (s *sink) Write(p []byte) (int, error) {
	globalRing.add(string(p))
	return s.w.Write(p)
}

// ring keeps the newest warning and error lines. It is bounded so a warning
// storm cannot grow the process. The level is stored beside the line, taken
// from the leading token at write time, never re-parsed from the text.
type ring struct {
	mu      sync.Mutex
	entries [ringDepth]ringEntry
	n       int
}

type ringEntry struct {
	level Level
	line  string
}

const ringDepth = 64

func (r *ring) reset() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.entries = [ringDepth]ringEntry{}
	r.n = 0
}

func (r *ring) add(line string) {
	level := lineLevel(line)
	if level != LevelWarn && level != LevelError {
		return
	}
	line = strings.TrimRight(line, "\n")
	line = clip(line, 2048)
	r.mu.Lock()
	r.entries[r.n%ringDepth] = ringEntry{level: level, line: line}
	r.n++
	r.mu.Unlock()
}

// Recent returns the newest n warning or error lines, oldest first.
func Recent(n int) []string {
	return globalRing.recent(n)
}

func (r *ring) recent(n int) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	if n > r.n {
		n = r.n
	}
	if n > ringDepth {
		n = ringDepth
	}
	out := make([]string, 0, n)
	for i := r.n - n; i < r.n; i++ {
		e := r.entries[i%ringDepth]
		if e.level != LevelWarn && e.level != LevelError {
			continue
		}
		out = append(out, e.line)
	}
	return out
}

var globalRing ring
