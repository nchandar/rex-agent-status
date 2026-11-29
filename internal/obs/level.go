// Package obs is the app's observability layer: a sanitized, rotated slog
// logger, in-process counters and the diagnostics shared by the debug panel
// and `agent-status doctor`. It depends on the standard library only.
package obs

import (
	"fmt"
	"log/slog"
	"strings"
)

// Level is the configured verbosity. LevelOff disables the log entirely.
type Level int32

const (
	LevelOff Level = iota
	LevelError
	LevelWarn
	LevelInfo
	LevelDebug
)

// String is the spelling accepted by AGENT_STATUS_LOG and --log-level.
func (l Level) String() string {
	switch l {
	case LevelOff:
		return "off"
	case LevelError:
		return "error"
	case LevelInfo:
		return "info"
	case LevelDebug:
		return "debug"
	default:
		return "warn"
	}
}

// ParseLevel reads a level name. An empty value is warn, the default.
func ParseLevel(s string) (Level, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "":
		return LevelWarn, nil
	case "off":
		return LevelOff, nil
	case "error":
		return LevelError, nil
	case "warn", "warning":
		return LevelWarn, nil
	case "info":
		return LevelInfo, nil
	case "debug":
		return LevelDebug, nil
	default:
		return LevelWarn, fmt.Errorf("log level %q: want off, error, warn, info or debug", s)
	}
}

// lineLevel reads the level token slog writes right after time=. It never
// searches the rest of the line, so a logged value that contains "level=ERROR"
// cannot turn a debug record into a warning.
func lineLevel(line string) Level {
	for i := 0; i < 4; i++ {
		tok, rest, ok := strings.Cut(line, " ")
		if strings.HasPrefix(tok, "msg=") {
			return LevelOff
		}
		if v, found := strings.CutPrefix(tok, "level="); found {
			switch v {
			case "ERROR":
				return LevelError
			case "WARN":
				return LevelWarn
			case "INFO":
				return LevelInfo
			case "DEBUG":
				return LevelDebug
			}
			return LevelOff
		}
		if !ok {
			return LevelOff
		}
		line = rest
	}
	return LevelOff
}

// LevelFromEnv reads AGENT_STATUS_LOG, falling back to warn.
func LevelFromEnv() Level {
	l, err := ParseLevel(envLevel())
	if err != nil {
		return LevelWarn
	}
	return l
}

func (l Level) slogLevel() slog.Level {
	switch l {
	case LevelError:
		return slog.LevelError
	case LevelInfo:
		return slog.LevelInfo
	case LevelDebug:
		return slog.LevelDebug
	case LevelWarn:
		return slog.LevelWarn
	default:
		// Above every real level, so the handler also drops anything that
		// slipped past the Enabled check.
		return slog.Level(127)
	}
}

// Enabled reports whether records at l would be written. The hot call sites
// guard with this so a disabled level costs one atomic read and no allocation.
func Enabled(l Level) bool {
	if l == LevelOff {
		return false
	}
	return Level(stdLevel.Load()) >= l
}
