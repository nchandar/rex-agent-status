// Command agent-status shows the coding agents running in a Rex session.
package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/nchandar/rex-agent-status/internal/obs"
	"github.com/nchandar/rex-agent-status/internal/place"
)

// version is replaced at build time with -X main.version, so releases report
// the tag they were built from.
var version = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run dispatches a command and returns the process exit status.
func run(args []string, stdout, stderr io.Writer) (code int) {
	rest, level, levelErr := extractLogLevel(args)
	closeLog := setupLogging(level, levelErr, stderr)
	defer closeLog()
	defer func() {
		if r := recover(); r != nil {
			obs.Recovered("main", r)
			fmt.Fprintln(stderr, "agent-status: internal error; run agent-status doctor --report")
			code = 1
		}
	}()
	rest, devFlag := extractDev(rest)
	dev := resolveDev(devFlag, os.Getenv)
	args = rest
	if len(args) == 0 {
		return exitFor(runLive(nil, dev, stdout, stderr), stderr)
	}
	// Version is a command and a flag, checked before the live-pane flags.
	if args[0] == "version" || args[0] == "--version" {
		fmt.Fprintf(stdout, "agent-status %s\n", version)
		return 0
	}
	// A leading flag is the live pane, so plain `agent-status --theme NAME` works.
	if strings.HasPrefix(args[0], "-") && args[0] != "-h" && args[0] != "--help" {
		return exitFor(runLive(args, dev, stdout, stderr), stderr)
	}
	switch args[0] {
	case "run":
		return exitFor(runLive(args[1:], dev, stdout, stderr), stderr)
	case "open", "close", "toggle":
		err := runPlace(args[0], args[1:], dev, stderr)
		if err != nil {
			fmt.Fprintln(stderr, "agent-status:", err)
			return place.ExitCode(err)
		}
		return 0
	case "demo":
		return exitFor(runDemo(args[1:]), stderr)
	case "render":
		// Hidden: the screenshot script needs one frame, not a live pane.
		return exitFor(runRender(args[1:], stdout), stderr)
	case "themes":
		return exitFor(runThemes(args[1:], stdout), stderr)
	case "doctor":
		return exitFor(runDoctor(args[1:], dev, stdout, stderr), stderr)
	case "logs":
		return exitFor(runLogs(args[1:], stdout, stderr), stderr)
	case "help", "-h", "--help":
		usage(stdout)
		return 0
	default:
		fmt.Fprintf(stderr, "agent-status: unknown command %q\n", args[0])
		usage(stderr)
		return 2
	}
}

func exitFor(err error, stderr io.Writer) int {
	if err == nil {
		return 0
	}
	fmt.Fprintln(stderr, "agent-status:", err)
	return 1
}

func usage(w io.Writer) {
	fmt.Fprintf(w, `agent-status %s

usage:
  agent-status [run] [--all] [--dev] [--theme NAME] [--layout L] [--outline O] [--surface S]
                                      live pane for this session
  agent-status open [--pane|--tab] [--all] [--dev]
                                      open or focus the pane (default --pane)
  agent-status close                  close the pane when present
  agent-status toggle [--pane|--tab] [--all]
                                      close the pane, else open it
  agent-status demo [--theme NAME] [--layout L] [--outline O] [--surface S]
                                      render fixture data
  agent-status themes                 list built-in and user themes
  agent-status version                print the version
  agent-status doctor [--json] [--report]
                                      check the environment; --report is a
                                      redacted block to paste into an issue
  agent-status logs [-n N] [--follow] tail the log file

--dev turns on the D debug panel; production hides it. AGENT_STATUS_DEV=1 or
true does the same, and the flag wins.
--all starts a new pane showing all sessions, overriding the configured scope.
`, version)
}
