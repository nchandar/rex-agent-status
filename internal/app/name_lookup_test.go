package app

import (
	"testing"
	"time"

	"github.com/nchandar/rex-agent-status/internal/harness"
	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/theme"
)

// newNameModel wires both lookup paths so a test can see which one ran.
func newNameModel(t *testing.T, src *fakeSource, lookup func(int) (harness.Info, bool), byName func(string, string) (harness.Info, bool)) *Model {
	t.Helper()
	m := New(Config{
		Source:     src,
		Lookup:     lookup,
		LookupName: byName,
		Session:    "session:a",
		Scope:      model.ScopeSession,
		Palette:    theme.Mocha,
		Refresh:    time.Millisecond,
	})
	return sizeModel(t, m)
}

// paneAgent is the row from the reported herdr pane: a live pid under the pane
// that owns no Claude session file, plus the title the Claude session carries.
func paneAgent() model.Agent {
	return model.Agent{
		ID: "block:01a2247b", PID: 29283, SessionID: "session:a", Tab: "herdr",
		Harness: "claude-code", Title: "Herder plugin research and plan for Rex",
		State: model.Working, Turns: model.NA, CtxPct: model.NA,
		TokensIn: model.NA, TokensOut: model.NA, Cache: model.NA,
	}
}

func TestPidMissFallsBackToThePaneTitle(t *testing.T) {
	nameCalls := 0
	var gotHarness, gotName string
	lookup := func(int) (harness.Info, bool) { return harness.Info{}, false }
	byName := func(id, name string) (harness.Info, bool) {
		nameCalls++
		gotHarness, gotName = id, name
		return harness.Info{Model: "claude-opus-4-1", Turns: 7, CtxPct: 33, TokensIn: 1200, TokensOut: 80, Cache: 9000, Approx: true}, true
	}
	m := newNameModel(t, &fakeSource{}, lookup, byName)

	m, cmd := update(t, m, snapshotMsg{Agents: []model.Agent{paneAgent()}})
	enriched, ok := find[enrichMsg](drain(t, cmd))
	if !ok {
		t.Fatal("snapshot produced no lookup")
	}
	if !enriched.OK {
		t.Fatalf("enrichment did not use the name hit: %+v", enriched)
	}
	m, _ = update(t, m, enriched)

	got := m.compose()[0]
	if got.Model != "claude-opus-4-1" || got.TokensIn != 1200 || got.TokensOut != 80 || got.Cache != 9000 || got.CtxPct != 33 || got.Turns != 7 {
		t.Fatalf("usage did not reach the row: %+v", got)
	}
	if !got.Approx {
		t.Fatal("the name match lost its approximate marker")
	}
	if nameCalls != 1 || gotHarness != "claude" || gotName != paneAgent().Title {
		t.Fatalf("name lookup calls=%d harness=%q title=%q", nameCalls, gotHarness, gotName)
	}
}

func TestAPidHitWinsAndSkipsTheNamePath(t *testing.T) {
	lookup := func(int) (harness.Info, bool) {
		return harness.Info{Model: "sonnet", Turns: 1, TokensIn: 5}, true
	}
	byName := func(string, string) (harness.Info, bool) {
		t.Fatal("the name path ran after a pid hit")
		return harness.Info{}, false
	}
	m := newNameModel(t, &fakeSource{}, lookup, byName)

	_, cmd := update(t, m, snapshotMsg{Agents: []model.Agent{paneAgent()}})
	enriched, ok := find[enrichMsg](drain(t, cmd))
	if !ok || !enriched.OK {
		t.Fatalf("pid enrichment = %+v", enriched)
	}
	if got := enriched.Info.Model; got != "sonnet" {
		t.Fatalf("pid info lost to %q", got)
	}
}

func TestAPidHitWithoutUsageFallsBackToTheName(t *testing.T) {
	lookup := func(int) (harness.Info, bool) {
		// A resumed Claude session can own a pid file whose transcript is an
		// empty stub; the session's name still points at the real transcript.
		return harness.Unknown(), true
	}
	nameCalls := 0
	byName := func(string, string) (harness.Info, bool) {
		nameCalls++
		return harness.Info{Model: "sonnet", Turns: 2, CtxPct: 45, TokensIn: 38, TokensOut: 13232, Cache: 6991714, Approx: true}, true
	}
	m := newNameModel(t, &fakeSource{}, lookup, byName)

	_, cmd := update(t, m, snapshotMsg{Agents: []model.Agent{paneAgent()}})
	enriched, ok := find[enrichMsg](drain(t, cmd))
	if !ok || !enriched.OK {
		t.Fatalf("enrichment = %+v", enriched)
	}
	if got := enriched.Info; got.CtxPct != 45 || got.TokensIn != 38 || !got.Approx {
		t.Fatalf("info = %+v, want the named transcript's counters", got)
	}
	if nameCalls != 1 {
		t.Fatalf("name lookup ran %d times, want 1", nameCalls)
	}
}

func TestNamePathIsClaudeOnly(t *testing.T) {
	for name, harnessID := range map[string]string{"codex": "codex", "opencode": "opencode", "pi": "pi"} {
		t.Run(name, func(t *testing.T) {
			lookup := func(int) (harness.Info, bool) { return harness.Info{}, false }
			byName := func(string, string) (harness.Info, bool) {
				t.Fatal("the name path ran for a non-claude harness")
				return harness.Info{}, false
			}
			m := newNameModel(t, &fakeSource{}, lookup, byName)
			a := paneAgent()
			a.Harness = harnessID
			_, cmd := update(t, m, snapshotMsg{Agents: []model.Agent{a}})
			enriched, ok := find[enrichMsg](drain(t, cmd))
			if !ok {
				t.Fatal("non-claude row was not looked up")
			}
			if enriched.OK {
				t.Fatalf("%s row got usage from the name path", harnessID)
			}
		})
	}
}

func TestNamePathNeedsATitle(t *testing.T) {
	lookup := func(int) (harness.Info, bool) { return harness.Info{}, false }
	byName := func(string, string) (harness.Info, bool) {
		t.Fatal("the name path ran without a title")
		return harness.Info{}, false
	}
	m := newNameModel(t, &fakeSource{}, lookup, byName)
	a := paneAgent()
	a.Title = ""
	_, cmd := update(t, m, snapshotMsg{Agents: []model.Agent{a}})
	enriched, _ := find[enrichMsg](drain(t, cmd))
	if enriched.OK {
		t.Fatal("a row without a title got usage")
	}
}

func TestNameHitCachesLikeAPidHit(t *testing.T) {
	nameCalls := 0
	lookup := func(int) (harness.Info, bool) { return harness.Info{}, false }
	byName := func(string, string) (harness.Info, bool) {
		nameCalls++
		return harness.Info{Model: "sonnet", Turns: 2, TokensIn: 10}, true
	}
	m := newNameModel(t, &fakeSource{}, lookup, byName)
	agents := []model.Agent{paneAgent()}

	m, cmd := update(t, m, snapshotMsg{Agents: agents})
	enriched, _ := find[enrichMsg](drain(t, cmd))
	m, _ = update(t, m, enriched)

	_, cmd = update(t, m, snapshotMsg{Agents: agents})
	if _, again := find[enrichMsg](drain(t, cmd)); again {
		t.Fatal("an unchanged name hit was looked up again")
	}
	if nameCalls != 1 {
		t.Fatalf("name lookup ran %d times, want 1", nameCalls)
	}
}

func TestNameMissCachesToo(t *testing.T) {
	nameCalls := 0
	lookup := func(int) (harness.Info, bool) { return harness.Info{}, false }
	byName := func(string, string) (harness.Info, bool) {
		nameCalls++
		return harness.Info{}, false
	}
	m := newNameModel(t, &fakeSource{}, lookup, byName)
	agents := []model.Agent{paneAgent()}

	m, cmd := update(t, m, snapshotMsg{Agents: agents})
	enriched, _ := find[enrichMsg](drain(t, cmd))
	m, _ = update(t, m, enriched)

	_, cmd = update(t, m, snapshotMsg{Agents: agents})
	if _, again := find[enrichMsg](drain(t, cmd)); again {
		t.Fatal("a cached name miss was looked up again")
	}
	if nameCalls != 1 {
		t.Fatalf("name lookup ran %d times, want 1", nameCalls)
	}
}

func TestMissingNameLookupIsHarmless(t *testing.T) {
	lookup := func(int) (harness.Info, bool) { return harness.Info{}, false }
	m := newNameModel(t, &fakeSource{}, lookup, nil)

	_, cmd := update(t, m, snapshotMsg{Agents: []model.Agent{paneAgent()}})
	enriched, ok := find[enrichMsg](drain(t, cmd))
	if !ok || enriched.OK {
		t.Fatalf("nil LookupName = %+v", enriched)
	}
}
