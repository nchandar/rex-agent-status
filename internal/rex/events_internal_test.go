package rex

import (
	"fmt"
	"testing"
)

func TestParseEventAllNames(t *testing.T) {
	names := []string{
		EventBlockCreated,
		EventBlockClosed,
		EventWindowLabelChanged,
		EventSessionLabelChanged,
		EventSessionCreated,
		EventSessionDestroyed,
		EventProgramStatusChanged,
		EventProcessChanged,
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			line := fmt.Sprintf(`{"type":"session_event","payload":{"session_id":"s1","event":{"type":"block_event","payload":{"block_id":"b1","name":%q,"payload":{"label":"L"}}}}}`, name)
			ev, ok := parseEvent([]byte(line))
			if !ok {
				t.Fatalf("not parsed: %s", line)
			}
			if ev.Type != name || ev.SessionID != "s1" || ev.BlockID != "b1" || ev.Label != "L" {
				t.Fatalf("event = %+v", ev)
			}
		})
	}
}

func TestParseEventPrefixedName(t *testing.T) {
	line := `{"type":"session_event","payload":{"session_id":"s1","event":{"type":"block_event","payload":{"block_id":"b1","name":"com.superlogical.terminal.program_status_changed","payload":{}}}}}`
	ev, ok := parseEvent([]byte(line))
	if !ok || ev.Type != EventProgramStatusChanged {
		t.Fatalf("event = %+v ok=%v", ev, ok)
	}
}

// The real server puts the event name in "type" for block, window and session
// events; only block_event wraps a payload "name".
func TestParseEventReadsTypeField(t *testing.T) {
	cases := []struct {
		line string
		want Event
	}{
		{
			`{"type":"session_event","payload":{"session_id":"s1","event":{"type":"block_closed","payload":{"block_id":"b1"}}}}`,
			Event{Type: EventBlockClosed, SessionID: "s1", BlockID: "b1"},
		},
		{
			`{"type":"session_event","payload":{"session_id":"s1","event":{"type":"program_status_changed","payload":{"block_id":"b1"}}}}`,
			Event{Type: EventProgramStatusChanged, SessionID: "s1", BlockID: "b1"},
		},
		{
			`{"type":"session_event","payload":{"session_id":"s1","event":{"type":"block_event","payload":{"block_id":"b1","name":"process_changed","payload":{"foreground":null}}}}}`,
			Event{Type: EventProcessChanged, SessionID: "s1", BlockID: "b1"},
		},
	}
	for _, c := range cases {
		ev, ok := parseEvent([]byte(c.line))
		if !ok || ev.Type != c.want.Type || ev.SessionID != c.want.SessionID || ev.BlockID != c.want.BlockID {
			t.Fatalf("line %s parsed as %+v ok=%v", c.line, ev, ok)
		}
	}
}

func TestParseEventIgnoresUnrelatedAndMalformed(t *testing.T) {
	for _, line := range []string{
		`{"type":"client_connected","payload":{"client_id":"c1"}}`,
		`{"type":"session_event","payload":{"event":{"type":"block_event","payload":{"name":"com.superlogical.terminal.bell"}}}}`,
		`not json`,
		``,
	} {
		if ev, ok := parseEvent([]byte(line)); ok {
			t.Fatalf("line %q parsed as %+v", line, ev)
		}
	}
}
