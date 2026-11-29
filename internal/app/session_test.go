package app

import (
	"context"
	"os"
	"testing"

	"github.com/nchandar/rex-agent-status/internal/fakerex"
	"github.com/nchandar/rex-agent-status/internal/rex"
)

func sessionRunner(t *testing.T) (*rex.Exec, *fakerex.Fake) {
	t.Helper()
	fake := fakerex.Install(t)
	return &rex.Exec{Bin: "rex"}, fake
}

func TestCurrentSessionFromBlock(t *testing.T) {
	r, fake := sessionRunner(t)
	fake.Respond([]string{"block", "inspect", "block:1", "--json"}, `{"session_id":"session:a"}`)
	t.Setenv("REX_BLOCK", "block:1")
	t.Setenv("REX_SESSION", "session:stale")
	if got := CurrentSession(context.Background(), r, os.Getenv); got != "session:a" {
		t.Fatalf("session = %q, want session:a", got)
	}
}

func TestCurrentSessionFromEnv(t *testing.T) {
	r, fake := sessionRunner(t)
	t.Setenv("REX_BLOCK", "")
	t.Setenv("REX_SESSION", "session:b")
	if got := CurrentSession(context.Background(), r, os.Getenv); got != "session:b" {
		t.Fatalf("session = %q, want session:b", got)
	}
	if calls := fake.Calls(); len(calls) != 0 {
		t.Fatalf("env session called rex: %v", calls)
	}
}

func TestCurrentSessionFromSingleSession(t *testing.T) {
	r, fake := sessionRunner(t)
	fake.Respond([]string{"ls", "--json"}, `{"sessions":[{"session_id":"session:only","label":"solo"}]}`)
	t.Setenv("REX_BLOCK", "")
	t.Setenv("REX_SESSION", "")
	if got := CurrentSession(context.Background(), r, os.Getenv); got != "session:only" {
		t.Fatalf("session = %q, want session:only", got)
	}
}

func TestCurrentSessionUnknown(t *testing.T) {
	r, fake := sessionRunner(t)
	fake.Respond([]string{"ls", "--json"}, `{"sessions":[{"session_id":"session:a"},{"session_id":"session:b"}]}`)
	t.Setenv("REX_BLOCK", "")
	t.Setenv("REX_SESSION", "")
	if got := CurrentSession(context.Background(), r, os.Getenv); got != "" {
		t.Fatalf("session = %q, want empty when two sessions are open", got)
	}
}

func TestSessionLabel(t *testing.T) {
	r, fake := sessionRunner(t)
	fake.Respond([]string{"ls", "--json"}, `{"sessions":[{"session_id":"session:a","label":"dev-kit"},{"session_id":"session:b","label":"other"}]}`)
	if got := SessionLabel(context.Background(), r, "session:a"); got != "dev-kit" {
		t.Fatalf("label = %q, want dev-kit", got)
	}
}

func TestSessionLabelUnknown(t *testing.T) {
	r, fake := sessionRunner(t)
	fake.Respond([]string{"ls", "--json"}, `{"sessions":[{"session_id":"session:a","label":"dev-kit"}]}`)
	if got := SessionLabel(context.Background(), r, "session:nope"); got != "" {
		t.Fatalf("label = %q, want empty for an unknown session", got)
	}
	if got := SessionLabel(context.Background(), r, ""); got != "" {
		t.Fatalf("label = %q, want empty for an empty session", got)
	}
}

func TestSessionLabelSanitizes(t *testing.T) {
	r, fake := sessionRunner(t)
	fake.Respond([]string{"ls", "--json"}, `{"sessions":[{"session_id":"session:a","label":"dev\u001b[31mkit\u001b[0m"}]}`)
	if got := SessionLabel(context.Background(), r, "session:a"); got != "devkit" {
		t.Fatalf("label = %q, want control sequences stripped", got)
	}
}

// Untrusted ids from the environment or `block inspect` must match the same
// shape the rest of the program passes to rex.
func TestCurrentSessionRejectsMalformedIDs(t *testing.T) {
	t.Run("REX_SESSION", func(t *testing.T) {
		r, fake := sessionRunner(t)
		fake.Respond([]string{"ls", "--json"}, `{"sessions":[{"session_id":"session:only"}]}`)
		t.Setenv("REX_BLOCK", "")
		t.Setenv("REX_SESSION", "session:a --force")
		if got := CurrentSession(context.Background(), r, os.Getenv); got != "session:only" {
			t.Fatalf("session = %q, want the lone valid session", got)
		}
	})
	t.Run("block inspect", func(t *testing.T) {
		r, fake := sessionRunner(t)
		fake.Respond([]string{"block", "inspect", "block:1", "--json"}, `{"session_id":"session:a --force"}`)
		fake.Respond([]string{"ls", "--json"}, `{"sessions":[{"session_id":"session:only"}]}`)
		t.Setenv("REX_BLOCK", "block:1")
		t.Setenv("REX_SESSION", "")
		if got := CurrentSession(context.Background(), r, os.Getenv); got != "session:only" {
			t.Fatalf("session = %q, want the lone valid session", got)
		}
	})
	t.Run("single session", func(t *testing.T) {
		r, fake := sessionRunner(t)
		fake.Respond([]string{"ls", "--json"}, `{"sessions":[{"session_id":"session:a --force"}]}`)
		t.Setenv("REX_BLOCK", "")
		t.Setenv("REX_SESSION", "")
		if got := CurrentSession(context.Background(), r, os.Getenv); got != "" {
			t.Fatalf("session = %q, want empty for a malformed id", got)
		}
	})
}

func TestCurrentSessionFallsBackWhenInspectFails(t *testing.T) {
	r, fake := sessionRunner(t)
	fake.Respond([]string{"ls", "--json"}, `{"sessions":[{"session_id":"session:only"}]}`)
	t.Setenv("REX_BLOCK", "block:gone")
	t.Setenv("REX_SESSION", "")
	if got := CurrentSession(context.Background(), r, os.Getenv); got != "session:only" {
		t.Fatalf("session = %q, want the lone session", got)
	}
}
