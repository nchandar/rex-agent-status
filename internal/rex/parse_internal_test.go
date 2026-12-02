package rex

import (
	"testing"
	"time"

	"github.com/nchandar/rex-agent-status/internal/model"
)

func TestParseStateTable(t *testing.T) {
	cases := []struct {
		in   string
		want model.State
	}{
		{"working", model.Working},
		{"idle", model.Idle},
		{"blocked", model.Blocked},
		{"done", model.Done},
		{"error", model.Error},
		{"WORKING", model.Working},
		{"Blocked", model.Blocked},
		{"  idle\t", model.Idle},
		{"\ndone\n", model.Done},
		{"", model.Unknown},
		{"   ", model.Unknown},
		{"waiting", model.Unknown},
		{"work ing", model.Unknown},
		{"working\x00", model.Unknown},
		{"éрror", model.Unknown},
	}
	for _, c := range cases {
		t.Run(c.in, func(t *testing.T) {
			if got := parseState(c.in); got != c.want {
				t.Fatalf("parseState(%q) = %v, want %v", c.in, got, c.want)
			}
		})
	}
}

func TestParseAgeTable(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name  string
		stamp string
		want  time.Duration
	}{
		{"empty", "", 0},
		{"garbage", "yesterday", 0},
		{"date only", "2026-11-29", 0},
		{"no zone", "2026-11-29T11:59:00", 0},
		{"zero time", "0001-01-01T00:00:00Z", 0},
		{"same instant", "2026-11-29T12:00:00Z", 0},
		{"future", "2026-11-29T12:00:05Z", 0},
		{"five seconds", "2026-11-29T11:59:55Z", 5 * time.Second},
		{"one hour", "2026-11-29T11:00:00Z", time.Hour},
		{"fractional", "2026-11-29T11:59:59.5Z", 500 * time.Millisecond},
		{"offset zone", "2026-11-29T13:59:00+02:00", time.Minute},
		{"negative offset", "2026-11-29T06:58:00-05:00", 2 * time.Minute},
		{"leading space", " 2026-11-29T11:59:00Z", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := parseAge(now, c.stamp); got != c.want {
				t.Fatalf("parseAge(%q) = %v, want %v", c.stamp, got, c.want)
			}
		})
	}
}

func TestPickRecordTable(t *testing.T) {
	cases := []struct {
		name   string
		in     []statusRecord
		wantID string
		wantOK bool
	}{
		{"nil", nil, "", false},
		{"empty", []statusRecord{}, "", false},
		{"single block record", []statusRecord{{State: "idle"}}, "", true},
		{"single child record", []statusRecord{{ID: "child"}}, "child", true},
		{"block record wins over earlier child", []statusRecord{{ID: "child"}, {State: "working"}}, "", true},
		{"first of several children", []statusRecord{{ID: "a"}, {ID: "b"}}, "a", true},
		{"first of several block records", []statusRecord{{State: "idle"}, {State: "done"}}, "", true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ok := pickRecord(c.in)
			if ok != c.wantOK || got.ID != c.wantID {
				t.Fatalf("pickRecord = %+v ok=%v, want id %q ok=%v", got, ok, c.wantID, c.wantOK)
			}
		})
	}
}

func TestPickRecordPrefersFirstBlockRecord(t *testing.T) {
	got, _ := pickRecord([]statusRecord{{ID: "c"}, {State: "idle"}, {State: "done"}})
	if got.State != "idle" {
		t.Fatalf("state = %q, want the first block-level record", got.State)
	}
}

func TestFirstNonEmptyTable(t *testing.T) {
	cases := []struct {
		in   []string
		want string
	}{
		{nil, ""},
		{[]string{""}, ""},
		{[]string{"", ""}, ""},
		{[]string{"a", "b"}, "a"},
		{[]string{"", "b"}, "b"},
		{[]string{"", "", "c"}, "c"},
		{[]string{" ", "b"}, " "},
	}
	for _, c := range cases {
		if got := firstNonEmpty(c.in...); got != c.want {
			t.Fatalf("firstNonEmpty(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
