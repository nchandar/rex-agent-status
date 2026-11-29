package rex

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/nchandar/rex-agent-status/internal/harness/lines"
	"github.com/nchandar/rex-agent-status/internal/obs"
)

// Event types Rex sends that change the agent list, plus the adapter's own.
const (
	EventBlockCreated         = "block_created"
	EventBlockClosed          = "block_closed"
	EventWindowLabelChanged   = "window_label_changed"
	EventSessionLabelChanged  = "session_label_changed"
	EventSessionCreated       = "session_created"
	EventSessionDestroyed     = "session_destroyed"
	EventProgramStatusChanged = "program_status_changed"
	EventProcessChanged       = "process_changed"
	// EventTitleChanged reports that a pane's terminal title, and so the name
	// the Rex tab strip shows, changed.
	EventTitleChanged = "title_changed"

	// EventPoll reports a successful fallback refresh.
	EventPoll = "poll"
	// EventStreamLost reports that the event stream ended and polling started.
	EventStreamLost = "stream_lost"
	// EventUnreachable carries a non-nil Err wrapping ErrUnreachable.
	EventUnreachable = "unreachable"
)

// Event is one change worth re-reading, or a transport failure.
type Event struct {
	Type      string
	SessionID string
	BlockID   string
	WindowID  string
	Label     string // new label for label-changed events
	Err       error  // set when Type is EventUnreachable
}

// Watch streams change events until ctx ends. When the stream drops it polls
// every PollEvery and retries the stream with exponential backoff.
func (c *Client) Watch(ctx context.Context) <-chan Event {
	ch := make(chan Event, 16)
	go func() {
		defer close(ch)
		defer obs.Recover("rex.watch")
		backoff := c.cfg.MinBackoff
		attempts := 0
		for ctx.Err() == nil {
			if attempts > 0 {
				obs.StreamReconnect()
			}
			attempts++
			started := c.cfg.Now()
			n, err := c.streamOnce(ctx, ch)
			if ctx.Err() != nil {
				return
			}
			obs.StreamDropped(err, backoff)
			ev := Event{Type: EventStreamLost}
			if err != nil {
				ev.Err = err
			}
			if !send(ctx, ch, ev) {
				return
			}
			if n > 0 || c.cfg.Now().Sub(started) >= time.Minute {
				backoff = c.cfg.MinBackoff
			}
			if !c.pollUntil(ctx, ch, c.cfg.Now().Add(backoff)) {
				return
			}
			backoff = nextBackoff(backoff, c.cfg.MinBackoff, c.cfg.MaxBackoff)
		}
	}()
	return ch
}

// maxEventLine caps one event record; a longer line is skipped whole.
const maxEventLine = 1 << 20

// streamOnce feeds parsed events until the stream ends. It returns how many
// events it delivered so a quiet, healthy stream still resets the backoff.
func (c *Client) streamOnce(ctx context.Context, ch chan<- Event) (int, error) {
	rc, err := c.runner.Stream(ctx, "events", "--all", "--json")
	if err != nil {
		return 0, err
	}
	defer rc.Close()
	br := bufio.NewReaderSize(rc, 64*1024)
	n := 0
	for {
		line, _, err := lines.Read(br, maxEventLine)
		if errors.Is(err, lines.ErrTooLong) {
			// One chatty event must not cost live updates for the session.
			obs.BadLine()
			continue
		}
		if errors.Is(err, io.EOF) {
			return n, nil
		}
		if err != nil {
			return n, err
		}
		ev, ok := parseEvent(line)
		if !ok {
			// A valid JSON record we do not act on is not an error; only
			// malformed input is.
			if json.Valid(line) {
				obs.IgnoredEvent()
			} else {
				obs.ParseError()
			}
			continue
		}
		obs.Event(ev.Type)
		if !send(ctx, ch, ev) {
			return n, ctx.Err()
		}
		n++
	}
}

// pollUntil signals a refresh every PollEvery until the deadline. It does not
// probe rex itself: the app's refresh is what decides reachability.
func (c *Client) pollUntil(ctx context.Context, ch chan<- Event, deadline time.Time) bool {
	for {
		wait := time.Until(deadline)
		if wait <= 0 {
			return ctx.Err() == nil
		}
		if wait > c.cfg.PollEvery {
			wait = c.cfg.PollEvery
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(wait):
		}
		if time.Until(deadline) < 0 {
			return ctx.Err() == nil
		}
		if !send(ctx, ch, Event{Type: EventPoll}) {
			return false
		}
	}
}

func send(ctx context.Context, ch chan<- Event, ev Event) bool {
	select {
	case ch <- ev:
		return true
	case <-ctx.Done():
		return false
	}
}

func nextBackoff(cur, min, max time.Duration) time.Duration {
	if cur < min {
		return min
	}
	next := cur * 2
	if next < min || next > max {
		next = max
	}
	return next
}
