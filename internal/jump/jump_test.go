package jump_test

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/nchandar/rex-agent-status/internal/fakerex"
	"github.com/nchandar/rex-agent-status/internal/jump"
	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/rex"
)

func focuser(t *testing.T) (*jump.Focuser, *fakerex.Fake) {
	t.Helper()
	fake := fakerex.Install(t)
	return &jump.Focuser{Runner: &rex.Exec{Bin: "rex"}}, fake
}

// A click in the pane's own session still needs the GUI action: focus alone
// moves the server's focus but not the Rex app's view.
func TestJumpMovesAppToWindowInSameSession(t *testing.T) {
	f, fake := focuser(t)
	fake.Respond([]string{"client", "ls", "--json"}, `{"clients":[
		{"client_id":"client:ok","info":{"kind":"app"},"connection_state":"connected","connected_at":"2026-11-28T22:00:00Z","session_ids":["session:a"]}
	]}`)
	fake.Respond([]string{"-C", "client:ok", "do", "session.select", "session_id=session:a", "window_id=window:w"}, `{}`)
	fake.Respond([]string{"focus", "-s", "session:a", "block:1"}, "")

	a := model.Agent{ID: "block:1", SessionID: "session:a", WindowID: "window:w"}
	if err := f.Jump(context.Background(), "session:a", a); err != nil {
		t.Fatalf("jump: %v", err)
	}
	want := []string{
		"client ls --json",
		"-C client:ok do session.select session_id=session:a window_id=window:w",
		"focus -s session:a block:1",
	}
	if got := fake.Calls(); !reflect.DeepEqual(got, want) {
		t.Fatalf("calls = %v, want %v", got, want)
	}
}

// Some app clients have no window and reject the action; the newest is tried
// first and a failure moves on to the next one.
func TestJumpSkipsClientsWithoutWindow(t *testing.T) {
	f, fake := focuser(t)
	fake.Respond([]string{"client", "ls", "--json"}, `{"clients":[
		{"client_id":"client:old","info":{"kind":"app"},"connection_state":"connected","connected_at":"2026-11-28T20:00:00Z","session_ids":["session:a"]},
		{"client_id":"client:new","info":{"kind":"app"},"connection_state":"connected","connected_at":"2026-11-28T22:00:00Z","session_ids":["session:a"]}
	]}`)
	fake.Fail([]string{"-C", "client:new", "do", "session.select", "session_id=session:a", "window_id=window:w"}, "Error: Rex has no window to act in")
	fake.Respond([]string{"-C", "client:old", "do", "session.select", "session_id=session:a", "window_id=window:w"}, `{}`)
	fake.Respond([]string{"focus", "-s", "session:a", "block:1"}, "")

	a := model.Agent{ID: "block:1", SessionID: "session:a", WindowID: "window:w"}
	if err := f.Jump(context.Background(), "session:a", a); err != nil {
		t.Fatalf("jump: %v", err)
	}
	want := []string{
		"client ls --json",
		"-C client:new do session.select session_id=session:a window_id=window:w",
		"-C client:old do session.select session_id=session:a window_id=window:w",
		"focus -s session:a block:1",
	}
	if got := fake.Calls(); !reflect.DeepEqual(got, want) {
		t.Fatalf("calls = %v, want %v", got, want)
	}
}

// When no client can move a window the block is still focused, and the caller
// gets a typed error so the UI can say the screen did not switch.
func TestJumpFallsBackWhenEveryClientFails(t *testing.T) {
	f, fake := focuser(t)
	fake.Respond([]string{"client", "ls", "--json"}, `{"clients":[
		{"client_id":"client:new","info":{"kind":"app"},"connection_state":"connected","connected_at":"2026-11-28T22:00:00Z","session_ids":["session:a"]},
		{"client_id":"client:old","info":{"kind":"app"},"connection_state":"connected","connected_at":"2026-11-28T20:00:00Z","session_ids":["session:a"]}
	]}`)
	fake.Fail([]string{"-C", "client:new", "do", "session.select", "session_id=session:a", "window_id=window:w"}, "Error: Rex has no window to act in")
	fake.Fail([]string{"-C", "client:old", "do", "session.select", "session_id=session:a", "window_id=window:w"}, "Error: Rex has no window to act in")
	fake.Respond([]string{"focus", "-s", "session:a", "block:1"}, "")

	a := model.Agent{ID: "block:1", SessionID: "session:a", WindowID: "window:w"}
	err := f.Jump(context.Background(), "session:a", a)
	if !errors.Is(err, jump.ErrNoWindow) {
		t.Fatalf("error = %v, want ErrNoWindow", err)
	}
	if got := fake.Calls(); got[len(got)-1] != "focus -s session:a block:1" {
		t.Fatalf("fallback did not focus: %v", got)
	}
}

func TestJumpCrossSessionSelectsSessionAndWindow(t *testing.T) {
	f, fake := focuser(t)
	fake.Respond([]string{"client", "ls", "--json"}, `{"clients":[
		{"client_id":"client:app","info":{"kind":"app"},"connection_state":"connected","connected_at":"2026-11-28T22:00:00Z","session_ids":["session:a"]}
	]}`)
	fake.Respond([]string{"-C", "client:app", "do", "session.select", "session_id=session:b", "window_id=window:w2"}, `{}`)
	fake.Respond([]string{"focus", "-s", "session:b", "block:2"}, "")

	a := model.Agent{ID: "block:2", SessionID: "session:b", WindowID: "window:w2"}
	if err := f.Jump(context.Background(), "session:a", a); err != nil {
		t.Fatalf("jump: %v", err)
	}
	want := []string{
		"client ls --json",
		"-C client:app do session.select session_id=session:b window_id=window:w2",
		"focus -s session:b block:2",
	}
	if got := fake.Calls(); !reflect.DeepEqual(got, want) {
		t.Fatalf("calls = %v, want %v", got, want)
	}
}

// With no app client at all there is nothing to move, so the jump stays quiet.
func TestJumpWithoutAppClientFocusesOnly(t *testing.T) {
	f, fake := focuser(t)
	fake.Respond([]string{"client", "ls", "--json"}, `{"clients":[
		{"client_id":"client:cli","info":{"kind":"cli"},"connection_state":"connected"},
		{"client_id":"client:gone","info":{"kind":"app"},"connection_state":"disconnected"}
	]}`)
	fake.Respond([]string{"focus", "-s", "session:a", "block:1"}, "")

	a := model.Agent{ID: "block:1", SessionID: "session:a", WindowID: "window:w"}
	if err := f.Jump(context.Background(), "session:a", a); err != nil {
		t.Fatalf("jump: %v", err)
	}
	want := []string{"client ls --json", "focus -s session:a block:1"}
	if got := fake.Calls(); !reflect.DeepEqual(got, want) {
		t.Fatalf("calls = %v, want %v", got, want)
	}
}

// An app that is not showing the pane's session cannot switch to the target
// window, so the user gets the fallback notice.
func TestJumpWithoutAttachedAppClientFallsBackWithError(t *testing.T) {
	f, fake := focuser(t)
	fake.Respond([]string{"client", "ls", "--json"}, `{"clients":[
		{"client_id":"client:elsewhere","info":{"kind":"app"},"connection_state":"connected","connected_at":"2026-11-28T22:00:00Z","session_ids":["session:b"]}
	]}`)
	fake.Respond([]string{"focus", "-s", "session:a", "block:1"}, "")

	a := model.Agent{ID: "block:1", SessionID: "session:a", WindowID: "window:w"}
	err := f.Jump(context.Background(), "session:a", a)
	if !errors.Is(err, jump.ErrNoWindow) {
		t.Fatalf("error = %v, want ErrNoWindow", err)
	}
	if got := fake.Calls(); len(got) != 2 || got[1] != "focus -s session:a block:1" {
		t.Fatalf("calls = %v, want client ls then focus", got)
	}
}

// A client attached to the target session can also move the app, even when it
// is not attached to the pane's session. Newest goes first.
func TestJumpCrossSessionTriesClientsAttachedToEitherSession(t *testing.T) {
	f, fake := focuser(t)
	fake.Respond([]string{"client", "ls", "--json"}, `{"clients":[
		{"client_id":"client:current","info":{"kind":"app"},"connection_state":"connected","connected_at":"2026-11-28T20:00:00Z","session_ids":["session:a"]},
		{"client_id":"client:target","info":{"kind":"app"},"connection_state":"connected","connected_at":"2026-11-28T22:00:00Z","session_ids":["session:b"]}
	]}`)
	fake.Fail([]string{"-C", "client:target", "do", "session.select", "session_id=session:b", "window_id=window:w2"}, "Error: Rex has no window to act in")
	fake.Respond([]string{"-C", "client:current", "do", "session.select", "session_id=session:b", "window_id=window:w2"}, `{}`)
	fake.Respond([]string{"focus", "-s", "session:b", "block:2"}, "")

	a := model.Agent{ID: "block:2", SessionID: "session:b", WindowID: "window:w2"}
	if err := f.Jump(context.Background(), "session:a", a); err != nil {
		t.Fatalf("jump: %v", err)
	}
	want := []string{
		"client ls --json",
		"-C client:target do session.select session_id=session:b window_id=window:w2",
		"-C client:current do session.select session_id=session:b window_id=window:w2",
		"focus -s session:b block:2",
	}
	if got := fake.Calls(); !reflect.DeepEqual(got, want) {
		t.Fatalf("calls = %v, want %v", got, want)
	}
}

func TestJumpRejectsMalformedIDs(t *testing.T) {
	cases := map[string]model.Agent{
		"block id with a shell fragment":  {ID: "block:1; rm -rf /", SessionID: "session:a"},
		"bare block id":                   {ID: "1", SessionID: "session:a"},
		"session id with a flag":          {ID: "block:1", SessionID: "session:a --force"},
		"session id with a traversal":     {ID: "block:1", SessionID: "../session:a"},
		"window id with a shell fragment": {ID: "block:1", SessionID: "session:a", WindowID: "window:w; rm -rf /"},
	}
	for name, a := range cases {
		t.Run(name, func(t *testing.T) {
			f, fake := focuser(t)
			if err := f.Jump(context.Background(), "session:a", a); err == nil {
				t.Fatal("jump accepted a malformed id")
			}
			if got := fake.Calls(); len(got) != 0 {
				t.Fatalf("malformed id reached rex: %v", got)
			}
		})
	}
}

// A malformed client id must never reach rex as the -C value.
func TestJumpIgnoresMalformedClientID(t *testing.T) {
	f, fake := focuser(t)
	fake.Respond([]string{"client", "ls", "--json"}, `{"clients":[
		{"client_id":"client:bad --force","info":{"kind":"app"},"connection_state":"connected","connected_at":"2026-11-28T23:00:00Z","session_ids":["session:a"]},
		{"client_id":"client:good","info":{"kind":"app"},"connection_state":"connected","connected_at":"2026-11-28T22:00:00Z","session_ids":["session:a"]}
	]}`)
	fake.Respond([]string{"-C", "client:good", "do", "session.select", "session_id=session:b", "window_id=window:w"}, `{}`)
	fake.Respond([]string{"focus", "-s", "session:b", "block:2"}, "")

	a := model.Agent{ID: "block:2", SessionID: "session:b", WindowID: "window:w"}
	if err := f.Jump(context.Background(), "session:a", a); err != nil {
		t.Fatalf("jump: %v", err)
	}
	if got := fake.Calls(); len(got) != 3 || got[1] != "-C client:good do session.select session_id=session:b window_id=window:w" {
		t.Fatalf("calls = %v", got)
	}
}

// With only a malformed app client, the jump refuses to send it and falls back.
func TestJumpRejectsWhenEveryAppClientIsMalformed(t *testing.T) {
	f, fake := focuser(t)
	fake.Respond([]string{"client", "ls", "--json"}, `{"clients":[
		{"client_id":"client:bad --force","info":{"kind":"app"},"connection_state":"connected","connected_at":"2026-11-28T23:00:00Z","session_ids":["session:a"]}
	]}`)
	fake.Respond([]string{"focus", "-s", "session:b", "block:2"}, "")

	a := model.Agent{ID: "block:2", SessionID: "session:b"}
	err := f.Jump(context.Background(), "session:a", a)
	if !errors.Is(err, jump.ErrNoWindow) {
		t.Fatalf("error = %v, want ErrNoWindow", err)
	}
	if got := fake.Calls(); len(got) != 2 || got[1] != "focus -s session:b block:2" {
		t.Fatalf("calls = %v", got)
	}
}

// A session.select without a window id still moves the session; older agents
// read before WindowID existed must keep working.
func TestJumpSelectsSessionWithoutWindow(t *testing.T) {
	f, fake := focuser(t)
	fake.Respond([]string{"client", "ls", "--json"}, `{"clients":[
		{"client_id":"client:app","info":{"kind":"app"},"connection_state":"connected","connected_at":"2026-11-28T22:00:00Z","session_ids":["session:a"]}
	]}`)
	fake.Respond([]string{"-C", "client:app", "do", "session.select", "session_id=session:a"}, `{}`)
	fake.Respond([]string{"focus", "-s", "session:a", "block:1"}, "")

	a := model.Agent{ID: "block:1", SessionID: "session:a"}
	if err := f.Jump(context.Background(), "session:a", a); err != nil {
		t.Fatalf("jump: %v", err)
	}
	if got := fake.Calls(); got[1] != "-C client:app do session.select session_id=session:a" {
		t.Fatalf("calls = %v", got)
	}
}

func TestJumpPropagatesListFailure(t *testing.T) {
	f, _ := focuser(t)
	a := model.Agent{ID: "block:3", SessionID: "session:a"}
	if err := f.Jump(context.Background(), "session:a", a); err == nil {
		t.Fatal("jump ignored a failed client list")
	}
}

func TestJumpPropagatesFocusFailure(t *testing.T) {
	f, fake := focuser(t)
	fake.Respond([]string{"client", "ls", "--json"}, `{"clients":[]}`)
	a := model.Agent{ID: "block:3", SessionID: "session:a"}
	err := f.Jump(context.Background(), "session:a", a)
	if err == nil || errors.Is(err, jump.ErrNoWindow) {
		t.Fatalf("error = %v, want a focus failure", err)
	}
}
