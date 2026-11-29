// Package model holds the agent data the UI draws. It is pure: no I/O.
package model

import (
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// State is what an agent reports through Rex program status (OSC 7501).
type State int

// Declared in urgency order; Rank relies on it.
const (
	Blocked State = iota
	Error
	Done
	Working
	Idle
	Unknown
)

func (s State) String() string {
	return [...]string{"blocked", "error", "done", "working", "idle", "unknown"}[s]
}

// Scope selects which agents are listed.
type Scope int

const (
	ScopeSession Scope = iota
	ScopeAll
)

// NA marks a number the source did not provide; the UI draws "-".
const NA = -1

// Transition is one past state change.
type Transition struct {
	State State
	Ago   time.Duration
}

// Activity is one state change across any agent, for the activity feed.
type Activity struct {
	AgentID string
	Tab     string // resolved name at the time of the change, not the raw label
	Harness string
	From    State
	To      State
	Time    time.Time
}

// Agent is one row. Text fields come from untrusted sources: pass them through
// Sanitize before storing.
type Agent struct {
	ID        string // Rex block id
	PID       int    // owner pid of the agent program
	SessionID string
	Session   string // session label
	WindowID  string // Rex window holding the block; jumps use it to move the app
	Tab       string // window label; kept for jump, same as WindowLabel
	// WindowLabel is Rex's raw window label. A generated default names nothing,
	// so the UI falls through to Title before showing it.
	WindowLabel string
	// Title is the pane's terminal title, which is what the Rex tab strip shows.
	Title     string
	Harness   string // program_status.app
	Model     string
	Effort    string
	State     State
	Kind      string // why blocked, when known
	Age       time.Duration
	Turns     int  // NA if unknown
	CtxPct    int  // NA if unknown
	Approx    bool // usage counters may miss bytes outside the read window
	TokensIn  int64
	TokensOut int64
	Cache     int64
	Doing     string
	Cwd       string // sanitized copy for display
	CwdRaw    string // unsanitized path for stat and git; never drawn
	Branch    string
	History   []Transition
}

// Sorted returns a copy ordered blocked, error, done, working, idle, unknown;
// order within a state is preserved.
func Sorted(in []Agent) []Agent {
	out := append([]Agent(nil), in...)
	sort.SliceStable(out, func(i, j int) bool { return out[i].State < out[j].State })
	return out
}

// Filter keeps agents of the current session, or all of them.
func Filter(in []Agent, scope Scope, currentSessionID string) []Agent {
	if scope == ScopeAll {
		return append([]Agent(nil), in...)
	}
	var out []Agent
	for _, a := range in {
		if a.SessionID == currentSessionID {
			out = append(out, a)
		}
	}
	return out
}

var (
	reOSC = regexp.MustCompile("\x1b\\][^\x07\x1b]*(?:\x07|\x1b\\\\)")
	reCSI = regexp.MustCompile("\x1b\\[[0-?]*[ -/]*[@-~]")
	reESC = regexp.MustCompile("\x1b[@-_]")
)

// MaxFieldBytes bounds one untrusted text field. The UI sanitizes some fields
// on every frame, so an agent-supplied megabyte string must not cost a frame.
const MaxFieldBytes = 4 << 10

// Sanitize makes untrusted text safe to draw: escape sequences and control
// characters are removed, whitespace collapses to single spaces, and the
// result is clipped to MaxFieldBytes at a rune boundary.
func Sanitize(s string) string {
	s = clipField(s)
	s = reOSC.ReplaceAllString(s, "")
	s = reCSI.ReplaceAllString(s, "")
	s = reESC.ReplaceAllString(s, "")
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '\t' || r == '\n' || r == '\r':
			b.WriteByte(' ')
		case r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f):
		// Format characters include bidi overrides and zero width joiners,
		// which reorder or hide neighbouring text when drawn.
		case unicode.Is(unicode.Cf, r):
		default:
			b.WriteRune(r)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// Clip bounds untrusted text without sanitizing it, for paths that only scan
// or search the value. Keep Sanitize for anything that reaches the screen.
func Clip(s string) string { return clipField(s) }

// clipField cuts s before the sanitize regex sees it and leaves room for the
// ellipsis, so sanitizing a hung field is constant work. Clipping first also
// keeps Sanitize idempotent: its output is already inside the cap.
func clipField(s string) string {
	if len(s) <= MaxFieldBytes {
		return s
	}
	cut := MaxFieldBytes - len(ellipsis)
	// A cut inside a multi-byte rune would draw a replacement character.
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + ellipsis
}

const ellipsis = "…"
