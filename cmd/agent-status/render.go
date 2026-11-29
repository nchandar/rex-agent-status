package main

import (
	"flag"
	"fmt"
	"io"
	"time"

	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/theme"
	"github.com/nchandar/rex-agent-status/internal/ui"
)

// renderMaxAgents caps the demo set the screenshot shots may ask for.
const renderMaxAgents = 12

// renderOptions is the hidden render command's input.
type renderOptions struct {
	width, height int
	layout        string
	agents        int
	theme         string
	scope         string
}

func parseRender(args []string) (renderOptions, error) {
	var o renderOptions
	fs := flag.NewFlagSet("render", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.IntVar(&o.width, "width", 100, "pane width in cells")
	fs.IntVar(&o.height, "height", 30, "pane height in rows")
	fs.StringVar(&o.layout, "layout", "auto", "auto, side, stack or board")
	fs.IntVar(&o.agents, "agents", 6, "demo agents, 1 to 12")
	fs.StringVar(&o.theme, "theme", "", "theme name")
	fs.StringVar(&o.scope, "scope", "session", "session or all")
	if err := fs.Parse(args); err != nil {
		return o, err
	}
	if fs.NArg() > 0 {
		return o, fmt.Errorf("render: unexpected argument %q", fs.Arg(0))
	}
	return o, nil
}

// runRender prints one ANSI frame so the screenshot script can capture a real
// render without Rex. Themes come from the flag only, which keeps shots stable
// on a machine with its own config.
func runRender(args []string, stdout io.Writer) error {
	o, err := parseRender(args)
	if err != nil {
		return err
	}
	if o.width < 1 || o.width > 400 {
		return fmt.Errorf("render: width %d: want 1 to 400", o.width)
	}
	if o.height < 1 || o.height > 200 {
		return fmt.Errorf("render: height %d: want 1 to 200", o.height)
	}
	if o.agents < 1 || o.agents > renderMaxAgents {
		return fmt.Errorf("render: agents %d: want 1 to %d", o.agents, renderMaxAgents)
	}
	layout, err := ui.ParseLayout(o.layout)
	if err != nil {
		return err
	}
	scope := model.ScopeSession
	switch o.scope {
	case "session":
	case "all":
		scope = model.ScopeAll
	default:
		return fmt.Errorf("render: scope %q: want session or all", o.scope)
	}
	palette := theme.Default()
	if o.theme != "" {
		if palette, err = theme.Load(o.theme); err != nil {
			return err
		}
	}
	frame := ui.Render(demoAgentsN(o.agents), ui.Options{
		Width:          o.width,
		Height:         o.height,
		Scope:          scope,
		CurrentSession: "dev-kit",
		Home:           homeDir(),
		Palette:        palette,
		Layout:         layout,
	})
	_, err = fmt.Fprintln(stdout, frame.String())
	return err
}

func demoAgentsN(n int) []model.Agent {
	all := append(demoAgents(), demoExtraAgents...)
	return all[:n]
}

// demoExtraAgents extends the six demo fixtures to twelve for dense shots.
var demoExtraAgents = []model.Agent{
	{ID: "01a2249c-0e31", SessionID: "shop", Session: "shop", Tab: "migrate billing", WindowLabel: "migrate billing", Title: "Migrate billing tables", Harness: "claude", Model: "opus-5-5", Effort: "high", State: model.Blocked, Kind: "permission", Age: 26 * time.Minute, Turns: 17, CtxPct: 83, TokensIn: 540000, TokensOut: 47000, Cache: 2100000, Doing: "Needs approval: go test ./internal/billing", Cwd: "~/git-projects/shop", Branch: "feat/billing", History: []model.Transition{{State: model.Blocked, Ago: 0}, {State: model.Working, Ago: 4 * time.Minute}, {State: model.Idle, Ago: 11 * time.Minute}}},
	{ID: "01a2248f-5a12", SessionID: "shop", Session: "shop", Tab: "write api docs", WindowLabel: "write api docs", Title: "Write docs/api.md", Harness: "codex", Model: "gpt-5.6-terra", Effort: "medium", State: model.Working, Age: 9 * time.Minute, Turns: 6, CtxPct: 37, TokensIn: 210000, TokensOut: 24000, Cache: 720000, Doing: "Writing docs/api.md", Cwd: "~/git-projects/shop", Branch: "docs/api", History: []model.Transition{{State: model.Working, Ago: 9 * time.Minute}, {State: model.Idle, Ago: 13 * time.Minute}}},
	{ID: "01a2245d-7b46", SessionID: "viewy", Session: "viewy", Tab: "refactor auth", WindowLabel: "refactor auth", Title: "Refactor the auth session", Harness: "opencode", Model: "gpt-5.5", State: model.Working, Age: 12 * time.Minute, Turns: 8, CtxPct: 51, TokensIn: 330000, TokensOut: 31000, Cache: 980000, Doing: "Editing internal/auth/session.go", Cwd: "~/git-projects/viewy", Branch: "refactor/auth", History: []model.Transition{{State: model.Working, Ago: 12 * time.Minute}, {State: model.Idle, Ago: 15 * time.Minute}}},
	{ID: "01a1d829-9c02", SessionID: "blog", Session: "blog", Tab: "fix flaky test", WindowLabel: "fix flaky test", Title: "Fix the flaky login test", Harness: "claude", Model: "opus-5-5", Effort: "max", State: model.Error, Age: 55 * time.Minute, Turns: 27, CtxPct: 91, TokensIn: 820000, TokensOut: 74000, Cache: 3100000, Doing: "Timed out after 30m", Cwd: "~/git-projects/blog", Branch: "fix/flaky-test", History: []model.Transition{{State: model.Error, Ago: 7 * time.Minute}, {State: model.Working, Ago: 21 * time.Minute}}},
	{ID: "01a224a8-2d77", SessionID: "dev-kit", Session: "dev-kit", Tab: "review pr 482", WindowLabel: "review pr 482", Title: "Review PR 482", Harness: "pi", State: model.Idle, Age: 33 * time.Minute, Turns: 4, CtxPct: 12, Approx: true, TokensIn: 42000, TokensOut: 5000, Cache: model.NA, Doing: "Waiting for input", Cwd: "~/dev-kit", Branch: "feat/render", History: []model.Transition{{State: model.Idle, Ago: 33 * time.Minute}, {State: model.Working, Ago: 41 * time.Minute}}},
	{ID: "01a224b2-6f18", SessionID: "dev-kit", Session: "dev-kit", Tab: "update changelog", WindowLabel: "update changelog", Title: "Update the changelog", Harness: "opencode", Model: "gpt-5.5", State: model.Done, Age: 6 * time.Minute, Turns: 2, CtxPct: 18, Approx: true, TokensIn: 61000, TokensOut: 6000, Cache: 150000, Doing: "Finished: changelog entry added", Cwd: "~/dev-kit", Branch: "main", History: []model.Transition{{State: model.Done, Ago: 6 * time.Minute}, {State: model.Working, Ago: 8 * time.Minute}}},
}
