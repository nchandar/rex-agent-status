package theme

import (
	"fmt"
	"image/color"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/BurntSushi/toml"

	"github.com/nchandar/rex-agent-status/internal/obs"
)

// maxThemeFile caps a theme file so a hostile file cannot exhaust memory.
const maxThemeFile = 64 << 10

var (
	namePattern = regexp.MustCompile(`^[a-z0-9-]+$`)
	hexPattern  = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

// ValidName reports whether name is a safe theme file stem.
func ValidName(name string) bool {
	return namePattern.MatchString(name)
}

// ConfigDir is the app config root. XDG_CONFIG_HOME wins on every OS because
// os.UserConfigDir points at ~/Library on macOS.
func ConfigDir() string {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
		return filepath.Join(xdg, "rex-agent-status")
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = "."
	}
	return filepath.Join(home, ".config", "rex-agent-status")
}

// Load resolves a built-in name first, then a user theme file. On any error it
// returns the default theme with the error, so the caller always has a palette.
func Load(name string) (palette Palette, err error) {
	defer func() { obs.ThemeLoaded(name, err) }()
	if name == "" {
		return Default(), nil
	}
	// A built-in wins so a stray user file cannot shadow a portable name.
	if p, ok := ByName(name); ok {
		return p, nil
	}
	if !ValidName(name) {
		return Default(), fmt.Errorf("theme %q: name must match %s", name, namePattern)
	}

	path := filepath.Join(ConfigDir(), "themes", name+".toml")
	info, err := os.Stat(path)
	if err != nil {
		return Default(), fmt.Errorf("theme %q: %w", name, err)
	}
	if !info.Mode().IsRegular() {
		return Default(), fmt.Errorf("theme %q: not a regular file", name)
	}
	f, err := os.Open(path)
	if err != nil {
		return Default(), fmt.Errorf("theme %q: %w", name, err)
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil {
		return Default(), fmt.Errorf("theme %q: %w", name, err)
	} else if !info.Mode().IsRegular() {
		return Default(), fmt.Errorf("theme %q: not a regular file", name)
	}

	data, err := io.ReadAll(io.LimitReader(f, maxThemeFile+1))
	if err != nil {
		return Default(), fmt.Errorf("theme %q: %w", name, err)
	}
	p, err := Parse(data)
	if err != nil {
		return Default(), fmt.Errorf("theme %q: %w", name, err)
	}
	return p, nil
}

// UserNames lists valid user theme stems under the config themes dir, sorted.
func UserNames() []string {
	entries, err := os.ReadDir(filepath.Join(ConfigDir(), "themes"))
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name, ok := strings.CutSuffix(e.Name(), ".toml")
		if !ok || !ValidName(name) {
			continue
		}
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// rawPalette mirrors Palette as hex strings so TOML decoding is flat.
type rawPalette struct {
	Bg     string `toml:"bg"`
	Bg2    string `toml:"bg2"`
	Bg3    string `toml:"bg3"`
	Line   string `toml:"line"`
	FG     string `toml:"fg"`
	FG2    string `toml:"fg2"`
	Dim    string `toml:"dim"`
	Red    string `toml:"red"`
	Orange string `toml:"orange"`
	Yellow string `toml:"yellow"`
	Green  string `toml:"green"`
	Teal   string `toml:"teal"`
	Blue   string `toml:"blue"`
	Purple string `toml:"purple"`
	Pink   string `toml:"pink"`
	SelBg  string `toml:"selbg"`
}

// Parse reads flat colour tokens and merges them over the default theme. An
// invalid colour keeps the default for that token; a syntax error returns the
// default theme and the error.
func Parse(data []byte) (Palette, error) {
	if len(data) > maxThemeFile {
		return Default(), fmt.Errorf("theme file exceeds %d bytes", maxThemeFile)
	}
	var raw rawPalette
	if err := toml.Unmarshal(data, &raw); err != nil {
		return Default(), fmt.Errorf("parse theme: %w", err)
	}
	return raw.apply(Default()), nil
}

func (r rawPalette) apply(base Palette) Palette {
	base.Bg = colour(r.Bg, base.Bg)
	base.Bg2 = colour(r.Bg2, base.Bg2)
	base.Bg3 = colour(r.Bg3, base.Bg3)
	base.Line = colour(r.Line, base.Line)
	base.FG = colour(r.FG, base.FG)
	base.FG2 = colour(r.FG2, base.FG2)
	base.Dim = colour(r.Dim, base.Dim)
	base.Red = colour(r.Red, base.Red)
	base.Orange = colour(r.Orange, base.Orange)
	base.Yellow = colour(r.Yellow, base.Yellow)
	base.Green = colour(r.Green, base.Green)
	base.Teal = colour(r.Teal, base.Teal)
	base.Blue = colour(r.Blue, base.Blue)
	base.Purple = colour(r.Purple, base.Purple)
	base.Pink = colour(r.Pink, base.Pink)
	base.SelBg = colour(r.SelBg, base.SelBg)
	return base
}

func colour(hex string, fallback color.Color) color.Color {
	if !hexPattern.MatchString(hex) {
		return fallback
	}
	return lipgloss.Color(hex)
}
