package theme_test

import (
	"fmt"
	"image/color"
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

func TestNamesMatchSpec(t *testing.T) {
	want := []string{"catppuccin-mocha", "tokyo-night", "catppuccin-latte", "tokyo-night-day"}
	got := theme.Names()
	if len(got) != len(want) {
		t.Fatalf("Names() = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Names() = %v, want %v", got, want)
		}
	}
}

func TestDefaultIsMocha(t *testing.T) {
	if theme.DefaultName != "catppuccin-mocha" {
		t.Fatalf("DefaultName = %q", theme.DefaultName)
	}
	if hexOf(t, theme.Default().Bg) != hexOf(t, theme.Mocha.Bg) {
		t.Fatal("Default() is not Mocha")
	}
}

func TestByName(t *testing.T) {
	for _, name := range theme.Names() {
		p, ok := theme.ByName(name)
		if !ok {
			t.Fatalf("ByName(%q) not found", name)
		}
		if p.Bg == nil {
			t.Fatalf("ByName(%q) has no bg", name)
		}
	}
	if _, ok := theme.ByName("nope"); ok {
		t.Fatal("ByName(nope) found")
	}
}

func TestBuiltinsFillEveryToken(t *testing.T) {
	for _, name := range theme.Names() {
		p, _ := theme.ByName(name)
		for token, c := range map[string]color.Color{
			"bg": p.Bg, "bg2": p.Bg2, "bg3": p.Bg3, "line": p.Line,
			"fg": p.FG, "fg2": p.FG2, "dim": p.Dim,
			"red": p.Red, "orange": p.Orange, "yellow": p.Yellow,
			"green": p.Green, "teal": p.Teal, "blue": p.Blue,
			"purple": p.Purple, "pink": p.Pink, "selbg": p.SelBg,
		} {
			if c == nil || hexOf(t, c) == "" {
				t.Fatalf("%s: token %s is empty", name, token)
			}
		}
	}
}
