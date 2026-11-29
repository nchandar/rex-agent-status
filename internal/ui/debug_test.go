package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/theme"
)

// debugModel builds a sized pane in production or dev mode.
func debugModel(t *testing.T, width, height int, dev bool) Model {
	t.Helper()
	m := NewLive(Config{
		Agents:         fixtureAgents(),
		CurrentSession: "s-dev",
		Palette:        theme.Mocha,
		Scope:          model.ScopeSession,
		Dev:            dev,
	})
	next, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	return next.(Model)
}

// TestProductionNeverShowsDebug proves the pane a user gets has no trace of the
// diagnostic surface at any size, and that D stays an inert key.
func TestProductionNeverShowsDebug(t *testing.T) {
	for _, size := range [][2]int{{34, 34}, {48, 36}, {80, 24}, {140, 42}} {
		m := debugModel(t, size[0], size[1], false)
		before := m.frame.String()
		m = press(m, 'D', "D")
		view := ansi.Strip(m.frame.String())
		if strings.Contains(strings.ToLower(view), "debug") {
			t.Fatalf("%dx%d: production view mentions debug:\n%s", size[0], size[1], view)
		}
		if m.frame.String() != before {
			t.Fatalf("%dx%d: D redrew the production frame", size[0], size[1])
		}
		sel := m.sel
		m = press(m, 'j', "j")
		if m.sel == sel {
			t.Fatalf("%dx%d: j stopped moving the selection", size[0], size[1])
		}
	}
}

// TestDevShowsHintAndPanel proves the hint appears only where it fits and the
// overlay still opens at every size.
func TestDevShowsHintAndPanel(t *testing.T) {
	for _, size := range [][2]int{{34, 34}, {48, 36}, {80, 24}, {100, 30}, {140, 42}} {
		m := debugModel(t, size[0], size[1], true)
		view := ansi.Strip(m.frame.String())
		// The hint row is fitted to the width, so it only lands at 100+.
		fits := size[0] >= 100
		if got := strings.Contains(view, "D debug"); got != fits {
			t.Fatalf("%dx%d: hint present = %v, want %v:\n%s", size[0], size[1], got, fits, view)
		}
		if strings.Contains(view, "debug:") {
			t.Fatalf("%dx%d: overlay visible before D", size[0], size[1])
		}
		m = press(m, 'D', "D")
		shown := m.frame.String()
		if !strings.Contains(ansi.Strip(shown), "debug: pane") {
			t.Fatalf("%dx%d: overlay missing after D", size[0], size[1])
		}
	}
}

// TestDebugPanelTogglesAndFits proves the D overlay obeys the frame rules at
// every size and that closing it restores the exact hidden frame.
func TestDebugPanelTogglesAndFits(t *testing.T) {
	for _, size := range [][2]int{{34, 34}, {48, 36}, {80, 24}, {120, 40}, {200, 60}} {
		m := debugModel(t, size[0], size[1], true)

		hidden := m.frame.String()
		if strings.Contains(ansi.Strip(hidden), "debug:") {
			t.Fatalf("%dx%d: panel visible before D", size[0], size[1])
		}
		m = press(m, 'D', "D")
		shown := ansi.Strip(m.frame.String())
		lines := strings.Split(shown, "\n")
		if len(lines) != size[1] {
			t.Fatalf("%dx%d: panel has %d lines", size[0], size[1], len(lines))
		}
		for i, line := range lines {
			if got := ansi.StringWidth(line); got != size[0] {
				t.Fatalf("%dx%d: line %d is %d cells: %q", size[0], size[1], i, got, line)
			}
		}
		if !strings.Contains(shown, "debug: pane") {
			t.Fatalf("%dx%d: panel header missing:\n%s", size[0], size[1], shown)
		}
		if !strings.Contains(shown, "log ~") && !strings.Contains(shown, "log /") {
			t.Fatalf("%dx%d: log path missing:\n%s", size[0], size[1], shown)
		}
		if !strings.Contains(shown, "press D to close") {
			t.Fatalf("%dx%d: close hint missing", size[0], size[1])
		}
		if n := strings.Count(shown, "╭─ agent-status"); n != 1 {
			t.Fatalf("%dx%d: %d headers", size[0], size[1], n)
		}

		m = press(m, 'D', "D")
		if got := m.frame.String(); got != hidden {
			t.Fatalf("%dx%d: closing the panel did not restore the frame", size[0], size[1])
		}
	}
}

// TestDebugPanelKeysStillWork checks the panel does not swallow navigation.
func TestDebugPanelKeysStillWork(t *testing.T) {
	m := debugModel(t, 80, 24, true)
	m = press(m, 'D', "D")
	before := m.sel
	m = press(m, 'j', "j")
	if m.sel == before {
		t.Fatal("j did not move the selection while the panel was open")
	}
	if !m.debug {
		t.Fatal("navigation closed the panel")
	}
}
