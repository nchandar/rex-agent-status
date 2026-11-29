package ui

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/theme"
)

// benchAgents builds n agents spread over states and sessions.
func benchAgents(n int) []model.Agent {
	base := fixtureAgents()
	out := make([]model.Agent, n)
	for i := range out {
		a := base[i%len(base)]
		a.ID = fmt.Sprintf("blk-%04d", i)
		a.SessionID = "s-dev"
		if i%3 == 2 {
			a.SessionID = fmt.Sprintf("s-%d", i%7)
		}
		a.Session = a.SessionID
		a.Tab = fmt.Sprintf("tab %d", i)
		out[i] = a
	}
	return out
}

func benchOpts(w, h int, l LayoutMode, o Outline, s Surface) Options {
	return Options{Width: w, Height: h, Scope: model.ScopeAll, CurrentSession: "s-dev", CurrentSessionLabel: "dev-kit", Palette: theme.Mocha, Layout: l, Outline: o, Surface: s, Selected: 0}
}

// BenchmarkRender is the full matrix; run with -bench Render -benchtime 20x.
func BenchmarkRender(b *testing.B) {
	sizes := [][2]int{{34, 34}, {80, 24}, {120, 40}, {140, 42}, {200, 60}}
	counts := []int{1, 6, 12, 100, 500}
	layouts := []LayoutMode{LayoutAuto, LayoutSide, LayoutStack, LayoutBoard}
	chromes := []struct {
		name string
		o    Outline
		s    Surface
	}{
		{"neutral-transparent", OutlineNeutral, SurfaceTransparent},
		{"state-transparent", OutlineState, SurfaceTransparent},
		{"neutral-solid", OutlineNeutral, SurfaceSolid},
		{"state-solid", OutlineState, SurfaceSolid},
	}
	for _, sz := range sizes {
		for _, n := range counts {
			agents := benchAgents(n)
			for _, l := range layouts {
				for _, c := range chromes {
					name := fmt.Sprintf("%dx%d/n%d/%s/%s", sz[0], sz[1], n, l, c.name)
					o := benchOpts(sz[0], sz[1], l, c.o, c.s)
					b.Run(name, func(b *testing.B) {
						b.ReportAllocs()
						for range b.N {
							_ = Render(agents, o)
						}
					})
				}
			}
		}
	}
}

// BenchmarkRenderTypical is the quick set: 6 agents at common sizes.
func BenchmarkRenderTypical(b *testing.B) {
	agents := benchAgents(6)
	for _, sz := range [][2]int{{34, 34}, {80, 24}, {140, 42}} {
		o := benchOpts(sz[0], sz[1], LayoutAuto, OutlineNeutral, SurfaceTransparent)
		b.Run(fmt.Sprintf("%dx%d", sz[0], sz[1]), func(b *testing.B) {
			b.ReportAllocs()
			for range b.N {
				_ = Render(agents, o)
			}
		})
	}
}

func benchModel(n int) Model {
	m := NewLive(Config{Agents: benchAgents(n), CurrentSession: "s-dev", Palette: theme.Mocha, Scope: model.ScopeAll})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	return next.(Model)
}

// BenchmarkViewOnly shows View is a string join of the cached frame.
func BenchmarkViewOnly(b *testing.B) {
	m := benchModel(12)
	b.ReportAllocs()
	for range b.N {
		_ = m.View()
	}
}

// BenchmarkWheelEvent is the cost of one wheel notch: Update re-renders.
func BenchmarkWheelEvent(b *testing.B) {
	for _, n := range []int{12, 100, 500} {
		b.Run(fmt.Sprintf("n%d", n), func(b *testing.B) {
			m := benchModel(n)
			b.ReportAllocs()
			for i := range b.N {
				btn := tea.MouseWheelDown
				if i%2 == 1 {
					btn = tea.MouseWheelUp
				}
				next, _ := m.Update(tea.MouseWheelMsg{Button: btn})
				m = next.(Model)
			}
		})
	}
}

// BenchmarkTick is the cost of one 1 Hz spinner tick with working agents.
func BenchmarkTick(b *testing.B) {
	for _, n := range []int{6, 100, 500} {
		b.Run(fmt.Sprintf("n%d", n), func(b *testing.B) {
			m := benchModel(n)
			m.ticking = true
			b.ReportAllocs()
			for range b.N {
				next, _ := m.Update(tickMsg{})
				m = next.(Model)
			}
		})
	}
}

// BenchmarkSetAgentsUnchanged measures a publish with identical data.
func BenchmarkSetAgentsUnchanged(b *testing.B) {
	for _, n := range []int{6, 100} {
		b.Run(fmt.Sprintf("n%d", n), func(b *testing.B) {
			m := benchModel(n)
			agents := benchAgents(n)
			b.ReportAllocs()
			for range b.N {
				m.SetAgents(agents)
			}
		})
	}
}
