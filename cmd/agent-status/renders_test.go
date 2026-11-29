package main

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/theme"
	"github.com/nchandar/rex-agent-status/internal/ui"
)

// TestWriteRenders writes the plain-text panes for review when UI_RENDERS names
// an output file; it stays skipped otherwise so normal runs touch nothing.
func TestWriteRenders(t *testing.T) {
	out := os.Getenv("UI_RENDERS")
	if out == "" {
		t.Skip("set UI_RENDERS=<path> to write plain-text renders")
	}
	var b strings.Builder
	for _, size := range [][2]int{{34, 34}, {64, 30}, {132, 42}} {
		o := ui.Options{Width: size[0], Height: size[1], Scope: model.ScopeSession, CurrentSession: "dev-kit", Palette: theme.Mocha}
		fmt.Fprintf(&b, "=== %dx%d ===\n%s\n\n", size[0], size[1], ansi.Strip(ui.Render(demoAgents(), o).String()))
		o.Scope = model.ScopeAll
		fmt.Fprintf(&b, "=== %dx%d, all sessions ===\n%s\n\n", size[0], size[1], ansi.Strip(ui.Render(demoAgents(), o).String()))
	}
	if err := os.WriteFile(out, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}
