package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/nchandar/rex-agent-status/internal/config"
	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/theme"
	"github.com/nchandar/rex-agent-status/internal/ui"
)

// demoAgents mirrors the approved mock fixture set.
func demoAgents() []model.Agent {
	return []model.Agent{
		{ID: "01a2248b-0507", SessionID: "dev-kit", Session: "dev-kit", Tab: "build slice 1", WindowLabel: "build slice 1", Title: "go test ./... after the rename", Harness: "claude", Model: "sonnet-5-5", Effort: "high", State: model.Blocked, Kind: "permission", Age: 18 * time.Minute, Turns: 14, CtxPct: 78, TokensIn: 412000, TokensOut: 38000, Cache: 1900000, Doing: "Needs approval: run go test ./...", Cwd: "~/dev-kit", Branch: "feat/agent-status", History: []model.Transition{{State: model.Blocked, Ago: 0}, {State: model.Working, Ago: 2 * time.Minute}, {State: model.Idle, Ago: 6 * time.Minute}}},
		{ID: "01a2247b-1c74", SessionID: "dev-kit", Session: "dev-kit", Tab: "Window 6cf52bdf", WindowLabel: "Window 6cf52bdf", Title: "Herder plugin research and plan for Rex", Harness: "codex", Model: "gpt-5.6-terra", Effort: "medium", State: model.Working, Age: 7 * time.Minute, Turns: 5, CtxPct: 41, TokensIn: 188000, TokensOut: 21000, Cache: 640000, Doing: "Editing bin/spawn: write run/<id>.meta", Cwd: "~/dev-kit", Branch: "main", History: []model.Transition{{State: model.Working, Ago: 7 * time.Minute}, {State: model.Idle, Ago: 9 * time.Minute}, {State: model.Working, Ago: 14 * time.Minute}}},
		{ID: "01a2243c-75bd", SessionID: "dev-kit", Session: "dev-kit", Tab: "research scout", WindowLabel: "research scout", Title: "Scouting the Rex event feed", Harness: "opencode", Model: "gpt-5.5", State: model.Working, Age: 3 * time.Minute, Turns: 3, CtxPct: 23, Approx: true, TokensIn: 96000, TokensOut: 9000, Cache: 210000, Doing: "Reading rexboard docs/agent-status.md", Cwd: "~/dev-kit", Branch: "main", History: []model.Transition{{State: model.Working, Ago: 3 * time.Minute}, {State: model.Idle, Ago: 4 * time.Minute}}},
		{ID: "01a22445-00f7", SessionID: "viewy", Session: "viewy", Tab: "try layout", WindowLabel: "try layout", Title: "Layout pass on the narrow pane", Harness: "pi", State: model.Idle, Age: 41 * time.Minute, Turns: 9, CtxPct: 9, Approx: true, TokensIn: 30000, TokensOut: 4000, Cache: model.NA, Doing: "Waiting for input", Cwd: "~/git-projects/viewy", Branch: "wip/layout", History: []model.Transition{{State: model.Idle, Ago: 12 * time.Minute}, {State: model.Working, Ago: 19 * time.Minute}}},
		{ID: "01a2247b-2c07", SessionID: "viewy", Session: "viewy", Tab: "fix login bug", WindowLabel: "fix login bug", Title: "Fix login bug", Harness: "claude", Model: "opus-5-5", Effort: "max", State: model.Done, Age: time.Hour, Turns: 31, CtxPct: 64, TokensIn: 1100000, TokensOut: 88000, Cache: 4200000, Doing: "Finished: 3 files changed, tests green", Cwd: "~/git-projects/viewy", Branch: "fix/login", History: []model.Transition{{State: model.Done, Ago: 5 * time.Minute}, {State: model.Working, Ago: 52 * time.Minute}}},
		{ID: "01a1d828-363d", SessionID: "blog", Session: "blog", Tab: "draft post", WindowLabel: "draft post", Title: "Draft post three", Harness: "codex", Model: "gpt-5.6-terra", Effort: "high", State: model.Error, Age: 2 * time.Hour, Turns: 22, CtxPct: 88, TokensIn: 930000, TokensOut: 61000, Cache: 2800000, Doing: "Rate limited, retry in 4m", Cwd: "~/git-projects/blog", Branch: "draft/post-3", History: []model.Transition{{State: model.Error, Ago: time.Minute}, {State: model.Working, Ago: 9 * time.Minute}}},
	}
}

func demoModel(p theme.Palette) ui.Model {
	return ui.New(demoAgents(), "dev-kit", p)
}

// homeDir abbreviates demo paths that start with the user's home directory.
func homeDir() string {
	home, _ := os.UserHomeDir()
	return home
}

// demoFlags parses every flag demo shares with the live pane, once per caller,
// so neither half rejects the other half's flags.
func demoFlags(args []string) (themeName, layoutName, outlineName, surfaceName string, err error) {
	fs := flag.NewFlagSet("demo", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	theme := fs.String("theme", "", "theme name")
	layout := fs.String("layout", "", "auto, side, stack or board")
	outline := fs.String("outline", "", "neutral or state")
	surface := fs.String("surface", "", "transparent or solid")
	if err := fs.Parse(args); err != nil {
		return "", "", "", "", err
	}
	return *theme, *layout, *outline, *surface, nil
}

// demoPalette resolves --theme, then config, then the default.
func demoPalette(args []string) (theme.Palette, error) {
	name, _, _, _, err := demoFlags(args)
	if err != nil {
		return theme.Default(), err
	}
	if name != "" {
		return theme.Load(name)
	}

	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "agent-status: config:", err)
	}
	p, err := theme.Load(cfg.Theme)
	if err != nil {
		fmt.Fprintln(os.Stderr, "agent-status: theme:", err)
		return theme.Default(), nil
	}
	return p, nil
}

func runDemo(args []string) error {
	p, err := demoPalette(args)
	if err != nil {
		return err
	}
	layout, outline, surface, err := demoChrome(args)
	if err != nil {
		return err
	}
	m := ui.NewLive(ui.Config{
		Agents:         demoAgents(),
		CurrentSession: "dev-kit",
		Home:           homeDir(),
		Palette:        p,
		Scope:          model.ScopeSession,
		Layout:         layout,
		Outline:        outline,
		Surface:        surface,
	})
	_, err = tea.NewProgram(m).Run()
	return err
}

// demoChrome resolves --layout, --outline and --surface over config.
func demoChrome(args []string) (ui.LayoutMode, ui.Outline, ui.Surface, error) {
	_, layout, outline, surface, err := demoFlags(args)
	if err != nil {
		return ui.LayoutAuto, ui.OutlineNeutral, ui.SurfaceTransparent, err
	}
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "agent-status: config:", err)
	}
	return resolveChrome(layout, outline, surface, cfg)
}
