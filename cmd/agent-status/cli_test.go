package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nchandar/rex-agent-status/internal/fakerex"
)

const (
	cliSession = "session:a"
	cliWindow  = "window:1"
	cliBlock   = "block:1"
)

var cliWindowJSON = `{"active_window_id":"` + cliWindow + `","windows":[{"window_id":"` + cliWindow + `","label":"main","focused_block_id":"` + cliBlock + `","layers":[{"blocks":[{"block_id":"` + cliBlock + `"}]}]}]}`

func installRex(t *testing.T) *fakerex.Fake {
	t.Helper()
	fake := fakerex.Install(t)
	t.Setenv("REX_BLOCK", cliBlock)
	t.Setenv("REX_SESSION", "")
	t.Setenv("DEVKIT_DEPTH", "0")
	fake.Respond([]string{"block", "inspect", cliBlock, "--json"}, `{"session_id":"`+cliSession+`"}`)
	fake.Respond([]string{"window", "ls", "-s", cliSession, "--json"}, cliWindowJSON)
	return fake
}

// respondPaneProc makes the fake report this test binary as the pane process.
func respondPaneProc(t *testing.T, fake *fakerex.Fake, block string) {
	t.Helper()
	name := filepath.Base(paneProgram(false)[0])
	fake.Respond([]string{"block", "call", "-s", cliSession, "--block", block, "process", "--timeout", "3s"},
		fmt.Sprintf(`{"foreground":{"pid":1,"name":%q}}`, name))
}

func runCLI(args ...string) (int, string) {
	var out, errOut bytes.Buffer
	code := run(args, &out, &errOut)
	return code, out.String() + errOut.String()
}

func TestOpenPaneSplitsThenFocuses(t *testing.T) {
	fake := installRex(t)
	fake.Respond([]string{"block", "ls", "-s", cliSession, "--json"}, `{"blocks":[]}`)
	fake.Respond([]string{"split", "-s", cliSession, "-b", cliBlock, "--split=right", "--ratio", "30", "--focus=false", "--label", "agent-status", "--", paneProgram(false)[0]}, `{}`)

	if code, out := runCLI("open", "--pane"); code != 0 {
		t.Fatalf("open exited %d: %s", code, out)
	}
	fake.Respond([]string{"block", "ls", "-s", cliSession, "--json"}, `{"blocks":[{"block_id":"block:pane","label":"agent-status","window_id":"`+cliWindow+`"}]}`)
	fake.Respond([]string{"focus", "-s", cliSession, "block:pane"}, ``)
	respondPaneProc(t, fake, "block:pane")

	if code, out := runCLI("open", "--pane"); code != 0 {
		t.Fatalf("second open exited %d: %s", code, out)
	}
	var splits, focuses int
	for _, call := range fake.Calls() {
		if strings.HasPrefix(call, "split ") {
			splits++
		}
		if strings.HasPrefix(call, "focus ") {
			focuses++
		}
	}
	if splits != 1 || focuses != 1 {
		t.Fatalf("splits %d focuses %d: %v", splits, focuses, fake.Calls())
	}
}

func TestOpenTabUsesRun(t *testing.T) {
	fake := installRex(t)
	fake.Respond([]string{"block", "ls", "-s", cliSession, "--json"}, `{"blocks":[]}`)
	fake.Respond([]string{"run", "-s", cliSession, "--label", "agent-status", "--focus=false", "--", paneProgram(false)[0]}, `{}`)
	if code, out := runCLI("open", "--tab"); code != 0 {
		t.Fatalf("open --tab exited %d: %s", code, out)
	}
	var found bool
	for _, call := range fake.Calls() {
		if strings.HasPrefix(call, "run -s "+cliSession) {
			found = true
		}
	}
	if !found {
		t.Fatalf("no tab run call: %v", fake.Calls())
	}
}

func TestPlaceAllFlagPassesToNewPane(t *testing.T) {
	for _, tc := range []struct {
		verb string
		mode string
		call []string
	}{
		{"open", "--pane", []string{"split", "-s", cliSession, "-b", cliBlock, "--split=right", "--ratio", "30", "--focus=false", "--label", "agent-status", "--", paneProgram(false)[0], "--all"}},
		{"toggle", "--tab", []string{"run", "-s", cliSession, "--label", "agent-status", "--focus=false", "--", paneProgram(false)[0], "--all"}},
	} {
		t.Run(tc.verb, func(t *testing.T) {
			fake := installRex(t)
			fake.Respond([]string{"block", "ls", "-s", cliSession, "--json"}, `{"blocks":[]}`)
			fake.Respond(tc.call, `{}`)
			if code, out := runCLI(tc.verb, tc.mode, "--all"); code != 0 {
				t.Fatalf("%s --all exited %d: %s", tc.verb, code, out)
			}
			if !strings.Contains(strings.Join(fake.Calls(), "\n"), strings.Join(tc.call, " ")) {
				t.Fatalf("missing launch with --all: %v", fake.Calls())
			}
		})
	}
}

func TestCloseExistingPane(t *testing.T) {
	fake := installRex(t)
	fake.Respond([]string{"block", "ls", "-s", cliSession, "--json"}, `{"blocks":[{"block_id":"block:pane","label":"agent-status","window_id":"`+cliWindow+`"}]}`)
	respondPaneProc(t, fake, "block:pane")
	fake.Respond([]string{"block", "close", "-s", cliSession, "block:pane"}, ``)
	if code, out := runCLI("close"); code != 0 {
		t.Fatalf("close exited %d: %s", code, out)
	}
}

func TestOpenFromWorkerRefuses(t *testing.T) {
	installRex(t)
	t.Setenv("DEVKIT_DEPTH", "2")
	code, out := runCLI("open", "--pane")
	if code != 3 {
		t.Fatalf("worker open exited %d, want 3: %s", code, out)
	}
	if !strings.Contains(out, "refusing") {
		t.Fatalf("no refusal message: %s", out)
	}
}

func TestUnknownCommand(t *testing.T) {
	code, out := runCLI("nope")
	if code != 2 || !strings.Contains(out, "usage") {
		t.Fatalf("unknown command exited %d: %s", code, out)
	}
}

func TestThemesDispatch(t *testing.T) {
	code, out := runCLI("themes")
	if code != 0 || !strings.Contains(out, "catppuccin-mocha") {
		t.Fatalf("themes exited %d: %s", code, out)
	}
}

// The pane must run the binary that placed it: the Rex server has no shell
// PATH, and a differently named or uninstalled binary would not be found.
func TestPaneProgramIsAbsoluteSelf(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Skip(err)
	}
	got := paneProgram(false)
	if len(got) != 1 || got[0] != exe || !filepath.IsAbs(got[0]) {
		t.Fatalf("paneProgram(false) = %v, want [%s]", got, exe)
	}
}
