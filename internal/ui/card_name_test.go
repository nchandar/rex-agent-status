package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/nchandar/rex-agent-status/internal/model"
)

func cardAgent() model.Agent {
	return model.Agent{ID: "b", SessionID: "s-dev", Session: "dev-kit", WindowLabel: "Window 6cf52bdf", Title: "Herder plugin research", Harness: "claude", State: model.Idle, Age: 5 * time.Minute, Doing: "reading the docs", Turns: model.NA, CtxPct: model.NA, TokensIn: 10, TokensOut: 2, Cache: model.NA}
}

func TestCardNamePutsTheSessionBeforeTheTitle(t *testing.T) {
	a := cardAgent()
	a.Session = "morning-brook"
	a.Title = "Herder plugin research and plan for Rex"
	o := opts(80)
	o.Home = testHome
	rows := cardLines(76, a, false, false, false, false, o)
	if len(rows) < 4 {
		t.Fatalf("card drew %d rows", len(rows))
	}
	head := ansi.Strip(rows[1])
	if !strings.Contains(head, "morning-brook · Herder plugin research and plan for Rex") {
		t.Fatalf("card head = %q, want session then title", head)
	}
	if strings.Index(head, "morning-brook") > strings.Index(head, "Herder") {
		t.Fatalf("card head puts the title first: %q", head)
	}
	if strings.Contains(head, "Window") {
		t.Fatalf("card head shows the raw window label: %q", head)
	}
	// Only the title is bold; the session and the separator stay dim.
	if !strings.Contains(rows[1], "\x1b[1;") {
		t.Fatalf("card title is not bold: %q", ansi.Strip(rows[1]))
	}
}

func TestCardNameIsOnlyTheSessionWhenTheTitleIsMeaningless(t *testing.T) {
	a := model.Agent{ID: "b", SessionID: "s-pi", Session: "Onboarding", WindowLabel: "Window 6cf52bdf", Title: "π - alice", Harness: "pi", State: model.Idle, Age: 5 * time.Minute, Cwd: testHome, Turns: model.NA, CtxPct: model.NA, TokensIn: model.NA, TokensOut: model.NA, Cache: model.NA}
	o := opts(48)
	o.Home = testHome
	rows := cardLines(44, a, false, false, false, false, o)
	head := ansi.Strip(rows[1])
	if !strings.Contains(head, "Onboarding") {
		t.Fatalf("card head = %q, want the session", head)
	}
	for _, banned := range []string{"π", "alice", "Window"} {
		if strings.Contains(head, banned) {
			t.Fatalf("card head shows %q: %q", banned, head)
		}
	}
}

func TestDisplayPathAbbreviatesTheHomeDirectory(t *testing.T) {
	const home = "/Users/alice"
	cases := []struct{ path, want string }{
		{"", ""},
		{home, "~"},
		{home + "/git-projects/rex", "~/git-projects/rex"},
		{"~/git-projects/rex", "~/git-projects/rex"},
		{"/Users/alicex/proj", "/Users/alicex/proj"},
		{"/opt/work", "/opt/work"},
	}
	for _, c := range cases {
		if got := displayPath(c.path, home); got != c.want {
			t.Fatalf("displayPath(%q) = %q, want %q", c.path, got, c.want)
		}
	}
	if got := displayPath(home+"/proj", ""); got != home+"/proj" {
		t.Fatalf("no home shortened the path to %q", got)
	}
}

func TestCardAndDetailDrawTheHomeAsTilde(t *testing.T) {
	const home = "/Users/alice"
	a := cardAgent()
	a.Cwd = home + "/git-projects/rex"
	o := opts(80)
	o.Home = home
	for _, rows := range [][]string{
		cardLines(76, a, false, true, false, false, o),
		detailLines(80, 40, a, o),
	} {
		body := ansi.Strip(strings.Join(rows, "\n"))
		if !strings.Contains(body, "~/git-projects/rex") {
			t.Fatalf("cwd is not abbreviated: %q", body)
		}
		if strings.Contains(body, home) {
			t.Fatalf("cwd still shows the home path: %q", body)
		}
	}
	a.Cwd = home
	body := ansi.Strip(strings.Join(cardLines(76, a, false, true, false, false, o), "\n"))
	if !strings.Contains(body, "~") || strings.Contains(body, home) {
		t.Fatalf("home directory is not drawn as ~: %q", body)
	}
}

func TestCardSecondLineIsOnlyTheDoingText(t *testing.T) {
	a := cardAgent()
	o := opts(80)
	o.Scope = model.ScopeAll
	rows := cardLines(76, a, false, false, false, false, o)
	if line := ansi.Strip(rows[2]); !strings.Contains(line, "reading the docs") || strings.Contains(line, "dev-kit") {
		t.Fatalf("second line = %q, want only the doing text", line)
	}
	a.Doing = ""
	rows = cardLines(76, a, false, false, false, false, o)
	if line := ansi.Strip(rows[2]); strings.Contains(line, "dev-kit") || line == "" {
		t.Fatalf("card without doing kept a second line: %q", line)
	}
}

func TestTruncatedNameKeepsASpaceBeforeTheAge(t *testing.T) {
	a := cardAgent()
	a.Title = strings.Repeat("long title ", 8)
	a.Age = 5 * time.Minute
	rows := cardLines(34, a, false, false, false, false, opts(34))
	line := ansi.Strip(rows[1])
	if !strings.Contains(line, "… 5m") {
		t.Fatalf("truncated name runs into the age: %q", line)
	}
	if got := ansi.StringWidth(rows[1]); got != 34 {
		t.Fatalf("line is %d cells, want 34", got)
	}
}

func TestCardNameTruncatesWithEllipsis(t *testing.T) {
	a := cardAgent()
	a.Title = "Herder plugin research and plan for Rex"
	rows := cardLines(34, a, false, false, false, false, opts(34))
	line := ansi.Strip(rows[1])
	if !strings.Contains(line, "…") {
		t.Fatalf("narrow card name has no ellipsis: %q", line)
	}
	if !strings.Contains(line, "dev-kit") {
		t.Fatalf("narrow card name dropped the session: %q", line)
	}
	if got := ansi.StringWidth(rows[1]); got != 34 {
		t.Fatalf("narrow card line is %d cells, want 34", got)
	}
}

func TestAccordionNeverShowsTheRawWindowLabel(t *testing.T) {
	rows := cardLines(80, cardAgent(), true, true, false, false, opts(80))
	if body := ansi.Strip(strings.Join(rows, "\n")); strings.Contains(body, "Window 6cf52bdf") {
		t.Fatalf("accordion shows the raw window label: %q", body)
	}
}

func TestDetailShowsTheNameAndNeverTheRawWindowLabel(t *testing.T) {
	body := ansi.Strip(strings.Join(detailLines(80, 40, cardAgent(), opts(80)), "\n"))
	if !strings.Contains(body, "dev-kit · Herder plugin research") {
		t.Fatalf("detail card = %q, want session then title", body)
	}
	if strings.Contains(body, "Window 6cf52bdf") {
		t.Fatalf("detail card shows the raw window label: %q", body)
	}
}

func TestActivityRowsShowTheResolvedName(t *testing.T) {
	a := cardAgent()
	a.Cwd = "/Users/someuser/secret-project"
	a.History = []model.Transition{{State: model.Working, Ago: time.Minute}}
	body := ansi.Strip(strings.Join(activityLines(80, 20, []model.Agent{a}, nil, opts(80)), "\n"))
	if !strings.Contains(body, "Herder plugin research") {
		t.Fatalf("activity feed has no pane title: %q", body)
	}
	for _, banned := range []string{"Window 6cf52bdf", "someuser", "secret-project"} {
		if strings.Contains(body, banned) {
			t.Fatalf("activity feed shows %q: %q", banned, body)
		}
	}
}

func TestDefaultWindowLabelNeverReachesTheCardName(t *testing.T) {
	a := cardAgent()
	a.WindowLabel = "Window 4458de3f"
	a.Cwd = "~/git-projects/viewy"
	a.Branch = "wip/layout"
	rows := cardLines(76, a, false, false, false, false, opts(76))
	head := ansi.Strip(rows[1])
	if strings.Contains(head, "Window 4458de3f") {
		t.Fatalf("card head repeats Rex's default window label: %q", head)
	}
	if !strings.Contains(head, "Herder plugin research") {
		t.Fatalf("card head has no pane title: %q", head)
	}
	if body := ansi.Strip(strings.Join(rows, "\n")); strings.Contains(body, "viewy (wip/layout)") {
		t.Fatalf("card fell back to the cwd basename: %q", body)
	}
}
