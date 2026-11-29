package main

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/theme"
	"github.com/nchandar/rex-agent-status/internal/ui"
)

func TestDemoFixtures(t *testing.T) {
	agents := demoAgents()
	if len(agents) != 6 {
		t.Fatalf("demo has %d agents, want 6", len(agents))
	}
	o := ui.Options{Width: 64, CurrentSession: "dev-kit", Palette: theme.Mocha}
	if n := len(ui.Visible(agents, o)); n != 3 {
		t.Fatalf("current session shows %d agents, want 3", n)
	}
	o.Scope = model.ScopeAll
	if n := len(ui.Visible(agents, o)); n != 6 {
		t.Fatalf("all sessions shows %d agents, want 6", n)
	}
}

func TestDemoModelRenders(t *testing.T) {
	m := demoModel(theme.Mocha)
	if m.View().Content != "" {
		t.Fatal("demo model drew before the first size")
	}
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = next.(ui.Model)
	if m.View().Content == "" {
		t.Fatal("demo model rendered nothing")
	}
}

func TestDemoFlagsParseTogether(t *testing.T) {
	args := []string{"--theme", "tokyo-night", "--layout", "board", "--outline", "state", "--surface", "solid"}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	if _, err := demoPalette(args); err != nil {
		t.Fatalf("demoPalette rejected the chrome flags: %v", err)
	}
	l, o, s, err := demoChrome(args)
	if err != nil {
		t.Fatalf("demoChrome rejected the theme flag: %v", err)
	}
	if l != ui.LayoutBoard || o != ui.OutlineState || s != ui.SurfaceSolid {
		t.Fatalf("demoChrome = %v/%v/%v", l, o, s)
	}
}

func TestDemoChromeFlags(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	cases := []struct {
		args    []string
		layout  ui.LayoutMode
		outline ui.Outline
		surface ui.Surface
	}{
		{nil, ui.LayoutAuto, ui.OutlineNeutral, ui.SurfaceTransparent},
		{[]string{"--layout", "board"}, ui.LayoutBoard, ui.OutlineNeutral, ui.SurfaceTransparent},
		{[]string{"--outline", "state"}, ui.LayoutAuto, ui.OutlineState, ui.SurfaceTransparent},
		{[]string{"--surface", "solid"}, ui.LayoutAuto, ui.OutlineNeutral, ui.SurfaceSolid},
	}
	for _, c := range cases {
		l, o, s, err := demoChrome(c.args)
		if err != nil {
			t.Fatalf("demoChrome(%v): %v", c.args, err)
		}
		if l != c.layout || o != c.outline || s != c.surface {
			t.Fatalf("demoChrome(%v) = %v/%v/%v", c.args, l, o, s)
		}
	}
	if _, _, _, err := demoChrome([]string{"--layout", "grid"}); err == nil {
		t.Fatal("demoChrome accepted an unknown layout")
	}
}
