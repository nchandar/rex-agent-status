package ui

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/theme"
	"github.com/nchandar/rex-agent-status/internal/ui/components"
)

var update = flag.Bool("update", false, "rewrite golden files")

func fixtureAgents() []model.Agent {
	return []model.Agent{
		{ID: "01a2248b-0507", SessionID: "s-dev", Session: "dev-kit", Tab: "build slice 1", Harness: "claude", Model: "sonnet-5-5", Effort: "high", State: model.Blocked, Kind: "permission", Age: 18 * time.Minute, Turns: 14, CtxPct: 78, TokensIn: 412000, TokensOut: 38000, Cache: 1900000, Doing: "Needs approval: run go test ./...", Cwd: "~/dev-kit", Branch: "feat/agent-status", History: []model.Transition{{State: model.Blocked, Ago: 0}, {State: model.Working, Ago: 2 * time.Minute}, {State: model.Idle, Ago: 6 * time.Minute}}},
		{ID: "01a2247b-1c74", SessionID: "s-dev", Session: "dev-kit", Tab: "spawn rex backend", Harness: "codex", Model: "gpt-5.6-terra", Effort: "medium", State: model.Working, Age: 7 * time.Minute, Turns: 5, CtxPct: 41, TokensIn: 188000, TokensOut: 21000, Cache: 640000, Cwd: "~/dev-kit", Branch: "main", History: []model.Transition{{State: model.Working, Ago: 7 * time.Minute}, {State: model.Idle, Ago: 9 * time.Minute}, {State: model.Working, Ago: 14 * time.Minute}}},
		{ID: "01a2243c-75bd", SessionID: "s-dev", Session: "dev-kit", Tab: "Window 4458de3f", WindowLabel: "Window 4458de3f", Title: "Herder plugin research and plan for Rex", Harness: "opencode", Model: "gpt-5.5", State: model.Working, Age: 3 * time.Minute, Turns: 3, CtxPct: 23, Approx: true, TokensIn: 96000, TokensOut: 9000, Cache: 210000, Doing: "Reading rexboard docs/agent-status.md", Cwd: "~/dev-kit", Branch: "main", History: []model.Transition{{State: model.Working, Ago: 3 * time.Minute}, {State: model.Idle, Ago: 4 * time.Minute}}},
		{ID: "01a22445-00f7", SessionID: "s-viewy", Session: "viewy", Tab: "try layout", Harness: "pi", State: model.Idle, Age: 41 * time.Minute, Turns: 9, CtxPct: 9, TokensIn: 30000, TokensOut: 4000, Cache: model.NA, Doing: "Waiting for input", Cwd: "~/git-projects/viewy", Branch: "wip/layout"},
		{ID: "01a2247b-2c07", SessionID: "s-viewy", Session: "viewy", Tab: "fix login bug", Harness: "claude", Model: "opus-5-5", Effort: "max", State: model.Done, Age: time.Hour, Turns: 31, CtxPct: 64, TokensIn: 1100000, TokensOut: 88000, Cache: 4200000, Doing: "Finished: 3 files changed, tests green", Cwd: "~/git-projects/viewy", Branch: "fix/login"},
		{ID: "01a1d828-363d", SessionID: "s-blog", Session: "blog", Tab: "draft post", Harness: "codex", Model: "gpt-5.6-terra", Effort: "high", State: model.Error, Age: 2 * time.Hour, Turns: 22, CtxPct: 88, TokensIn: 930000, TokensOut: 61000, Cache: 2800000, Doing: "Rate limited, retry in 4m", Cwd: "~/git-projects/blog", Branch: "draft/post-3"},
	}
}

func opts(width int) Options {
	return Options{Width: width, Height: 24, Scope: model.ScopeSession, CurrentSession: "s-dev", CurrentSessionLabel: "dev-kit", Palette: theme.Mocha}
}

func plain(t *testing.T, f Frame) []string {
	t.Helper()
	lines := strings.Split(ansi.Strip(f.String()), "\n")
	for i, l := range lines {
		if strings.ContainsAny(l, "\x1b\x07\x00") {
			t.Fatalf("line %d carries a control character: %q", i, l)
		}
	}
	return lines
}

// lineHasAgent reports whether a hit on the line targets the agent.
func lineHasAgent(l Line, agent int) bool {
	for _, h := range l.Hits {
		if h.Agent == agent {
			return true
		}
	}
	return false
}

// TestRenderAllocsFollowVisibleRows guards P3: a 500-agent list must cost the
// cards on screen, not one card per agent. The old renderer allocated about
// 125k objects at this size; visible-only stays an order of magnitude below.
func TestRenderAllocsFollowVisibleRows(t *testing.T) {
	agents := manyAgents(500)
	o := Options{Width: 80, Height: 24, Scope: model.ScopeAll, Palette: theme.Mocha}
	_ = Render(agents, o)
	if allocs := testing.AllocsPerRun(5, func() { _ = Render(agents, o) }); allocs > 20000 {
		t.Fatalf("Render allocates %.0f objects for 500 agents, want the visible rows only", allocs)
	}
}

func TestRenderFitsWidthExactly(t *testing.T) {
	for _, width := range []int{28, 34, 64, 81, 100, 132} {
		for sel := 0; sel < 6; sel++ {
			o := opts(width)
			o.Height = 30
			o.Selected = sel
			o.Scope = model.ScopeAll
			f := Render(fixtureAgents(), o)
			if len(f.Lines) != 30 {
				t.Fatalf("width %d sel %d has %d lines, want 30", width, sel, len(f.Lines))
			}
			for i, l := range f.Lines {
				if got := ansi.StringWidth(l.Text); got != width {
					t.Fatalf("width %d sel %d line %d is %d cells: %q", width, sel, i, got, ansi.Strip(l.Text))
				}
			}
		}
	}
}

// TestHeaderAndFooterKeepAFrameMargin keeps text off the outer border: one
// blank column on each side of every header, rule and footer row.
func TestHeaderAndFooterKeepAFrameMargin(t *testing.T) {
	for _, size := range [][2]int{{34, 34}, {48, 36}, {80, 24}, {100, 30}, {140, 42}} {
		o := Options{Width: size[0], Height: size[1], Scope: model.ScopeAll, Palette: theme.Mocha}
		lines := plain(t, Render(fixtureAgents(), o))
		header, footerRule, footer := -1, -1, size[1]-2
		for i, l := range lines {
			if strings.Contains(l, "agents · session:") {
				header = i
			}
		}
		footerRule = footer - 1
		if header < 0 {
			t.Fatalf("%dx%d: no header row", size[0], size[1])
		}
		for _, i := range []int{header, header + 1, footerRule} {
			l := lines[i]
			if !strings.HasPrefix(l, "│ ") || !strings.HasSuffix(l, " │") {
				t.Fatalf("%dx%d: row %d touches the frame: %q", size[0], size[1], i, l)
			}
		}
		if l := lines[footer]; !strings.HasPrefix(l, "│ ") || !strings.HasSuffix(l, " │") {
			t.Fatalf("%dx%d: footer touches the frame: %q", size[0], size[1], l)
		}
	}
}

func TestSortOrder(t *testing.T) {
	o := opts(132)
	o.Scope = model.ScopeAll
	got := Visible(fixtureAgents(), o)
	want := []model.State{model.Blocked, model.Error, model.Done, model.Working, model.Working, model.Idle}
	if len(got) != len(want) {
		t.Fatalf("got %d agents, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i].State != want[i] {
			t.Fatalf("row %d is %s, want %s", i, got[i].State, want[i])
		}
	}
}

func TestScopeFilter(t *testing.T) {
	o := opts(64)
	if n := len(Visible(fixtureAgents(), o)); n != 3 {
		t.Fatalf("session scope has %d agents, want 3", n)
	}
	o.Scope = model.ScopeAll
	if n := len(Visible(fixtureAgents(), o)); n != 6 {
		t.Fatalf("all scope has %d agents, want 6", n)
	}

	session := ansi.Strip(Render(fixtureAgents(), opts(64)).String())
	if !strings.Contains(session, "build slice 1") || strings.Contains(session, "fix login bug") {
		t.Fatalf("session scope drew the wrong rows: %q", session)
	}
	allOpts := opts(64)
	allOpts.Height = 60
	allOpts.Scope = model.ScopeAll
	all := ansi.Strip(Render(fixtureAgents(), allOpts).String())
	if !strings.Contains(all, "build slice 1") || !strings.Contains(all, "fix login bug") || !strings.Contains(all, "viewy") {
		t.Fatalf("all scope missed cross-session rows: %q", all)
	}
}

func TestUnknownValuesDrawDash(t *testing.T) {
	a := model.Agent{SessionID: "s-dev", Session: "dev-kit", Tab: "no data", Harness: "pi", State: model.Unknown, Age: time.Minute, Turns: model.NA, CtxPct: model.NA, TokensIn: model.NA, TokensOut: model.NA, Cache: model.NA}
	o := opts(132)
	o.Height = 34
	o.Selected = 0
	text := ansi.Strip(Render([]model.Agent{a}, o).String())
	for _, want := range []string{"- in · - out", "cache"} {
		if !strings.Contains(text, want) {
			t.Fatalf("missing %q in:\n%s", want, text)
		}
	}
	ctx := detailLine(text, "context")
	if ctx == "" || strings.Contains(ctx, "%") || strings.ContainsAny(ctx, "0123456789") {
		t.Fatalf("unknown context drew a number: %q", ctx)
	}
	cache := detailLine(text, "cache")
	if cache == "" || strings.ContainsAny(cache, "0123456789") {
		t.Fatalf("unknown cache drew a number: %q", cache)
	}
}

func TestHostileTextNeverReachesOutput(t *testing.T) {
	a := model.Agent{SessionID: "s-dev", Session: "dev-kit", Tab: "\x1b[31mEVIL\x1b[0m\x07", Harness: "claude\x1b]0;title\x07", State: model.Blocked, Age: time.Minute, Turns: 1, CtxPct: 50, Doing: "\x1b]0;title\x07do\x1b[2Jne\x00"}
	for _, width := range []int{34, 64, 132} {
		o := opts(width)
		o.Selected = 0
		for _, l := range plain(t, Render([]model.Agent{a}, o)) {
			if strings.Contains(l, "\x1b") || strings.Contains(l, "\x07") || strings.Contains(l, "\x00") {
				t.Fatalf("hostile text reached width %d output: %q", width, l)
			}
		}
		out := ansi.Strip(Render([]model.Agent{a}, o).String())
		if !strings.Contains(out, "EVIL") {
			t.Fatalf("sanitize dropped the visible text at width %d: %q", width, out)
		}
		if width > 40 && !strings.Contains(out, "done") {
			t.Fatalf("sanitize dropped the visible doing text at width %d: %q", width, out)
		}
	}
}

// TestHugeFieldsRenderStaysFast keeps one hostile frame bounded: every text
// field is 10 MB, and clipping happens before the sanitize regex runs.
func TestHugeFieldsRenderStaysFast(t *testing.T) {
	huge := strings.Repeat("x\x1b[31m ", 2_500_000) // 10 MB
	agents := make([]model.Agent, 10)
	for i := range agents {
		agents[i] = model.Agent{
			ID: "a", SessionID: "s-dev", State: model.Working, Age: time.Minute,
			Turns: 1, CtxPct: 50, TokensIn: 1, TokensOut: 1, Cache: 1,
			Session: huge, Tab: huge, Harness: huge, Model: huge,
			Branch: huge, Cwd: huge, Doing: huge, Kind: huge,
		}
	}
	o := Options{Width: 150, Height: 50, Scope: model.ScopeAll, Selected: 0, Palette: theme.Mocha, Query: huge}
	best := time.Hour
	for range 3 {
		start := time.Now()
		f := Render(agents, o)
		if d := time.Since(start); d < best {
			best = d
		}
		if len(f.Lines) != o.Height {
			t.Fatalf("frame has %d lines, want %d", len(f.Lines), o.Height)
		}
	}
	budget := 50 * time.Millisecond * raceSlowdown
	if best > budget {
		t.Fatalf("10 MB fields took %v to render, want under %v", best, budget)
	}
}

func detailLine(text, label string) string {
	for _, l := range strings.Split(text, "\n") {
		if strings.Contains(l, "│ "+label) {
			return l
		}
	}
	return ""
}

func TestSelectionUsesHeavyBorder(t *testing.T) {
	o := opts(64)
	o.Selected = 1
	f := Render(fixtureAgents(), o)
	heavy := 0
	for _, l := range f.Lines {
		if strings.Contains(ansi.Strip(l.Text), "┏") || strings.Contains(ansi.Strip(l.Text), "┗") {
			heavy++
		}
		if strings.Contains(l.Text, "\x1b[48;2;49;50;68") {
			t.Fatalf("selected card still paints a row background: %q", l.Text)
		}
	}
	if heavy == 0 {
		t.Fatal("selected card has no heavy border")
	}
}

func TestChipsUseHarnessColour(t *testing.T) {
	o := opts(64)
	o.Height = 60
	o.Scope = model.ScopeAll
	raw := Render(fixtureAgents(), o).String()
	for harness, want := range map[string]string{
		"claude":   "48;2;250;179;135",
		"codex":    "48;2;166;227;161",
		"opencode": "48;2;137;180;250",
		"pi":       "48;2;203;166;247",
	} {
		if !strings.Contains(raw, want) {
			t.Fatalf("%s chip is missing background %s", harness, want)
		}
	}
}

func TestUnknownHarnessGetsNeutralChip(t *testing.T) {
	a := model.Agent{SessionID: "s-dev", Session: "dev-kit", Tab: "new tool", Harness: "gemini-cli", State: model.Idle, Turns: model.NA, CtxPct: model.NA, TokensIn: model.NA, TokensOut: model.NA, Cache: model.NA}
	raw := Render([]model.Agent{a}, opts(64)).String()
	if !strings.Contains(raw, "48;2;49;50;68") {
		t.Fatalf("unknown harness did not use the neutral chip: %q", raw)
	}
	if !strings.Contains(ansi.Strip(raw), "gemini-") {
		t.Fatalf("unknown harness name was dropped: %q", ansi.Strip(raw))
	}
}

func TestContextLevel(t *testing.T) {
	cases := []struct {
		pct  int
		want components.Level
	}{{0, components.LevelOK}, {59, components.LevelOK}, {60, components.LevelWarn}, {84, components.LevelWarn}, {85, components.LevelHot}, {100, components.LevelHot}}
	for _, c := range cases {
		if got := components.ContextLevel(c.pct); got != c.want {
			t.Fatalf("%d%% is %v, want %v", c.pct, got, c.want)
		}
	}
	if got := components.ContextLevel(model.NA); got != components.LevelNone {
		t.Fatalf("NA pct is %v, want LevelNone", got)
	}
}

func TestTitleShowsSessionLabel(t *testing.T) {
	o := opts(64)
	o.CurrentSessionLabel = "dev-kit"
	text := ansi.Strip(Render(fixtureAgents(), o).String())
	if !strings.Contains(text, "session: dev-kit") {
		t.Fatalf("title has no session label: %q", text)
	}
	if strings.Contains(text, "session: s-dev") {
		t.Fatalf("title still shows the session id: %q", text)
	}
}

func TestTitleFallsBackToSessionID(t *testing.T) {
	o := Options{Width: 64, Height: 24, Scope: model.ScopeSession, CurrentSession: "s-dev", Palette: theme.Mocha}
	if text := ansi.Strip(Render(fixtureAgents(), o).String()); !strings.Contains(text, "session: s-dev") {
		t.Fatalf("title lost the id fallback: %q", text)
	}
}

// TestCardWithoutDoingDropsTheSecondLine keeps the card short: only a real
// doing line earns the row, and the planner drops the same row.
func TestCardWithoutDoingDropsTheSecondLine(t *testing.T) {
	a := model.Agent{ID: "b", SessionID: "s-dev", Session: "dev-kit", Tab: "quiet", Harness: "pi", State: model.Idle, Cwd: "~/dev-kit", Turns: model.NA, CtxPct: model.NA, TokensIn: model.NA, TokensOut: model.NA, Cache: model.NA}
	o := opts(64)
	rows := cardLines(60, a, false, false, false, false, o)
	if body := ansi.Strip(strings.Join(rows, "\n")); strings.Contains(body, "~/dev-kit") {
		t.Fatalf("card without doing drew the cwd: %q", body)
	}
	if got := doingText(a); got != "" {
		t.Fatalf("doing text fell back to %q for an empty doing line", got)
	}
	withDoing := a
	withDoing.Doing = "reading docs"
	if got, want := len(cardLines(60, withDoing, false, false, false, false, o)), len(rows)+1; got != want {
		t.Fatalf("card with doing drew %d rows, want %d", got, want)
	}
	if got, want := cardRowCount(a, 60, false, false, false), len(rows); got != want {
		t.Fatalf("planner says %d rows, card draws %d", got, want)
	}
	if got, want := cardRowCount(withDoing, 60, false, false, false), len(rows)+1; got != want {
		t.Fatalf("planner says %d rows with doing, card draws %d", got, want)
	}
}

// TestSelectedCardShowsCwdOnce covers R11 and the first live capture: the
// doing line must not repeat the cwd the accordion or side detail shows.
func TestSelectedCardShowsCwdOnce(t *testing.T) {
	a := model.Agent{ID: "b", SessionID: "s-dev", Session: "dev-kit", Tab: "quiet", Harness: "claude", State: model.Working, Cwd: "~/dev-kit", Turns: model.NA, CtxPct: model.NA, TokensIn: model.NA, TokensOut: model.NA, Cache: model.NA}
	cases := []struct {
		name   string
		layout LayoutMode
		w, h   int
	}{
		{"accordion", LayoutStack, 64, 30},
		{"side", LayoutSide, 100, 30},
		{"board", LayoutBoard, 140, 42},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			o := Options{Width: c.w, Height: c.h, Scope: model.ScopeSession, CurrentSession: "s-dev", CurrentSessionLabel: "dev-kit", Palette: theme.Mocha, Layout: c.layout}
			text := ansi.Strip(Render([]model.Agent{a}, o).String())
			if n := strings.Count(text, "~/dev-kit"); n != 1 {
				t.Fatalf("cwd drawn %d times, want once:\n%s", n, text)
			}
		})
	}
}

func TestApproxContextCarriesTilde(t *testing.T) {
	a := model.Agent{ID: "b", SessionID: "s-dev", Tab: "working", Harness: "pi", State: model.Working, Turns: 2, CtxPct: 41, Approx: true, TokensIn: 10, TokensOut: 2, Cache: model.NA}
	for _, width := range []int{34, 64, 132} {
		if text := ansi.Strip(Render([]model.Agent{a}, opts(width)).String()); !strings.Contains(text, "41%~") {
			t.Fatalf("width %d has no approx marker: %q", width, text)
		}
	}
	a.Approx = false
	if text := ansi.Strip(Render([]model.Agent{a}, opts(132)).String()); strings.Contains(text, "~") {
		t.Fatalf("exact context kept the approx marker: %q", text)
	}
}

func TestUnknownContextSaysNoUsageYet(t *testing.T) {
	a := model.Agent{ID: "b", SessionID: "s-dev", Tab: "quiet", Harness: "pi", State: model.Unknown, Approx: true, Turns: 0, CtxPct: model.NA, TokensIn: model.NA, TokensOut: model.NA, Cache: model.NA}
	text := ansi.Strip(Render([]model.Agent{a}, opts(64)).String())
	if strings.Contains(text, "~") {
		t.Fatalf("unknown context drew an approx marker: %q", text)
	}
	if strings.Contains(text, "0t") || strings.Contains(text, "-  0t") {
		t.Fatalf("unknown usage drew an empty counter: %q", text)
	}
	if !strings.Contains(text, "no usage yet") {
		t.Fatalf("unknown usage has no wording: %q", text)
	}
}

func TestCardStatsShowsTurnsOnlyWhenPositive(t *testing.T) {
	a := model.Agent{ID: "b", SessionID: "s-dev", Tab: "working", Harness: "pi", State: model.Working, Turns: 0, CtxPct: 50, TokensIn: 10, TokensOut: 2, Cache: model.NA}
	o := opts(80)
	rows := cardLines(76, a, false, false, false, false, o)
	stats := ansi.Strip(rows[2])
	if strings.Contains(stats, "0t") {
		t.Fatalf("zero turns drawn: %q", stats)
	}
	if !strings.Contains(stats, "50%") {
		t.Fatalf("known context lost: %q", stats)
	}
	a.Turns = 3
	rows = cardLines(76, a, false, false, false, false, o)
	if stats := ansi.Strip(rows[2]); !strings.Contains(stats, "3t") {
		t.Fatalf("positive turns dropped: %q", stats)
	}
}

func TestDetailContextUsesTheSameUnknownWording(t *testing.T) {
	a := model.Agent{ID: "b", SessionID: "s-dev", Session: "dev-kit", Tab: "quiet", Harness: "pi", State: model.Unknown, Turns: model.NA, CtxPct: model.NA, TokensIn: model.NA, TokensOut: model.NA, Cache: model.NA}
	body := ansi.Strip(strings.Join(detailLines(80, 40, a, opts(80)), "\n"))
	if !strings.Contains(body, "no usage yet") {
		t.Fatalf("detail context has no wording: %q", body)
	}
}

func TestGolden(t *testing.T) {
	cases := []struct {
		name   string
		width  int
		height int
		count  int
		layout LayoutMode
	}{
		{"xs_34x34", 34, 34, 6, LayoutAuto},
		{"s_48x36", 48, 36, 6, LayoutAuto},
		{"m_80x24", 80, 24, 3, LayoutAuto},
		{"l_100x30", 100, 30, 3, LayoutAuto},
		{"xl_140x42", 140, 42, 12, LayoutBoard},
		{"tall_110x64", 110, 64, 6, LayoutAuto},
	}
	for _, c := range cases {
		name := filepath.Join("testdata", "layout_"+c.name+".txt")
		o := Options{Width: c.width, Height: c.height, Scope: model.ScopeAll, CurrentSession: "s-dev", CurrentSessionLabel: "dev-kit", Palette: theme.Mocha, Layout: c.layout}
		got := strings.Join(plain(t, Render(fixtureAgents(), o)), "\n") + "\n"
		if *update {
			if err := os.MkdirAll("testdata", 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(name, []byte(got), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(name)
		if err != nil {
			t.Fatalf("read golden (run go test -run TestGolden -update): %v", err)
		}
		if got != string(want) {
			t.Fatalf("golden %s drifted:\n--- got ---\n%s\n--- want ---\n%s", name, got, want)
		}
	}
}
