package theme_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/nchandar/rex-agent-status/internal/theme"
)

// writeTheme writes a file under $XDG_CONFIG_HOME/rex-agent-status/themes.
func writeTheme(t *testing.T, name string, data []byte) {
	t.Helper()
	dir := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "rex-agent-status", "themes")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".toml"), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func useTempConfig(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	return dir
}

func TestLoadEmptyNameIsDefault(t *testing.T) {
	useTempConfig(t)
	p, err := theme.Load("")
	if err != nil {
		t.Fatalf("Load(\"\") error: %v", err)
	}
	if got := hexOf(t, p.Bg); got != hexOf(t, theme.Default().Bg) {
		t.Fatalf("bg = %s, want default", got)
	}
}

func TestLoadBuiltin(t *testing.T) {
	useTempConfig(t)
	p, err := theme.Load("tokyo-night")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := hexOf(t, p.Bg); got != "#1a1b26" {
		t.Fatalf("bg = %s", got)
	}
}

func TestLoadUserThemeMergesOverDefault(t *testing.T) {
	useTempConfig(t)
	writeTheme(t, "my-night", []byte("bg = \"#101010\"\nred = \"#AA0000\"\n"))

	p, err := theme.Load("my-night")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := hexOf(t, p.Bg); got != "#101010" {
		t.Fatalf("bg = %s, want #101010", got)
	}
	if got := hexOf(t, p.Red); got != "#aa0000" {
		t.Fatalf("red = %s, want #aa0000", got)
	}
	if got, want := hexOf(t, p.FG), hexOf(t, theme.Default().FG); got != want {
		t.Fatalf("fg = %s, want default %s", got, want)
	}
}

func TestBuiltinBeatsUserFile(t *testing.T) {
	useTempConfig(t)
	writeTheme(t, "tokyo-night", []byte("bg = \"#101010\"\n"))
	p, err := theme.Load("tokyo-night")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := hexOf(t, p.Bg); got != "#1a1b26" {
		t.Fatalf("bg = %s, want built-in #1a1b26", got)
	}
}

func TestLoadMissingUserTheme(t *testing.T) {
	useTempConfig(t)
	p, err := theme.Load("my-night")
	if err == nil {
		t.Fatal("Load err = nil, want missing file error")
	}
	if hexOf(t, p.Bg) != hexOf(t, theme.Default().Bg) {
		t.Fatal("Load did not fall back to the default theme")
	}
}

func TestLoadRejectsUnsafeNames(t *testing.T) {
	dir := useTempConfig(t)
	outside := filepath.Join(dir, "rex-agent-status", "evil.toml")
	if err := os.MkdirAll(filepath.Dir(outside), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(outside, []byte("bg = \"#ff0000\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, name := range []string{"../evil", "..", "a/b", "Tokyo", "a_b", "a b", "x.toml"} {
		p, err := theme.Load(name)
		if err == nil {
			t.Errorf("Load(%q) err = nil, want rejection", name)
		}
		if hexOf(t, p.Bg) != hexOf(t, theme.Default().Bg) {
			t.Errorf("Load(%q) did not return the default theme", name)
		}
	}
}

func TestValidName(t *testing.T) {
	for _, name := range []string{"a", "tokyo-night", "x2", "9"} {
		if !theme.ValidName(name) {
			t.Errorf("ValidName(%q) = false", name)
		}
	}
	for _, name := range []string{"", "A", "../x", "a b", "a_b", "a/b", "a.toml"} {
		if theme.ValidName(name) {
			t.Errorf("ValidName(%q) = true", name)
		}
	}
}

func TestLoadDoesNotHangOnFIFO(t *testing.T) {
	dir := useTempConfig(t)
	themes := filepath.Join(dir, "rex-agent-status", "themes")
	if err := os.MkdirAll(themes, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(themes, "pipe.toml"), 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}

	type result struct {
		palette theme.Palette
		err     error
	}
	done := make(chan result, 1)
	go func() {
		p, err := theme.Load("pipe")
		done <- result{p, err}
	}()
	select {
	case got := <-done:
		if got.err == nil {
			t.Fatal("Load accepted a FIFO theme")
		}
		if hexOf(t, got.palette.Bg) != hexOf(t, theme.Default().Bg) {
			t.Fatal("Load did not fall back to the default theme")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Load blocked on a FIFO theme")
	}
}

func TestLoadRejectsDeviceFile(t *testing.T) {
	dir := useTempConfig(t)
	themes := filepath.Join(dir, "rex-agent-status", "themes")
	if err := os.MkdirAll(themes, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/dev/null", filepath.Join(themes, "null.toml")); err != nil {
		t.Skipf("symlink: %v", err)
	}
	p, err := theme.Load("null")
	if err == nil {
		t.Fatal("Load accepted a device file")
	}
	if hexOf(t, p.Bg) != hexOf(t, theme.Default().Bg) {
		t.Fatal("Load did not fall back to the default theme")
	}
}

func TestThemeFileSizeCap(t *testing.T) {
	useTempConfig(t)
	writeTheme(t, "at-cap", bytes.Repeat([]byte("#"), 64<<10))
	if _, err := theme.Load("at-cap"); err != nil {
		t.Fatalf("64 KiB file rejected: %v", err)
	}
	writeTheme(t, "too-big", bytes.Repeat([]byte("#"), 64<<10+1))
	p, err := theme.Load("too-big")
	if err == nil {
		t.Fatal("65 KiB file accepted")
	}
	if hexOf(t, p.Bg) != hexOf(t, theme.Default().Bg) {
		t.Fatal("oversize file did not fall back to the default theme")
	}
}

func TestInvalidColourFallsBackPerToken(t *testing.T) {
	useTempConfig(t)
	writeTheme(t, "bad-colours", []byte(strings.Join([]string{
		`bg = "#12345"`,
		`fg = "blue"`,
		`red = "#GGGGGG"`,
		`green = "#abcdef"`,
		`selbg = "#1234567"`,
	}, "\n")))

	p, err := theme.Load("bad-colours")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got, want := hexOf(t, p.Green), "#abcdef"; got != want {
		t.Fatalf("green = %s, want %s", got, want)
	}
	for token, got := range map[string][2]string{
		"bg":    {hexOf(t, p.Bg), hexOf(t, theme.Default().Bg)},
		"fg":    {hexOf(t, p.FG), hexOf(t, theme.Default().FG)},
		"red":   {hexOf(t, p.Red), hexOf(t, theme.Default().Red)},
		"selbg": {hexOf(t, p.SelBg), hexOf(t, theme.Default().SelBg)},
	} {
		if got[0] != got[1] {
			t.Errorf("%s = %s, want default %s", token, got[0], got[1])
		}
	}
}

func TestUnknownKeysIgnored(t *testing.T) {
	useTempConfig(t)
	writeTheme(t, "extra", []byte("bg = \"#101010\"\nmystery = 42\n[section]\nx = 1\n"))
	p, err := theme.Load("extra")
	if err != nil {
		t.Fatalf("unknown keys rejected: %v", err)
	}
	if got := hexOf(t, p.Bg); got != "#101010" {
		t.Fatalf("bg = %s", got)
	}
}

func TestMalformedThemeFile(t *testing.T) {
	useTempConfig(t)
	for _, data := range []string{"bg = ", `bg = 5`, "[unclosed"} {
		writeTheme(t, "broken", []byte(data))
		p, err := theme.Load("broken")
		if err == nil {
			t.Fatalf("malformed %q accepted", data)
		}
		if hexOf(t, p.Bg) != hexOf(t, theme.Default().Bg) {
			t.Fatalf("malformed %q did not fall back to the default theme", data)
		}
	}
}

func TestUserNames(t *testing.T) {
	dir := useTempConfig(t)
	themes := filepath.Join(dir, "rex-agent-status", "themes")
	if err := os.MkdirAll(filepath.Join(themes, "dir.toml"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"b-theme.toml", "a.toml", "Bad.toml", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(themes, name), []byte("bg = \"#101010\"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	got := theme.UserNames()
	want := []string{"a", "b-theme"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("UserNames() = %v, want %v", got, want)
	}
}

func TestConfigDir(t *testing.T) {
	dir := useTempConfig(t)
	if got := theme.ConfigDir(); got != filepath.Join(dir, "rex-agent-status") {
		t.Fatalf("ConfigDir() = %s", got)
	}

	t.Setenv("XDG_CONFIG_HOME", "")
	home := t.TempDir()
	t.Setenv("HOME", home)
	if got, want := theme.ConfigDir(), filepath.Join(home, ".config", "rex-agent-status"); got != want {
		t.Fatalf("ConfigDir() = %s, want %s", got, want)
	}
}
