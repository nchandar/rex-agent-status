package model_test

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/nchandar/rex-agent-status/internal/model"
)

func ids(as []model.Agent) []string {
	out := make([]string, len(as))
	for i, a := range as {
		out[i] = a.ID
	}
	return out
}

func eq(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestSortByUrgency(t *testing.T) {
	in := []model.Agent{
		{ID: "idle", State: model.Idle},
		{ID: "work", State: model.Working},
		{ID: "done", State: model.Done},
		{ID: "err", State: model.Error},
		{ID: "block", State: model.Blocked},
		{ID: "unk", State: model.Unknown},
	}
	got := ids(model.Sorted(in))
	want := []string{"block", "err", "done", "work", "idle", "unk"}
	if !eq(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
	if in[0].ID != "idle" {
		t.Fatal("Sorted must not mutate its input")
	}
}

func TestSortIsStableWithinState(t *testing.T) {
	in := []model.Agent{
		{ID: "a", State: model.Working}, {ID: "b", State: model.Working}, {ID: "c", State: model.Working},
	}
	if got := ids(model.Sorted(in)); !eq(got, []string{"a", "b", "c"}) {
		t.Fatalf("got %v", got)
	}
}

func TestScopeFilter(t *testing.T) {
	in := []model.Agent{
		{ID: "1", SessionID: "s1"}, {ID: "2", SessionID: "s2"}, {ID: "3", SessionID: "s1"},
	}
	if got := ids(model.Filter(in, model.ScopeSession, "s1")); !eq(got, []string{"1", "3"}) {
		t.Fatalf("session scope: %v", got)
	}
	if got := ids(model.Filter(in, model.ScopeAll, "s1")); !eq(got, []string{"1", "2", "3"}) {
		t.Fatalf("all scope: %v", got)
	}
}

func TestSanitizeDropsUnicodeFormatCharacters(t *testing.T) {
	cases := map[string]string{
		"a\u202eb":               "ab",    // right-to-left override
		"a\u202db":               "ab",    // left-to-right override
		"a\u2066b\u2069c":        "abc",   // bidi isolates
		"ze\u200bro":             "zero",  // zero width space
		"a\u200bb\u200cc\u200dd": "abcd",  // zero width joiner and non-joiners
		"\ufefftitle":            "title", // byte order mark
		"so\u00adft":             "soft",  // soft hyphen
	}
	for in, want := range cases {
		if got := model.Sanitize(in); got != want {
			t.Errorf("Sanitize(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestSanitizeCapsFieldLength keeps per-frame work bounded: a field from an
// agent is clipped once, at a rune boundary, and the clip is idempotent.
func TestSanitizeCapsFieldLength(t *testing.T) {
	long := strings.Repeat("é", 5000)
	got := model.Sanitize(long)
	if len(got) > model.MaxFieldBytes {
		t.Fatalf("sanitized %d bytes, want at most %d", len(got), model.MaxFieldBytes)
	}
	if !strings.HasSuffix(got, "…") {
		t.Fatalf("clipped field does not end with an ellipsis: %q", got[len(got)-3:])
	}
	if !utf8.ValidString(got) {
		t.Fatal("clipped field is not valid UTF-8")
	}
	if again := model.Sanitize(got); again != got {
		t.Fatalf("Sanitize is not idempotent on a clipped field: %d then %d bytes", len(got), len(again))
	}

	hostile := strings.Repeat("\x1b[31mred\x1b]0;title\x07", 1<<20)
	got = model.Sanitize(hostile)
	if len(got) > model.MaxFieldBytes {
		t.Fatalf("hostile field sanitized to %d bytes, want at most %d", len(got), model.MaxFieldBytes)
	}
	if again := model.Sanitize(got); again != got {
		t.Fatal("Sanitize is not idempotent on a clipped hostile field")
	}
}

func TestSanitize(t *testing.T) {
	cases := map[string]string{
		"plain text":                                 "plain text",
		"hi\x1b[31mred\x1b[0m\x07\nline":             "hired line",
		"a\x1b]0;evil title\x07b":                    "ab",
		"a\x1b]8;;http://x\x1b\\link\x1b]8;;\x1b\\b": "alinkb",
		"tab\there\r\nnext":                          "tab here next",
		"c1\u009bcontrol\u0085x":                     "c1controlx",
		"  spaced   out  ":                           "spaced out",
		"":                                           "",
	}
	for in, want := range cases {
		if got := model.Sanitize(in); got != want {
			t.Errorf("Sanitize(%q) = %q, want %q", in, got, want)
		}
	}
}
