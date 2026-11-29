package harness_test

import (
	"testing"

	"github.com/nchandar/rex-agent-status/internal/harness"
	"github.com/nchandar/rex-agent-status/internal/model"
)

type fake struct {
	name string
	pid  int
	info harness.Info
}

func (f fake) Name() string { return f.name }

func (f fake) Lookup(pid int) (harness.Info, bool) {
	if pid == f.pid {
		return f.info, true
	}
	return harness.Info{}, false
}

func TestLookupUsesRegisteredProvider(t *testing.T) {
	want := harness.Info{Model: "claude-x", Turns: 2, TokensIn: 10}
	harness.Register(fake{name: "fake-a", pid: 101, info: want})

	got, ok := harness.Lookup(101)
	if !ok {
		t.Fatal("Lookup missed a registered provider")
	}
	if got != want {
		t.Fatalf("info = %+v, want %+v", got, want)
	}
}

func TestLookupWithoutMatch(t *testing.T) {
	harness.Register(fake{name: "fake-b", pid: 102, info: harness.Info{Model: "x"}})
	if _, ok := harness.Lookup(999); ok {
		t.Fatal("Lookup matched a pid no provider knows")
	}
}

func TestFallbackRunsAfterSpecificProviders(t *testing.T) {
	fallback := &harness.Fallback{Agent: "pi", Match: func(pid int) bool { return pid == 103 }}
	harness.Register(fallback)
	want := harness.Info{Model: "specific"}
	harness.Register(fake{name: "fake-c", pid: 103, info: want})

	got, ok := harness.Lookup(103)
	if !ok {
		t.Fatal("Lookup missed pid 103")
	}
	if got != want {
		t.Fatalf("fallback won over a specific provider: %+v", got)
	}
}

func TestFallbackReportsUnknownUsage(t *testing.T) {
	f := &harness.Fallback{Agent: "opencode", Match: func(pid int) bool { return pid == 104 }}
	harness.Register(f)
	if f.Name() != "opencode" {
		t.Fatalf("Name = %q", f.Name())
	}
	if got := (&harness.Fallback{}).Name(); got != "unknown" {
		t.Fatalf("empty Name = %q, want unknown", got)
	}

	got, ok := harness.Lookup(104)
	if !ok {
		t.Fatal("fallback did not match")
	}
	want := harness.Info{
		Turns:     model.NA,
		CtxPct:    model.NA,
		TokensIn:  model.NA,
		TokensOut: model.NA,
		Cache:     model.NA,
	}
	if got != want {
		t.Fatalf("info = %+v, want %+v", got, want)
	}
}

func TestFallbackWithoutMatch(t *testing.T) {
	harness.Register(&harness.Fallback{Agent: "pi", Match: func(pid int) bool { return pid == 105 }})
	harness.Register(&harness.Fallback{Agent: "nil-match"})
	if _, ok := harness.Lookup(999); ok {
		t.Fatal("fallback matched the wrong pid")
	}
	if _, ok := harness.Lookup(0); ok {
		t.Fatal("Lookup accepted pid 0")
	}
}

func TestRegisterNilIsIgnored(t *testing.T) {
	harness.Register(nil)
	if _, ok := harness.Lookup(999); ok {
		t.Fatal("nil provider matched")
	}
}

func TestNormalizeApp(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"claude-code", "claude"},
		{"Claude-Code", "claude"},
		{" claude-code ", "claude"},
		{"claude", "claude"},
		{"codex", "codex"},
		{"opencode", "opencode"},
		{"pi", "pi"},
		{"gemini-cli", "gemini-cli"},
		{"node", "node"},
		{"", ""},
	}
	for _, c := range cases {
		if got := harness.NormalizeApp(c.in); got != c.want {
			t.Errorf("NormalizeApp(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
