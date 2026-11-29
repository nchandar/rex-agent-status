package theme_test

import (
	"bytes"
	"image/color"
	"testing"

	"github.com/nchandar/rex-agent-status/internal/theme"
)

// FuzzLoadTheme feeds hostile theme bytes and names through the loader's pure
// parts; the invariant is a usable palette and no panic.
func FuzzLoadTheme(f *testing.F) {
	for _, seed := range [][]byte{
		[]byte(""),
		[]byte("bg = \"#1e1e2e\"\nfg = \"#cdd6f4\"\n"),
		[]byte("bg = \"#12345\"\n"),
		[]byte("mystery = 42\n"),
		[]byte("bg = "),
		[]byte("bg = 5"),
		[]byte("[unclosed"),
		bytes.Repeat([]byte("#"), 64<<10+1),
	} {
		f.Add(string(seed), seed)
	}

	f.Fuzz(func(t *testing.T, name string, data []byte) {
		_ = theme.ValidName(name)

		p, err := theme.Parse(data)
		if err != nil && p != theme.Default() {
			t.Fatal("parse error did not return the default theme")
		}
		for token, c := range map[string]color.Color{
			"bg": p.Bg, "bg2": p.Bg2, "bg3": p.Bg3, "line": p.Line,
			"fg": p.FG, "fg2": p.FG2, "dim": p.Dim,
			"red": p.Red, "orange": p.Orange, "yellow": p.Yellow,
			"green": p.Green, "teal": p.Teal, "blue": p.Blue,
			"purple": p.Purple, "pink": p.Pink, "selbg": p.SelBg,
		} {
			if c == nil {
				t.Fatalf("token %s is nil after parse", token)
			}
		}
	})
}
