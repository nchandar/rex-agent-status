package components

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nchandar/rex-agent-status/internal/model"
)

// Dash renders empty untrusted text as "-" so a missing value stays visible.
func Dash(s string) string {
	s = strings.TrimSpace(model.Sanitize(s))
	if s == "" {
		return "-"
	}
	return s
}

// Int renders a missing count as "-".
func Int(n int) string {
	if n == model.NA {
		return "-"
	}
	return strconv.Itoa(n)
}

// Percent renders a context reading; unknown is "-", approximate ends in "~".
func Percent(pct int, approx bool) string {
	if pct == model.NA {
		return "-"
	}
	s := strconv.Itoa(pct) + "%"
	if approx {
		s += "~"
	}
	return s
}

// Count compacts token counts the way the mock does: 412k, 1.9M.
func Count(n int64) string {
	if n == model.NA || n < 0 {
		return "-"
	}
	switch {
	case n < 1000:
		return strconv.FormatInt(n, 10)
	case n < 1_000_000:
		k := int(math.Round(float64(n) / 1000))
		if k >= 1000 {
			return "1M"
		}
		return fmt.Sprintf("%dk", k)
	case n < 10_000_000:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/1_000_000), ".0") + "M"
	default:
		return fmt.Sprintf("%.0fM", float64(n)/1_000_000)
	}
}

// Age renders a duration the way the mock does: 18m, 1h, 2h.
func Age(d time.Duration) string {
	if d < 0 {
		return "-"
	}
	m := int(d.Round(time.Minute) / time.Minute)
	switch {
	case m < 1:
		return "<1m"
	case m < 60:
		return fmt.Sprintf("%dm", m)
	}
	h, rest := m/60, m%60
	if rest == 0 {
		return fmt.Sprintf("%dh", h)
	}
	return fmt.Sprintf("%dh%dm", h, rest)
}

// Wrap breaks sanitized text into lines no wider than width.
func Wrap(s string, width int) []string {
	if width < 1 {
		return nil
	}
	var out []string
	line := ""
	for _, word := range strings.Fields(s) {
		if ansi.StringWidth(word) > width {
			word = Truncate(word, width)
		}
		switch {
		case line == "":
			line = word
		case ansi.StringWidth(line)+1+ansi.StringWidth(word) <= width:
			line += " " + word
		default:
			out = append(out, line)
			line = word
		}
	}
	if line != "" {
		out = append(out, line)
	}
	return out
}
