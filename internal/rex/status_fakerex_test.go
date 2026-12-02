package rex_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/nchandar/rex-agent-status/internal/fakerex"
	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/rex"
)

var (
	statusNow  = time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	statusArgs = []string{"block", "call", "-s", "s1", "--block", "b1", "program_status", "--timeout", "3s"}
	titleArgs  = []string{"block", "call", "-s", "s1", "--block", "b1", "title", "--timeout", "3s"}
	procArgs   = []string{"block", "call", "-s", "s1", "--block", "b1", "process", "--timeout", "3s"}
)

// statusCase registers canned replies; a nil status means the call fails.
type statusCase struct {
	name      string
	status    string
	statusErr bool
	process   string
	wantOK    bool
	want      func(t *testing.T, a model.Agent)
}

func TestBlockStatusParsingTable(t *testing.T) {
	cases := []statusCase{
		{
			name:   "working claude with age",
			status: `{"records":[{"state":"working","app":"claude","title":"fix bug","updated_at":"2026-11-29T11:59:30Z","owner":{"pid":42}}]}`,
			wantOK: true,
			want: func(t *testing.T, a model.Agent) {
				if a.Harness != "claude" || a.State != model.Working || a.Age != 30*time.Second || a.Doing != "fix bug" || a.PID != 42 {
					t.Fatalf("agent = %+v", a)
				}
			},
		},
		{
			name:   "effective app beats app",
			status: `{"records":[{"state":"idle","app":"node","effective_app":"codex"}]}`,
			wantOK: true,
			want: func(t *testing.T, a model.Agent) {
				if a.Harness != "codex" || a.State != model.Idle {
					t.Fatalf("agent = %+v", a)
				}
			},
		},
		{
			name:   "uppercase state with padding",
			status: `{"records":[{"state":" BLOCKED ","app":"opencode"}]}`,
			wantOK: true,
			want: func(t *testing.T, a model.Agent) {
				if a.State != model.Blocked {
					t.Fatalf("state = %v", a.State)
				}
			},
		},
		{
			name:   "unknown state word",
			status: `{"records":[{"state":"thinking","app":"pi"}]}`,
			wantOK: true,
			want: func(t *testing.T, a model.Agent) {
				if a.State != model.Unknown || a.Harness != "pi" {
					t.Fatalf("agent = %+v", a)
				}
			},
		},
		{
			name:   "missing state",
			status: `{"records":[{"app":"claude"}]}`,
			wantOK: true,
			want: func(t *testing.T, a model.Agent) {
				if a.State != model.Unknown {
					t.Fatalf("state = %v", a.State)
				}
			},
		},
		{
			name:   "bad timestamp gives zero age",
			status: `{"records":[{"state":"done","app":"claude","updated_at":"soon"}]}`,
			wantOK: true,
			want: func(t *testing.T, a model.Agent) {
				if a.Age != 0 || a.State != model.Done {
					t.Fatalf("agent = %+v", a)
				}
			},
		},
		{
			name:   "future timestamp gives zero age",
			status: `{"records":[{"state":"working","app":"claude","updated_at":"2026-11-29T13:00:00Z"}]}`,
			wantOK: true,
			want: func(t *testing.T, a model.Agent) {
				if a.Age != 0 {
					t.Fatalf("age = %v", a.Age)
				}
			},
		},
		{
			name:   "block record beats child record",
			status: `{"records":[{"id":"child","state":"error","app":"claude"},{"state":"working","app":"claude"}]}`,
			wantOK: true,
			want: func(t *testing.T, a model.Agent) {
				if a.State != model.Working {
					t.Fatalf("state = %v, want the block-level record", a.State)
				}
			},
		},
		{
			name:   "only child records uses the first",
			status: `{"records":[{"id":"a","state":"error","app":"claude"},{"id":"b","state":"idle","app":"claude"}]}`,
			wantOK: true,
			want: func(t *testing.T, a model.Agent) {
				if a.State != model.Error {
					t.Fatalf("state = %v", a.State)
				}
			},
		},
		{
			name:   "escape codes in title are stripped",
			status: `{"records":[{"state":"working","app":"claude","title":"\u001b[31mred\u001b[0m\ttext"}]}`,
			wantOK: true,
			want: func(t *testing.T, a model.Agent) {
				if strings.ContainsRune(a.Doing, 0x1b) || a.Doing != "red text" {
					t.Fatalf("doing = %q", a.Doing)
				}
			},
		},
		{
			name:    "process cwd fills the card",
			status:  `{"records":[{"state":"idle","app":"claude"}]}`,
			process: `{"foreground":{"pid":7,"name":"claude","cwd":"/work/repo"}}`,
			wantOK:  true,
			want: func(t *testing.T, a model.Agent) {
				if a.Cwd != "/work/repo" || a.CwdRaw != "/work/repo" {
					t.Fatalf("cwd = %q raw = %q", a.Cwd, a.CwdRaw)
				}
			},
		},
		{
			name:    "empty records fall back to a known process",
			status:  `{"records":[]}`,
			process: `{"foreground":{"pid":9,"name":"Claude","cwd":"/w"}}`,
			wantOK:  true,
			want: func(t *testing.T, a model.Agent) {
				if a.State != model.Unknown || a.Harness != "Claude" || a.PID != 9 {
					t.Fatalf("agent = %+v", a)
				}
			},
		},
		{
			name:    "record without any app falls back to process",
			status:  `{"records":[{"state":"working"}]}`,
			process: `{"foreground":{"pid":3,"name":"codex","cwd":"/w"}}`,
			wantOK:  true,
			want: func(t *testing.T, a model.Agent) {
				if a.State != model.Unknown || a.Harness != "codex" {
					t.Fatalf("agent = %+v", a)
				}
			},
		},
		{
			name:      "status call fails then process fallback",
			statusErr: true,
			process:   `{"foreground":{"pid":3,"name":"opencode","cwd":"/w"}}`,
			wantOK:    true,
			want: func(t *testing.T, a model.Agent) {
				if a.Harness != "opencode" || a.State != model.Unknown {
					t.Fatalf("agent = %+v", a)
				}
			},
		},
		{
			name:    "malformed status json then process fallback",
			status:  `{"records":[`,
			process: `{"foreground":{"pid":3,"name":"pi","cwd":"/w"}}`,
			wantOK:  true,
			want: func(t *testing.T, a model.Agent) {
				if a.Harness != "pi" {
					t.Fatalf("agent = %+v", a)
				}
			},
		},
		{
			name:    "wrong shape status json then process fallback",
			status:  `{"records":"nope"}`,
			process: `{"foreground":{"pid":3,"name":"pi","cwd":"/w"}}`,
			wantOK:  true,
			want: func(t *testing.T, a model.Agent) {
				if a.Harness != "pi" {
					t.Fatalf("agent = %+v", a)
				}
			},
		},
		{
			name:    "non agent process is skipped",
			status:  `{"records":[]}`,
			process: `{"foreground":{"pid":3,"name":"zsh","cwd":"/w"}}`,
			wantOK:  false,
		},
		{
			name:    "bare node is not an agent",
			status:  `{"records":[]}`,
			process: `{"foreground":{"pid":3,"name":"node","cwd":"/w"}}`,
			wantOK:  false,
		},
		{
			name:      "nothing answers",
			statusErr: true,
			wantOK:    false,
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fk := fakerex.Install(t)
			if c.statusErr {
				fk.Fail(statusArgs, "boom")
			} else {
				fk.Respond(statusArgs, c.status)
			}
			fk.Respond(titleArgs, `{"title":"t"}`)
			if c.process != "" {
				fk.Respond(procArgs, c.process)
			} else {
				fk.Fail(procArgs, "no process")
			}
			cl := rex.New(&rex.Exec{Bin: "rex", Timeout: 3 * time.Second},
				rex.Config{Now: func() time.Time { return statusNow }, Git: noGit})
			a, ok := cl.Block(context.Background(), "s1", "S", "Tab", "b1")
			if ok != c.wantOK {
				t.Fatalf("ok = %v, want %v (agent %+v)", ok, c.wantOK, a)
			}
			if ok && c.want != nil {
				c.want(t, a)
			}
		})
	}
}

func TestBlockStatusRejectsEmptyIDs(t *testing.T) {
	cases := []struct{ name, session, block string }{
		{"empty session", "", "b1"},
		{"empty block", "s1", ""},
		{"both empty", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fk := fakerex.Install(t)
			cl := rex.New(&rex.Exec{Bin: "rex", Timeout: time.Second}, rex.Config{Git: noGit})
			if _, ok := cl.Block(context.Background(), c.session, "S", "Tab", c.block); ok {
				t.Fatal("expected no agent")
			}
			if calls := fk.Calls(); len(calls) != 0 {
				t.Fatalf("rex was called: %v", calls)
			}
		})
	}
}
