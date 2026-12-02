package harness_test

import (
	"fmt"
	"sync/atomic"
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

// nameProvider is a provider that can only answer by session name.
type nameProvider struct {
	name  string
	info  harness.Info
	got   string
	calls int
}

func (p *nameProvider) Name() string { return p.name }

func (p *nameProvider) Lookup(int) (harness.Info, bool) { return harness.Info{}, false }

func (p *nameProvider) LookupName(name string) (harness.Info, bool) {
	p.calls++
	p.got = name
	return p.info, name != ""
}

// registerSeq keeps provider names unique: the registry is process-wide, so a
// repeated run (-count>1) would otherwise match the previous run's provider.
var registerSeq atomic.Int64

func TestLookupNameUsesOnlyTheMatchingNameProvider(t *testing.T) {
	id := fmt.Sprintf("fake-named-%d", registerSeq.Add(1))
	named := &nameProvider{name: id, info: harness.Info{Model: "named", Turns: 2, Approx: true}}
	harness.Register(named)

	got, ok := harness.LookupName(id, "  target\n text ")
	if !ok {
		t.Fatal("LookupName missed a provider that implements NameLookuper")
	}
	if got != named.info {
		t.Fatalf("info = %+v, want %+v", got, named.info)
	}
	if named.got != "target text" {
		t.Fatalf("provider saw %q, want the sanitized name", named.got)
	}

	named.calls = 0
	for _, c := range []struct{ harness, name string }{
		{"other-harness", "target"},
		{id, ""},
		{id, "   "},
	} {
		if _, ok := harness.LookupName(c.harness, c.name); ok {
			t.Fatalf("LookupName(%q, %q) matched", c.harness, c.name)
		}
	}
	if named.calls != 0 {
		t.Fatalf("LookupName called a provider %d times for a skipped request", named.calls)
	}
}

func TestLookupNameSkipsAProviderWithoutTheCapability(t *testing.T) {
	harness.Register(fake{name: "fake-nocap", pid: 106, info: harness.Info{Model: "x"}})
	if _, ok := harness.LookupName("fake-nocap", "target"); ok {
		t.Fatal("a provider without NameLookuper answered a name lookup")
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
