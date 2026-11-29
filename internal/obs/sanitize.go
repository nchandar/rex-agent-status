package obs

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/nchandar/rex-agent-status/internal/model"
)

// MaxValueBytes bounds one logged value. The longest legit value is a panic
// stack; anything bigger is hostile and would only bloat the log.
const MaxValueBytes = 4 << 10

// sanitize makes any string one safe log token: model.Sanitize removes control
// characters, escape sequences and bidi overrides, then the value is clipped.
// A hostile tab name with newlines or ANSI therefore cannot forge a record or
// paint the terminal.
func sanitize(s string) string {
	return clip(model.Sanitize(s), MaxValueBytes)
}

func clip(s string, max int) string {
	if len(s) <= max {
		return s
	}
	cut := max - len("…")
	for cut > 0 && !utf8Start(s[cut]) {
		cut--
	}
	return s[:cut] + "…"
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }

// SanitizeValue is exported for callers that already formatted a line and want
// the same clipping the handler applies.
func SanitizeValue(s string) string { return sanitize(s) }

// replaceAttr is the single enforcement point: every string in every record,
// including built-in fields and any value, passes through sanitize.
func replaceAttr(_ []string, a slog.Attr) slog.Attr {
	switch a.Value.Kind() {
	case slog.KindString:
		a.Value = slog.StringValue(sanitize(a.Value.String()))
	case slog.KindAny:
		switch v := a.Value.Any().(type) {
		case error:
			a.Value = slog.StringValue(Classify(v))
		case fmt.Stringer:
			a.Value = slog.StringValue(sanitize(v.String()))
		default:
			a.Value = slog.StringValue(sanitize(fmt.Sprint(v)))
		}
	}
	return a
}

// Classify reduces an error to a stable, content-free token. Error text can
// carry paths, prompts or provider output, so only the class is logged.
func Classify(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return "timeout"
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, os.ErrNotExist):
		return "not_found"
	case errors.Is(err, fs.ErrPermission), errors.Is(err, os.ErrPermission):
		return "permission"
	case errors.Is(err, fs.ErrExist):
		return "exists"
	}
	// Text matches are a fallback for errors that cannot be unwrapped, such
	// as exec.ExitError from a rex CLI call.
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "deadline exceeded"), strings.Contains(msg, "timeout"):
		return "timeout"
	case strings.Contains(msg, "exec"), strings.Contains(msg, "no such file"):
		return "exec"
	case strings.Contains(msg, "unexpected eof"), strings.Contains(msg, "eof"):
		return "eof"
	case strings.Contains(msg, "decode"), strings.Contains(msg, "unmarshal"):
		return "decode"
	case strings.Contains(msg, "connection"), strings.Contains(msg, "unreachable"):
		return "unreachable"
	}
	return "other"
}

// Str, Int, Dur and Err build attributes. Values are sanitized in the handler.
func Str(key, value string) slog.Attr           { return slog.String(key, value) }
func Int(key string, value int) slog.Attr       { return slog.Int(key, value) }
func Int64(key string, v int64) slog.Attr       { return slog.Int64(key, v) }
func Bool(key string, v bool) slog.Attr         { return slog.Bool(key, v) }
func Dur(key string, d time.Duration) slog.Attr { return slog.Duration(key, d) }
func Err(key string, err error) slog.Attr       { return slog.String(key, Classify(err)) }
