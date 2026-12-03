package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	tea "charm.land/bubbletea/v2"

	"github.com/nchandar/rex-agent-status/internal/app"
	"github.com/nchandar/rex-agent-status/internal/config"
	"github.com/nchandar/rex-agent-status/internal/harness"
	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/obs"
	"github.com/nchandar/rex-agent-status/internal/rex"
	"github.com/nchandar/rex-agent-status/internal/theme"

	// Adapters register themselves; the pane only needs their init.
	_ "github.com/nchandar/rex-agent-status/internal/harness/claude"
	_ "github.com/nchandar/rex-agent-status/internal/harness/codex"
	_ "github.com/nchandar/rex-agent-status/internal/harness/opencode"
	_ "github.com/nchandar/rex-agent-status/internal/harness/pi"
)

// runLive starts the live pane. Rex being unreachable is the pane's problem,
// not a startup error: the banner shows and retries until q. dev turns on the
// diagnostic overlay, which production never draws.
func runLive(args []string, dev bool, _ io.Writer, stderr io.Writer) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	themeName := fs.String("theme", "", "theme name")
	layoutName := fs.String("layout", "", "auto, side, stack or board")
	outlineName := fs.String("outline", "", "neutral or state")
	surfaceName := fs.String("surface", "", "transparent or solid")
	all := fs.Bool("all", false, "show all sessions")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("run: unexpected argument %q", fs.Arg(0))
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(stderr, "agent-status: config:", err)
	}
	palette := livePalette(*themeName, cfg.Theme, stderr)
	layout, outline, surface, err := resolveChrome(*layoutName, *outlineName, *surfaceName, cfg)
	if err != nil {
		return err
	}

	runner := &rex.Exec{}
	ctx := context.Background()
	session := app.CurrentSession(ctx, runner, os.Getenv)
	label := app.SessionLabel(ctx, runner, session)

	m := app.New(app.Config{
		Source:       rex.New(runner, rex.Config{}),
		Runner:       runner,
		Lookup:       harness.Lookup,
		LookupName:   harness.LookupName,
		Session:      session,
		SessionLabel: label,
		Scope:        liveScope(*all, cfg.Scope, session),
		Palette:      palette,
		Layout:       layout,
		Outline:      outline,
		Surface:      surface,
		Dev:          dev,
	})
	if err := runProgram(tea.NewProgram(m)); err != nil {
		m.Stop()
		return err
	}
	m.Stop()
	return nil
}

func liveScope(all bool, configured model.Scope, session string) model.Scope {
	if all || session == "" {
		return model.ScopeAll
	}
	return configured
}

// errPanicHint is the one line a user needs after a panic, and the same line
// main's own recover prints.
var errPanicHint = errors.New("internal error; run agent-status doctor --report")

// runProgram runs the Bubble Tea loop. Bubble Tea catches Update and View
// panics itself, prints the raw value and stack, and returns ErrProgramPanic,
// so the Run return is the only place the app can log and count one.
func runProgram(prog *tea.Program) error {
	if _, err := prog.Run(); err != nil {
		if errors.Is(err, tea.ErrProgramPanic) {
			// Bubble Tea already restored once; repeat it because a panic can
			// land between its restore and the terminal leaving raw mode.
			_ = prog.ReleaseTerminal()
			obs.Recovered("ui", err.Error())
			return errPanicHint
		}
		return err
	}
	return nil
}

// livePalette resolves --theme, then config, then the default.
func livePalette(flagName, configName string, stderr io.Writer) theme.Palette {
	if flagName != "" {
		p, err := theme.Load(flagName)
		if err == nil {
			return p
		}
		fmt.Fprintln(stderr, "agent-status: theme:", err)
		return theme.Default()
	}
	p, err := theme.Load(configName)
	if err != nil {
		fmt.Fprintln(stderr, "agent-status: theme:", err)
		return theme.Default()
	}
	return p
}
