package config_test

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/nchandar/rex-agent-status/internal/config"
	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/theme"
	"github.com/nchandar/rex-agent-status/internal/ui"
)

func TestDefault(t *testing.T) {
	c := config.Default()
	if c.Theme != theme.DefaultName {
		t.Fatalf("Theme = %q, want %q", c.Theme, theme.DefaultName)
	}
	if c.Scope != model.ScopeSession {
		t.Fatalf("Scope = %v, want session", c.Scope)
	}
	if c.Layout != ui.LayoutAuto || c.Outline != ui.OutlineNeutral || c.Surface != ui.SurfaceTransparent {
		t.Fatalf("chrome defaults = %+v", c)
	}
}

func TestParseFull(t *testing.T) {
	c, err := config.Parse([]byte("theme = \"tokyo-night\"\nscope = \"all\"\nlayout = \"board\"\noutline = \"state\"\nsurface = \"solid\"\n"))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if c.Theme != "tokyo-night" || c.Scope != model.ScopeAll {
		t.Fatalf("Parse = %+v", c)
	}
	if c.Layout != ui.LayoutBoard || c.Outline != ui.OutlineState || c.Surface != ui.SurfaceSolid {
		t.Fatalf("Parse chrome = %+v", c)
	}
}

func TestParseChromeSpellings(t *testing.T) {
	for _, data := range []string{"layout = \"auto\"", "layout = \"side\"", "layout = \"stack\"", "layout = \"board\"", "outline = \"neutral\"", "outline = \"state\"", "surface = \"transparent\"", "surface = \"solid\""} {
		if _, err := config.Parse([]byte(data)); err != nil {
			t.Fatalf("Parse(%q): %v", data, err)
		}
	}
}

func TestParseEmptyKeepsDefaults(t *testing.T) {
	for _, data := range []string{"", "theme = \"\"\n", "scope = \"\""} {
		c, err := config.Parse([]byte(data))
		if err != nil {
			t.Fatalf("Parse(%q): %v", data, err)
		}
		if c != config.Default() {
			t.Fatalf("Parse(%q) = %+v, want defaults", data, c)
		}
	}
}

func TestParseUnknownKeysIgnored(t *testing.T) {
	c, err := config.Parse([]byte("theme = \"catppuccin-latte\"\nmystery = 1\n[extra]\nx = true\n"))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if c.Theme != "catppuccin-latte" {
		t.Fatalf("Theme = %q", c.Theme)
	}
}

func TestParseRejectsBadValues(t *testing.T) {
	for _, data := range []string{
		"scope = \"everything\"",
		"theme = \"../escape\"",
		"theme = \"Tokyo\"",
		"theme = 5",
		"scope = ",
		"layout = \"grid\"",
		"outline = \"rainbow\"",
		"surface = \"glass\"",
		"[unclosed",
	} {
		c, err := config.Parse([]byte(data))
		if err == nil {
			t.Errorf("Parse(%q) err = nil", data)
		}
		if c != config.Default() {
			t.Errorf("Parse(%q) = %+v, want defaults", data, c)
		}
	}
}

func TestLoadMissingFileUsesDefaults(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	c, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c != config.Default() {
		t.Fatalf("Load = %+v, want defaults", c)
	}
}

func TestLoadFromXDG(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	path := filepath.Join(dir, "rex-agent-status", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("theme = \"tokyo-night-day\"\nscope = \"all\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	c, err := config.Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if c.Theme != "tokyo-night-day" || c.Scope != model.ScopeAll {
		t.Fatalf("Load = %+v", c)
	}
}

func TestLoadUnreadableConfigFallsBack(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	if err := os.MkdirAll(filepath.Join(dir, "rex-agent-status", "config.toml"), 0o755); err != nil {
		t.Fatal(err)
	}
	c, err := config.Load()
	if err == nil {
		t.Fatal("Load err = nil for a directory")
	}
	if c != config.Default() {
		t.Fatalf("Load = %+v, want defaults", c)
	}
}

func TestLoadRejectsOversizeConfig(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	path := filepath.Join(dir, "rex-agent-status", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Repeat("#", 64<<10+1)), 0o644); err != nil {
		t.Fatal(err)
	}
	c, err := config.Load()
	if err == nil {
		t.Fatal("Load accepted a file over 64 KiB")
	}
	if c != config.Default() {
		t.Fatalf("Load = %+v, want defaults", c)
	}
}

func TestLoadDoesNotHangOnFIFO(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	path := filepath.Join(dir, "rex-agent-status", "config.toml")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}

	type result struct {
		cfg config.Config
		err error
	}
	done := make(chan result, 1)
	go func() {
		c, err := config.Load()
		done <- result{c, err}
	}()
	select {
	case got := <-done:
		if got.err == nil {
			t.Fatal("Load accepted a FIFO")
		}
		if got.cfg != config.Default() {
			t.Fatalf("Load = %+v, want defaults", got.cfg)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Load blocked on a FIFO")
	}
}
