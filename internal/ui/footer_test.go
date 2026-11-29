package ui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/theme"
)

// The double-click hint fits at 80 columns; narrower panes keep "enter jump".
func TestFooterDoubleClickHint(t *testing.T) {
	wide := newTestModel(t, fixtureAgents(), 80)
	got := ansi.Strip(wide.View().Content)
	if !strings.Contains(got, "dbl-click or enter jump") {
		t.Fatalf("80-column footer missing the double-click hint: %q", got)
	}
	for i, line := range strings.Split(got, "\n") {
		if ansi.StringWidth(line) > 80 {
			t.Fatalf("line %d overflows 80 columns: %q", i, line)
		}
	}
	justNarrow := newTestModel(t, fixtureAgents(), 79)
	if got := ansi.Strip(justNarrow.View().Content); strings.Contains(got, "dbl-click") || !strings.Contains(got, "enter jump") {
		t.Fatalf("79-column footer should keep the short hint: %q", got)
	}
}

// The scope note must never touch the key hints: keep at least three cells of
// gap, or drop the note.
func TestFooterScopeNoteKeepsAGapFromTheHints(t *testing.T) {
	for _, scope := range []model.Scope{model.ScopeSession, model.ScopeAll} {
		for w := 60; w <= 160; w++ {
			m := New(fixtureAgents(), "s-dev", theme.Mocha)
			next, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: 24})
			m = next.(Model)
			if scope == model.ScopeAll {
				next, _ = m.Update(tea.KeyPressMsg{Code: 'a'})
				m = next.(Model)
			}
			lines := strings.Split(ansi.Strip(m.View().Content), "\n")
			var foot string
			for _, l := range lines {
				if strings.Contains(l, "quit") {
					foot = l
				}
			}
			if i := strings.Index(foot, "scope:"); i >= 0 {
				before := strings.TrimRight(foot[:i], " ")
				gap := len(foot[:i]) - len(before)
				if gap < 3 {
					t.Fatalf("width %d scope %v: gap %d between hints and scope note: %q", w, scope, gap, foot)
				}
			}
		}
	}
}
