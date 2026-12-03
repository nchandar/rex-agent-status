package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/nchandar/rex-agent-status/internal/app"
	"github.com/nchandar/rex-agent-status/internal/obs"
	"github.com/nchandar/rex-agent-status/internal/place"
	"github.com/nchandar/rex-agent-status/internal/rex"
)

// runPlace maps open, close and toggle onto the placement package. A dev open
// passes --dev to the pane it starts, because the child reads only its argv.
func runPlace(verb string, args []string, dev bool, stderr io.Writer) (err error) {
	defer func() {
		if r := recover(); r != nil {
			obs.Recovered("place", r)
			err = errors.New("place: internal error")
		}
	}()
	fs := flag.NewFlagSet(verb, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	pane := fs.Bool("pane", false, "split beside the current pane")
	tab := fs.Bool("tab", false, "open in a new tab")
	var all *bool
	if verb != "close" {
		all = fs.Bool("all", false, "show all sessions in a new pane")
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("%s: unexpected argument %q", verb, fs.Arg(0))
	}
	if *pane && *tab {
		return errors.New("choose one of --pane or --tab")
	}
	mode := place.Pane
	if *tab {
		mode = place.Tab
	}

	runner := &rex.Exec{}
	ctx := context.Background()
	session := app.CurrentSession(ctx, runner, os.Getenv)
	if session == "" {
		return errors.New("not inside a rex session (REX_BLOCK is unset)")
	}
	program := paneProgram(dev)
	if all != nil && *all {
		program = append(program, "--all")
	}
	p, err := place.New(runner, place.Config{Session: session, Origin: os.Getenv("REX_BLOCK"), Program: program})
	if err != nil {
		return err
	}
	start := time.Now()
	switch verb {
	case "open":
		err = p.Open(ctx, mode)
	case "close":
		err = p.Close(ctx)
	default:
		err = p.Toggle(ctx, mode)
	}
	obs.PlaceResult(verb, placeClass(err), time.Since(start), err)
	return err
}

// placeClass names a placement outcome for the log without its error text.
func placeClass(err error) string {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, place.ErrWorkerTab):
		return "worker_tab"
	case errors.Is(err, place.ErrBusy):
		return "busy"
	case errors.Is(err, place.ErrUnsafeLock):
		return "unsafe_lock"
	default:
		return "failed"
	}
}

// paneProgram is the command the new pane runs: this very binary by absolute
// path, because the Rex server does not inherit the shell PATH. A dev pane also
// carries --dev, since the flag is not exported to the child any other way.
func paneProgram(dev bool) []string {
	argv := []string{"agent-status"}
	if exe, err := os.Executable(); err == nil {
		argv = []string{exe}
	}
	if dev {
		argv = append(argv, "--dev")
	}
	return argv
}
