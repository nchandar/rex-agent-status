package ui

import (
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

// clickClock keeps click timing deterministic so the window tests never sleep.
type clickClock struct{ at time.Time }

func (c *clickClock) now() time.Time          { return c.at }
func (c *clickClock) advance(d time.Duration) { c.at = c.at.Add(d) }

func modelWithClock(t *testing.T) (Model, *clickClock) {
	t.Helper()
	m := newTestModel(t, fixtureAgents(), 64)
	c := &clickClock{at: time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)}
	m.now = c.now
	return m, c
}

// jumpedID names the agent a jump command targets, empty when there is none.
func jumpedID(t *testing.T, cmd tea.Cmd) string {
	t.Helper()
	if cmd == nil {
		return ""
	}
	msg, ok := cmd().(JumpMsg)
	if !ok {
		t.Fatalf("command produced %T, want JumpMsg", cmd())
	}
	return msg.Agent.ID
}

func TestSingleClickSelectsWithoutJump(t *testing.T) {
	m, _ := modelWithClock(t)
	y := rowY(t, m, "spawn rex backend")
	m, cmd := clickAt(m, 3, y, tea.MouseLeft)
	if cmd != nil {
		t.Fatalf("single click emitted %#v, want no jump", cmd())
	}
	if m.sel != 1 {
		t.Fatalf("single click selected %d, want 1", m.sel)
	}
}

func TestDoubleClickWithinWindowJumps(t *testing.T) {
	m, _ := modelWithClock(t)
	y := rowY(t, m, "spawn rex backend")
	m, cmd := clickAt(m, 3, y, tea.MouseLeft)
	if cmd != nil {
		t.Fatalf("first click jumped: %#v", cmd())
	}
	_, cmd = clickAt(m, 3, y, tea.MouseLeft)
	if got := jumpedID(t, cmd); got != "01a2247b-1c74" {
		t.Fatalf("double click jumped to %q, want the codex block", got)
	}
}

func TestSecondClickOnAnotherCardDoesNotJump(t *testing.T) {
	m, _ := modelWithClock(t)
	m, cmd := clickAt(m, 3, rowY(t, m, "build slice 1"), tea.MouseLeft)
	if cmd != nil {
		t.Fatalf("first click jumped: %#v", cmd())
	}
	m, cmd = clickAt(m, 3, rowY(t, m, "spawn rex backend"), tea.MouseLeft)
	if cmd != nil {
		t.Fatalf("second click on another card jumped: %#v", cmd())
	}
	if m.sel != 1 {
		t.Fatalf("second click selected %d, want the new card 1", m.sel)
	}
}

func TestSecondClickAfterWindowDoesNotJump(t *testing.T) {
	m, clock := modelWithClock(t)
	y := rowY(t, m, "spawn rex backend")
	m, _ = clickAt(m, 3, y, tea.MouseLeft)
	clock.advance(doubleClickWindow + time.Millisecond)
	_, cmd := clickAt(m, 3, y, tea.MouseLeft)
	if cmd != nil {
		t.Fatalf("slow second click jumped: %#v", cmd())
	}
}

func TestThirdClickAfterJumpDoesNotJump(t *testing.T) {
	m, _ := modelWithClock(t)
	y := rowY(t, m, "spawn rex backend")
	m, _ = clickAt(m, 3, y, tea.MouseLeft)
	m, cmd := clickAt(m, 3, y, tea.MouseLeft)
	if got := jumpedID(t, cmd); got != "01a2247b-1c74" {
		t.Fatalf("double click jumped to %q", got)
	}
	_, cmd = clickAt(m, 3, y, tea.MouseLeft)
	if cmd != nil {
		t.Fatalf("third click jumped again: %#v", cmd())
	}
}

// Rex consumes the press of the first click on an unfocused pane, so that
// release counts as the first click of the pair.
func TestReleaseOnlyThenClickJumps(t *testing.T) {
	m, _ := modelWithClock(t)
	y := rowY(t, m, "spawn rex backend")
	next, cmd := m.Update(tea.MouseReleaseMsg{X: 3, Y: y, Button: tea.MouseLeft})
	m = next.(Model)
	if cmd != nil {
		t.Fatalf("release-only click jumped: %#v", cmd())
	}
	if m.sel != 1 {
		t.Fatalf("release-only click selected %d, want 1", m.sel)
	}
	m, cmd = clickAt(m, 3, y, tea.MouseLeft)
	if got := jumpedID(t, cmd); got != "01a2247b-1c74" {
		t.Fatalf("release then click jumped to %q", got)
	}
}

func TestDragThenClickDoesNotJump(t *testing.T) {
	m, _ := modelWithClock(t)
	y := rowY(t, m, "spawn rex backend")
	next, _ := m.Update(tea.MouseClickMsg{X: 3, Y: y, Button: tea.MouseLeft})
	next, _ = next.(Model).Update(tea.MouseMotionMsg{X: 9, Y: y, Button: tea.MouseLeft})
	next, cmd := next.(Model).Update(tea.MouseReleaseMsg{X: 12, Y: y, Button: tea.MouseLeft})
	m = next.(Model)
	if cmd != nil {
		t.Fatalf("drag jumped: %#v", cmd())
	}
	m, cmd = clickAt(m, 3, y, tea.MouseLeft)
	if cmd != nil {
		t.Fatalf("click after a drag jumped: %#v", cmd())
	}
	if m.sel != 1 {
		t.Fatalf("click after a drag selected %d, want 1", m.sel)
	}
}
