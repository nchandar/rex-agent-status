package main

import (
	"bytes"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nchandar/rex-agent-status/internal/theme"
)

func hexOf(t *testing.T, c color.Color) string {
	t.Helper()
	if c == nil {
		t.Fatal("colour is nil")
	}
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
}

func TestRunThemesListsBuiltins(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	var buf bytes.Buffer
	if err := runThemes(nil, &buf); err != nil {
		t.Fatalf("runThemes: %v", err)
	}
	out := buf.String()
	for _, name := range theme.Names() {
		if !strings.Contains(out, name) {
			t.Fatalf("output missing %q:\n%s", name, out)
		}
	}
	if !strings.Contains(out, theme.DefaultName+" (default)") {
		t.Fatalf("output does not mark the default:\n%s", out)
	}
}

func TestRunThemesListsUserThemesOnce(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	themes := filepath.Join(dir, "rex-agent-status", "themes")
	if err := os.MkdirAll(themes, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"my-night", "tokyo-night", "Bad"} {
		if err := os.WriteFile(filepath.Join(themes, name+".toml"), []byte("bg = \"#101010\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	var buf bytes.Buffer
	if err := runThemes(nil, &buf); err != nil {
		t.Fatalf("runThemes: %v", err)
	}
	out := buf.String()
	if strings.Count(out, "my-night") != 1 {
		t.Fatalf("user theme not listed once:\n%s", out)
	}
	if strings.Contains(out, "Bad") {
		t.Fatalf("unsafe user theme listed:\n%s", out)
	}
	if strings.Count(out, "tokyo-night\n") != 1 {
		t.Fatalf("built-in shadowed by user file:\n%s", out)
	}
}

func TestDemoPaletteThemeFlag(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	p, err := demoPalette([]string{"--theme", "tokyo-night"})
	if err != nil {
		t.Fatalf("demoPalette: %v", err)
	}
	if got := hexOf(t, p.Bg); got != "#1a1b26" {
		t.Fatalf("bg = %s", got)
	}
}

func TestDemoPaletteUsesConfig(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	writeConfig(t, dir, "theme = \"catppuccin-latte\"\n")
	p, err := demoPalette(nil)
	if err != nil {
		t.Fatalf("demoPalette: %v", err)
	}
	if got := hexOf(t, p.Bg); got != "#eff1f5" {
		t.Fatalf("bg = %s", got)
	}
}

func TestDemoPaletteFlagBeatsConfig(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	writeConfig(t, dir, "theme = \"catppuccin-latte\"\n")
	p, err := demoPalette([]string{"--theme=tokyo-night-day"})
	if err != nil {
		t.Fatalf("demoPalette: %v", err)
	}
	if got := hexOf(t, p.Bg); got != "#e1e2e7" {
		t.Fatalf("bg = %s", got)
	}
}

func TestDemoPaletteUnknownThemeErrors(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if _, err := demoPalette([]string{"--theme", "nope"}); err == nil {
		t.Fatal("demoPalette accepted an unknown theme")
	}
}

func writeConfig(t *testing.T, xdg, body string) {
	t.Helper()
	dir := filepath.Join(xdg, "rex-agent-status")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}
