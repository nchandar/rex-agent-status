package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nchandar/rex-agent-status/internal/obs"
)

// TestRecoveredPanicShowsBanner proves a panic in a worker goroutine becomes a
// visible one-line notice on the next message, without stopping the pane.
func TestRecoveredPanicShowsBanner(t *testing.T) {
	m := newModel(t, &fakeSource{}, nil)
	obs.Recovered("obs.test", "boom")
	next, _ := update(t, m, tea.KeyPressMsg{Code: 'j', Text: "j"})
	text := ansi.Strip(next.View().Content)
	if !strings.Contains(text, "recovered a panic in obs.test") {
		t.Fatalf("banner missing from the view:\n%s", text)
	}
}
