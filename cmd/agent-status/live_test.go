package main

import (
	"bytes"
	"io"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/obs"
)

func TestLiveAllFlagAndScope(t *testing.T) {
	err := runLive([]string{"--all", "--invalid"}, false, io.Discard, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "-invalid") {
		t.Fatalf("runLive did not accept --all: %v", err)
	}

	for _, tc := range []struct {
		name    string
		all     bool
		scope   model.Scope
		session string
		want    model.Scope
	}{
		{"default session", false, model.ScopeSession, "session:a", model.ScopeSession},
		{"configured all", false, model.ScopeAll, "session:a", model.ScopeAll},
		{"flag overrides session", true, model.ScopeSession, "session:a", model.ScopeAll},
		{"no session", false, model.ScopeSession, "", model.ScopeAll},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := liveScope(tc.all, tc.scope, tc.session); got != tc.want {
				t.Fatalf("liveScope = %v, want %v", got, tc.want)
			}
		})
	}
}

// panicModel panics from Update, the path Bubble Tea recovers itself, so only
// the Run return tells the app that it happened.
type panicModel struct{}

func (panicModel) Init() tea.Cmd { return nil }

func (panicModel) Update(tea.Msg) (tea.Model, tea.Cmd) {
	panic("boom \x1b[31mhostile")
}

func (panicModel) View() tea.View { return tea.NewView("") }

// TestRunProgramLogsUpdatePanic proves a panic inside Update is counted, logged
// with a sanitized value and reported as the one-line doctor hint.
func TestRunProgramLogsUpdatePanic(t *testing.T) {
	var buf bytes.Buffer
	obs.ResetForTest(&buf, obs.LevelDebug)
	t.Cleanup(obs.Reset)
	before := obs.Counters.Panics.Load()

	prog := tea.NewProgram(panicModel{},
		tea.WithInput(strings.NewReader("")),
		tea.WithOutput(io.Discard),
		tea.WithoutSignalHandler(),
		tea.WithWindowSize(20, 5))
	err := runProgram(prog)
	if err == nil || !strings.Contains(err.Error(), "agent-status doctor --report") {
		t.Fatalf("runProgram error = %v, want the doctor hint", err)
	}
	if got := obs.Counters.Panics.Load() - before; got != 1 {
		t.Fatalf("panic count rose by %d, want 1", got)
	}
	out := buf.String()
	if !strings.Contains(out, "panic recovered") || !strings.Contains(out, "where=ui") {
		t.Fatalf("Update panic not logged: %q", out)
	}
	if strings.Contains(out, "\x1b") {
		t.Fatalf("panic log kept a control character: %q", out)
	}
}
