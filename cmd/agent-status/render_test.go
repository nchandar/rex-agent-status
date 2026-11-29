package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// renderFrame runs the hidden render command and returns its lines.
func renderFrame(t *testing.T, args ...string) []string {
	t.Helper()
	var out bytes.Buffer
	if err := runRender(args, &out); err != nil {
		t.Fatalf("runRender(%v): %v", args, err)
	}
	return strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
}

func TestRenderFrameIsExactSize(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var out bytes.Buffer
	args := []string{"--width", "100", "--height", "30", "--layout", "side", "--agents", "6", "--theme", "catppuccin-mocha", "--scope", "all"}
	if err := runRender(args, &out); err != nil {
		t.Fatalf("runRender: %v", err)
	}
	lines := strings.Split(strings.TrimSuffix(out.String(), "\n"), "\n")
	if len(lines) != 30 {
		t.Fatalf("rendered %d lines, want 30", len(lines))
	}
	for i, line := range lines {
		if w := ansi.StringWidth(line); w != 100 {
			t.Fatalf("line %d width %d, want 100", i, w)
		}
	}
	if !strings.Contains(out.String(), "\x1b[") {
		t.Fatal("frame has no ANSI styling")
	}
}

func TestRenderDefaults(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	lines := renderFrame(t)
	if len(lines) != 30 {
		t.Fatalf("default height drew %d lines, want 30", len(lines))
	}
	text := strings.Join(lines, "\n")
	if !strings.Contains(text, "build slice 1") {
		t.Fatal("default scope lost the current session")
	}
	if strings.Contains(text, "fix login bug") {
		t.Fatal("default scope drew another session")
	}
}

func TestRenderScopeAndAgentCount(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	all := strings.Join(renderFrame(t, "--width", "140", "--height", "42", "--layout", "board", "--agents", "12", "--scope", "all"), "\n")
	if !strings.Contains(all, "migrate billing") {
		t.Fatal("--agents 12 --scope all lost an extra fixture")
	}
	six := strings.Join(renderFrame(t, "--width", "140", "--height", "42", "--layout", "board", "--agents", "6", "--scope", "all"), "\n")
	if strings.Contains(six, "migrate billing") {
		t.Fatal("--agents 6 drew more than six agents")
	}
	session := strings.Join(renderFrame(t, "--width", "140", "--height", "42", "--layout", "board", "--agents", "12"), "\n")
	if !strings.Contains(session, "build slice 1") || strings.Contains(session, "fix login bug") {
		t.Fatal("default scope did not filter to the current session")
	}
}

func TestRenderRejectsBadFlags(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cases := [][]string{
		{"--width", "0"},
		{"--height", "0"},
		{"--agents", "0"},
		{"--agents", "13"},
		{"--layout", "grid"},
		{"--scope", "everything"},
		{"--theme", "no-such-theme"},
	}
	for _, args := range cases {
		var out bytes.Buffer
		if err := runRender(args, &out); err == nil {
			t.Fatalf("runRender(%v) accepted bad flags", args)
		}
	}
}

func TestRunRenderCommand(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var stdout, stderr bytes.Buffer
	if code := run([]string{"render", "--width", "80", "--height", "24", "--agents", "3"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "build slice 1") {
		t.Fatal("render command drew no agent")
	}
}
