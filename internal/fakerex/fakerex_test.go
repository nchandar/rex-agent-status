package fakerex_test

import (
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/nchandar/rex-agent-status/internal/fakerex"
)

func TestRespondAndRecord(t *testing.T) {
	f := fakerex.Install(t)
	f.Respond([]string{"ls", "--json"}, `{"sessions":[]}`)

	out, err := exec.Command("rex", "ls", "--json").Output()
	if err != nil {
		t.Fatalf("rex ls: %v", err)
	}
	if string(out) != `{"sessions":[]}` {
		t.Fatalf("stdout = %q", out)
	}
	calls := f.Calls()
	if len(calls) != 1 || calls[0] != "ls --json" {
		t.Fatalf("calls = %q", calls)
	}
}

func TestUnexpectedCallFailsLoudly(t *testing.T) {
	f := fakerex.Install(t)
	err := exec.Command("rex", "kill", "session:1").Run()
	ee, ok := err.(*exec.ExitError)
	if !ok || ee.ExitCode() != fakerex.ExitUnexpected {
		t.Fatalf("want exit %d, got %v", fakerex.ExitUnexpected, err)
	}
	if got := f.Calls(); len(got) != 1 || got[0] != "kill session:1" {
		t.Fatalf("unexpected call must still be recorded, got %q", got)
	}
}

func TestFailExitsNonzero(t *testing.T) {
	f := fakerex.Install(t)
	f.Fail([]string{"-C", "client:new", "do", "session.select"}, "Error: Rex has no window to act in")
	err := exec.Command("rex", "-C", "client:new", "do", "session.select").Run()
	ee, ok := err.(*exec.ExitError)
	if !ok || ee.ExitCode() != 1 {
		t.Fatalf("want exit 1, got %v", err)
	}
	if got := f.Calls(); len(got) != 1 || got[0] != "-C client:new do session.select" {
		t.Fatalf("calls = %q", got)
	}
}

// Tripwire: if PATH ever resolves rex to anything but the fake, tests could
// touch the user's real Rex server.
func TestTripwireRealRexNeverResolved(t *testing.T) {
	f := fakerex.Install(t)
	p, err := exec.LookPath("rex")
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(p) != f.Dir() {
		t.Fatalf("rex resolves to %s, not the fake in %s", p, f.Dir())
	}
}
