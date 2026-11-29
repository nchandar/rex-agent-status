// Package fakerex puts a fake `rex` on PATH so tests never reach a real server.
package fakerex

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// ExitUnexpected is the fake's exit code for a call nobody registered.
const ExitUnexpected = 97

const script = `#!/bin/sh
echo "$*" >> "$FAKE_REX_LOG"
key=$(printf '%s' "$*" | tr -c 'A-Za-z0-9' '_')
f="$FAKE_REX_DIR/resp_$key"
if [ -f "$f" ]; then cat "$f"; exit 0; fi
e="$FAKE_REX_DIR/err_$key"
if [ -f "$e" ]; then cat "$e" >&2; exit 1; fi
echo "fakerex: unexpected call: $*" >&2
exit 97
`

// Fake is an installed fake rex binary.
type Fake struct {
	dir string
	log string
}

// Install writes the fake and restricts PATH to it plus /usr/bin:/bin, so a
// real rex (homebrew, app bundle) cannot be found by accident.
func Install(t testing.TB) *Fake {
	t.Helper()
	dir := t.TempDir()
	f := &Fake{dir: dir, log: filepath.Join(dir, "calls.log")}
	if err := os.WriteFile(filepath.Join(dir, "rex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f.log, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_REX_LOG", f.log)
	t.Setenv("FAKE_REX_DIR", dir)
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	return f
}

// Dir is the directory holding the fake rex.
func (f *Fake) Dir() string { return f.dir }

// Respond registers stdout for an exact argument list.
func (f *Fake) Respond(args []string, stdout string) {
	name := "resp_" + sanitize(strings.Join(args, " "))
	if err := os.WriteFile(filepath.Join(f.dir, name), []byte(stdout), 0o600); err != nil {
		panic(err)
	}
}

// Fail registers a nonzero exit for an exact argument list, with stderr text.
func (f *Fake) Fail(args []string, stderr string) {
	name := "err_" + sanitize(strings.Join(args, " "))
	if err := os.WriteFile(filepath.Join(f.dir, name), []byte(stderr), 0o600); err != nil {
		panic(err)
	}
}

// Calls returns every recorded call, one string of space-joined args each.
func (f *Fake) Calls() []string {
	b, err := os.ReadFile(f.log)
	if err != nil {
		panic(err)
	}
	s := strings.TrimRight(string(b), "\n")
	if s == "" {
		return nil
	}
	return strings.Split(s, "\n")
}

func sanitize(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '_'
	}, s)
}
