package ui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/theme"
)

func quietAgent(id, session, title string) model.Agent {
	return model.Agent{ID: id, SessionID: "s-" + session, Session: session, WindowLabel: title, Title: title, Harness: "pi", State: model.Idle, Cwd: "~/dev-kit", Turns: 0, CtxPct: 50, TokensIn: 10, TokensOut: 2, Cache: model.NA}
}

func blankLine(l Line) bool { return strings.TrimSpace(ansi.Strip(l.Text)) == "" }

// TestCardsKeepNoGapBetweenThem is the light-spacing rule: cards in the list
// stay adjacent even when the viewport has spare rows.
func TestCardsKeepNoGapBetweenThem(t *testing.T) {
	list := []model.Agent{quietAgent("a", "dev-kit", "first"), quietAgent("b", "dev-kit", "second")}
	o := Options{Palette: theme.Mocha}
	lines, _ := listColumn(60, 20, list, 0, 0, false, nil, o)
	for i := 1; i < len(lines); i++ {
		top := strings.ContainsAny(ansi.Strip(lines[i].Text), "╭┏")
		bottom := strings.ContainsAny(ansi.Strip(lines[i-1].Text), "╰┗")
		if top && bottom {
			return
		}
	}
	t.Fatalf("cards are separated:\n%s", text(lines))
}

// TestSelectedCardGetsOneRowAboveWhenSpaceAllows is the only card gap: one
// blank row before the selected card.
func TestSelectedCardGetsOneRowAboveWhenSpaceAllows(t *testing.T) {
	list := []model.Agent{quietAgent("a", "dev-kit", "first"), quietAgent("b", "dev-kit", "second")}
	o := Options{Palette: theme.Mocha}
	lines, _ := listColumn(60, 20, list, 1, 0, false, nil, o)
	for i := 1; i < len(lines); i++ {
		if strings.ContainsAny(ansi.Strip(lines[i].Text), "┏") {
			if !blankLine(lines[i-1]) {
				t.Fatalf("selected card has no breathing room:\n%s", text(lines))
			}
			return
		}
	}
	t.Fatalf("selected card not drawn:\n%s", text(lines))
}

// TestSelectedCardGetsNoExtraRowWhenSpaceIsShort keeps both cards visible at
// 80x24 and 48 columns.
func TestSelectedCardGetsNoExtraRowWhenSpaceIsShort(t *testing.T) {
	list := []model.Agent{quietAgent("a", "dev-kit", "first"), quietAgent("b", "dev-kit", "second")}
	o := Options{Palette: theme.Mocha}
	lines, _ := listColumn(60, 8, list, 1, 0, false, nil, o)
	for i := 1; i < len(lines); i++ {
		if strings.ContainsAny(ansi.Strip(lines[i].Text), "┏") {
			if blankLine(lines[i-1]) {
				t.Fatalf("short pane still added breathing room:\n%s", text(lines))
			}
			return
		}
	}
	t.Fatalf("selected card not drawn:\n%s", text(lines))
}

func text(lines []Line) string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = ansi.Strip(l.Text)
	}
	return strings.Join(out, "\n")
}

// TestBoardCardsStayAdjacent keeps the board as dense as the compact list.
func TestBoardCardsStayAdjacent(t *testing.T) {
	a := quietAgent("a", "dev-kit", "first")
	a.State = model.Blocked
	b := quietAgent("b", "dev-kit", "second")
	b.State = model.Blocked
	o := Options{Width: 140, Height: 42, Scope: model.ScopeAll, Palette: theme.Mocha, Layout: LayoutBoard}
	lines := plain(t, Render([]model.Agent{a, b}, o))
	for i, l := range lines {
		if !strings.Contains(l, "dev-kit · second") {
			continue
		}
		if i < 2 {
			t.Fatalf("second card has no card above it:\n%s", strings.Join(lines, "\n"))
		}
		if !strings.ContainsAny(lines[i-1], "╭┏") || !strings.ContainsAny(lines[i-2], "╰┗") {
			t.Fatalf("board cards are separated:\n%s", strings.Join(lines, "\n"))
		}
		return
	}
	t.Fatalf("second board card not drawn:\n%s", strings.Join(lines, "\n"))
}

// TestBoardKeepsTheRightInnerMargin catches the column border touching the
// outer frame on the XL board.
func TestBoardKeepsTheRightInnerMargin(t *testing.T) {
	o := Options{Width: 140, Height: 42, Scope: model.ScopeAll, Palette: theme.Mocha, Layout: LayoutBoard}
	lines := plain(t, Render(fixtureAgents(), o))
	for i, l := range lines[1 : len(lines)-1] {
		if !strings.HasSuffix(l, " │") {
			t.Fatalf("row %d has no right margin: %q", i+1, l)
		}
		for _, touch := range []string{"╮│", "╯│", "┓│", "┛│", "─│"} {
			if strings.Contains(l, touch) {
				t.Fatalf("row %d touches the frame with %q: %q", i+1, touch, l)
			}
		}
	}
}

// TestSideKeepsTheRightInnerMargin stops the detail card touching the frame.
func TestSideKeepsTheRightInnerMargin(t *testing.T) {
	o := Options{Width: 100, Height: 30, Scope: model.ScopeAll, Palette: theme.Mocha, Layout: LayoutSide}
	lines := plain(t, Render(fixtureAgents(), o))
	for i, l := range lines[1 : len(lines)-1] {
		if !strings.HasSuffix(l, " │") || strings.Contains(l, "││") {
			t.Fatalf("row %d touches the right frame: %q", i+1, l)
		}
	}
}

// TestHeaderCountsUseSymbolsWhenWordsDoNotFit covers the missing counts row at
// 80 columns: symbols win before the row is dropped.
func TestHeaderCountsUseSymbolsWhenWordsDoNotFit(t *testing.T) {
	o := Options{Width: 80, Height: 24, Scope: model.ScopeAll, Palette: theme.Mocha}
	lines := plain(t, Render(fixtureAgents(), o))
	if !strings.Contains(lines[1], "● 1") || !strings.Contains(lines[1], "○ 1") {
		t.Fatalf("80-column header has no symbol counts: %q", lines[1])
	}
	if strings.Contains(lines[1], "blocked") || strings.Contains(lines[1], "working") {
		t.Fatalf("80-column header drew words that do not fit: %q", lines[1])
	}
	wide := Options{Width: 140, Height: 42, Scope: model.ScopeAll, Palette: theme.Mocha, Layout: LayoutBoard}
	wideLines := plain(t, Render(fixtureAgents(), wide))
	if !strings.Contains(wideLines[1], "blocked") {
		t.Fatalf("140-column header dropped the words: %q", wideLines[1])
	}
}

// TestCountsRowKeepsOneInnerMargin stops the extra column the narrow pane had.
func TestCountsRowKeepsOneInnerMargin(t *testing.T) {
	o := Options{Width: 34, Height: 34, Scope: model.ScopeAll, Palette: theme.Mocha}
	lines := plain(t, Render(fixtureAgents(), o))
	found := false
	for _, l := range lines {
		if strings.Contains(l, "● 1") {
			found = true
			if !strings.HasPrefix(l, "│ ● 1") {
				t.Fatalf("counts row has a second margin: %q", l)
			}
		}
	}
	if !found {
		t.Fatal("no counts row at 34 columns")
	}
}

// TestLabelColumnsShareOneStart locks the accordion and detail labels to one
// padded column so every value starts at the same cell.
func TestLabelColumnsShareOneStart(t *testing.T) {
	a := cardAgent()
	a.Cwd = "~/dev-kit"
	a.Branch = "feat/agent-status"
	a.Effort = "high"
	o := opts(80)
	check := func(name string, rows []string, labels map[string]string) {
		t.Helper()
		starts := map[int]bool{}
		for _, l := range rows {
			line := ansi.Strip(l)
			for label, value := range labels {
				if !strings.Contains(line, label) {
					continue
				}
				at := strings.Index(line, value)
				if at < 0 {
					t.Fatalf("%s: %q missing on %q", name, value, line)
				}
				starts[at] = true
			}
		}
		if len(starts) != 1 {
			t.Fatalf("%s: values start at %v, want one column", name, starts)
		}
	}
	check("accordion", cardLines(76, a, false, true, false, false, o), map[string]string{
		"tokens": "10 in", "cwd": "~/dev-kit", "branch": "feat/agent-status",
	})
	check("detail", detailLines(76, 40, a, o), map[string]string{
		"effort": "high", "tokens": "10 in", "cwd": "~/dev-kit", "branch": "feat/agent-status",
	})
}
