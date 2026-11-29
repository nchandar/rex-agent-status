package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/nchandar/rex-agent-status/internal/obs"
)

// extractLogLevel pulls --log-level out of any command's arguments so one flag
// governs the process without teaching every FlagSet about it.
func extractLogLevel(args []string) (rest []string, level string, err error) {
	rest = make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--log-level" {
			if i+1 >= len(args) {
				return rest, "", fmt.Errorf("--log-level needs a value")
			}
			level = args[i+1]
			i++
			continue
		}
		if v, ok := strings.CutPrefix(arg, "--log-level="); ok {
			level = v
			continue
		}
		rest = append(rest, arg)
	}
	return rest, level, nil
}

// setupLogging resolves the flag over the environment and installs the logger.
// A broken log path must not stop the pane: the error goes to stderr once.
func setupLogging(level string, levelErr error, stderr io.Writer) func() {
	lvl := obs.LevelFromEnv()
	if raw := os.Getenv("AGENT_STATUS_LOG"); raw != "" {
		if parsed, err := obs.ParseLevel(raw); err != nil {
			fmt.Fprintln(stderr, "agent-status: log:", err)
		} else {
			lvl = parsed
		}
	}
	if levelErr != nil {
		fmt.Fprintln(stderr, "agent-status: log:", levelErr)
	}
	if level != "" {
		parsed, err := obs.ParseLevel(level)
		if err != nil {
			fmt.Fprintln(stderr, "agent-status: log:", err)
		} else {
			lvl = parsed
		}
	}
	lg, err := obs.Open(obs.Options{Level: lvl})
	if err != nil {
		fmt.Fprintln(stderr, "agent-status: log:", err)
		return func() {}
	}
	obs.SetBuild(version, "", "")
	return func() { _ = lg.Close() }
}
