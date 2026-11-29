package app

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/obs"
	"github.com/nchandar/rex-agent-status/internal/rex"
	"github.com/nchandar/rex-agent-status/internal/theme"
)

// panicStream closes its channel from a goroutine that panics, the same shape
// as a rex.watch panic: obs.Recover logs it and defer close ends the stream.
type panicStream struct {
	fakeSource
}

func (p *panicStream) Watch(context.Context) <-chan rex.Event {
	p.mu.Lock()
	p.watched++
	p.mu.Unlock()
	ch := make(chan rex.Event)
	go func() {
		defer close(ch)
		defer obs.Recover("rex.watch")
		panic("stream boom")
	}()
	return ch
}

// TestPanickingStreamRestartsThenBanners proves a stream that dies from a
// recovered panic is reopened a bounded number of times, then the pane says it
// is refresh-only instead of going quiet.
func TestPanickingStreamRestartsThenBanners(t *testing.T) {
	src := &panicStream{}
	m := New(Config{
		Source:     src,
		Session:    "session:a",
		Scope:      model.ScopeSession,
		Palette:    theme.Mocha,
		Refresh:    time.Hour,
		MinBackoff: time.Millisecond,
		MaxBackoff: time.Millisecond,
	})
	m = sizeModel(t, m)
	t.Cleanup(m.Stop)

	msgs := drain(t, m.Init())
	if _, ok := find[streamClosedMsg](msgs); !ok {
		t.Fatalf("panicking stream did not close: %v", msgs)
	}
	if src.watched != 1 {
		t.Fatalf("watched %d times after Init, want 1", src.watched)
	}

	for attempt := 1; attempt <= 3; attempt++ {
		var cmd tea.Cmd
		m, cmd = update(t, m, streamClosedMsg{})
		if cmd == nil {
			t.Fatalf("close %d scheduled no restart", attempt)
		}
		restart, ok := find[streamRestartMsg](drain(t, cmd))
		if !ok {
			t.Fatalf("close %d did not tick a restart", attempt)
		}
		m, cmd = update(t, m, restart)
		if cmd == nil {
			t.Fatalf("restart %d did not wait for events", attempt)
		}
		if src.watched != attempt+1 {
			t.Fatalf("after restart %d watched %d times", attempt, src.watched)
		}
	}

	m, cmd := update(t, m, streamClosedMsg{})
	if cmd != nil {
		t.Fatal("restarted past the three-in-five-minutes budget")
	}
	if src.watched != 4 {
		t.Fatalf("watched %d times, want 4", src.watched)
	}
	text := ansi.Strip(m.View().Content)
	if !strings.Contains(text, "event stream stopped; refresh only") {
		t.Fatalf("persistent banner missing:\n%s", text)
	}
	m, _ = update(t, m, tea.KeyPressMsg{Code: 'j', Text: "j"})
	if text = ansi.Strip(m.View().Content); !strings.Contains(text, "event stream stopped; refresh only") {
		t.Fatalf("banner did not persist:\n%s", text)
	}
	m, _ = update(t, m, snapshotMsg{})
	if text = ansi.Strip(m.View().Content); !strings.Contains(text, "event stream stopped; refresh only") {
		t.Fatalf("a successful refresh cleared the stop banner:\n%s", text)
	}
}
