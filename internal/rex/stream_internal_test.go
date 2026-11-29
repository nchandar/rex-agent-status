package rex

import (
	"context"
	"fmt"
	"io"
	"strings"
	"testing"
)

// streamRunner feeds one canned event stream.
type streamRunner struct{ body string }

func (r *streamRunner) Output(context.Context, ...string) ([]byte, error) {
	return nil, fmt.Errorf("no output")
}

func (r *streamRunner) Stream(context.Context, ...string) (io.ReadCloser, error) {
	return io.NopCloser(strings.NewReader(r.body)), nil
}

// One over-long event line must be skipped, not end the stream.
func TestStreamSkipsOverLongEventLine(t *testing.T) {
	valid := `{"type":"block_closed","session_id":"session:s","block_id":"block:b"}`
	body := strings.Repeat("x", 2<<20) + "\n" + valid + "\n"
	c := New(&streamRunner{body: body}, Config{})

	ch := make(chan Event, 4)
	n, err := c.streamOnce(context.Background(), ch)
	if err != nil {
		t.Fatalf("stream ended on an over-long line: %v", err)
	}
	if n != 1 {
		t.Fatalf("delivered %d events, want 1", n)
	}
	select {
	case ev := <-ch:
		if ev.Type != EventBlockClosed || ev.BlockID != "block:b" {
			t.Fatalf("event = %+v, want the line after the long one", ev)
		}
	default:
		t.Fatal("valid event after an over-long line was not delivered")
	}
}
