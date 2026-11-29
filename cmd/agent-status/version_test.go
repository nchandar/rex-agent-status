package main

import "testing"

// The release pipeline stamps the version with -ldflags -X main.version, so the
// installer and bug reports can read back exactly what was built.
func TestVersionCommand(t *testing.T) {
	code, out := runCLI("version")
	if code != 0 {
		t.Fatalf("version exited %d: %s", code, out)
	}
	want := "agent-status " + version + "\n"
	if out != want {
		t.Fatalf("version output %q, want %q", out, want)
	}
}

func TestVersionFlag(t *testing.T) {
	code, out := runCLI("--version")
	if code != 0 {
		t.Fatalf("--version exited %d: %s", code, out)
	}
	want := "agent-status " + version + "\n"
	if out != want {
		t.Fatalf("--version output %q, want %q", out, want)
	}
}
