// Package ui draws the agent pane and drives its Bubble Tea model.
package ui

import (
	"fmt"
	"strings"

	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/theme"
)

// LayoutMode is the arrangement the user asked for; auto picks per size.
type LayoutMode int

const (
	LayoutAuto LayoutMode = iota
	LayoutSide
	LayoutStack
	LayoutBoard
)

func (m LayoutMode) String() string {
	switch m {
	case LayoutSide:
		return "side"
	case LayoutStack:
		return "stack"
	case LayoutBoard:
		return "board"
	default:
		return "auto"
	}
}

// ParseLayout reads the config spelling of a layout.
func ParseLayout(s string) (LayoutMode, error) {
	switch s {
	case "", "auto":
		return LayoutAuto, nil
	case "side":
		return LayoutSide, nil
	case "stack":
		return LayoutStack, nil
	case "board":
		return LayoutBoard, nil
	default:
		return LayoutAuto, fmt.Errorf("layout %q: want auto, side, stack or board", s)
	}
}

// Outline controls whether card borders take the rule colour or the state colour.
type Outline int

const (
	OutlineNeutral Outline = iota
	OutlineState
)

func (o Outline) String() string {
	if o == OutlineState {
		return "state"
	}
	return "neutral"
}

// ParseOutline reads the config spelling of an outline.
func ParseOutline(s string) (Outline, error) {
	switch s {
	case "", "neutral":
		return OutlineNeutral, nil
	case "state":
		return OutlineState, nil
	default:
		return OutlineNeutral, fmt.Errorf("outline %q: want neutral or state", s)
	}
}

// Surface controls whether the pane paints the theme background.
type Surface int

const (
	SurfaceTransparent Surface = iota
	SurfaceSolid
)

func (s Surface) String() string {
	if s == SurfaceSolid {
		return "solid"
	}
	return "transparent"
}

// ParseSurface reads the config spelling of a surface.
func ParseSurface(s string) (Surface, error) {
	switch s {
	case "", "transparent":
		return SurfaceTransparent, nil
	case "solid":
		return SurfaceSolid, nil
	default:
		return SurfaceTransparent, fmt.Errorf("surface %q: want transparent or solid", s)
	}
}

// Options is everything a render depends on. It is pure input: same in, same out.
type Options struct {
	Width  int
	Height int
	Scope  model.Scope
	// CurrentSessionLabel is the human session name; CurrentSession is the id.
	CurrentSession      string
	CurrentSessionLabel string
	// Home abbreviates a cwd drawn under it to "~". Empty draws paths as given.
	Home     string
	Selected int
	Spinner  int
	Palette  theme.Palette
	Layout   LayoutMode
	Outline  Outline
	Surface  Surface
	// Scroll is the first list row to show; the selection always stays visible.
	Scroll int
	// Partial lets the wheel move inside a tall selected card; j/k still shows it whole.
	Partial bool
	// Activity is the cross-agent feed, newest first; empty falls back to history.
	Activity []model.Activity
	// Query keeps rows whose text contains it, case-insensitively.
	Query string
	// Filtering draws the query as an open input.
	Filtering bool
	// StateOn keeps only rows in StateFilter.
	StateOn     bool
	StateFilter model.State
	// Unreachable and Notice are one-line status messages.
	Unreachable string
	Notice      string
	// Debug replaces the body with the local metrics panel; Dev is the mode that
	// makes the panel reachable. Production sets neither.
	Dev   bool
	Debug bool
}

// Hit is one clickable x-range on a frame row.
type Hit struct {
	Agent  int
	X0, X1 int
}

// Line is one drawn row. Hits carry the agents under it, left to right, so a
// board row can hold one agent per column.
type Line struct {
	Text string
	Hits []Hit
}

// AgentAt returns the agent under column x, or -1.
func (l Line) AgentAt(x int) int {
	for _, h := range l.Hits {
		if x >= h.X0 && x < h.X1 {
			return h.Agent
		}
	}
	return -1
}

// Frame is the rendered pane, line by line, so mouse hit-testing stays pure.
type Frame struct {
	Lines []Line
	// Offset is the list scroll the render actually used.
	Offset int
}

// String joins the lines for a Bubble Tea view.
func (f Frame) String() string {
	out := make([]string, len(f.Lines))
	for i, l := range f.Lines {
		out[i] = l.Text
	}
	return strings.Join(out, "\n")
}

// SizeClass is the width tier the mock defines.
type SizeClass int

const (
	XS SizeClass = iota
	S
	M
	L
	XL
)

func (c SizeClass) String() string {
	return [...]string{"XS", "S", "M", "L", "XL"}[c]
}

// ClassOf maps the real pane width to its size class.
func ClassOf(width int) SizeClass {
	switch {
	case width < 36:
		return XS
	case width < 60:
		return S
	case width < 100:
		return M
	case width < 140:
		return L
	default:
		return XL
	}
}

// Visible filters by scope, state and query, then orders by urgency.
func Visible(agents []model.Agent, o Options) []model.Agent {
	list := model.Filter(agents, o.Scope, o.CurrentSession)
	query := strings.ToLower(model.Clip(strings.TrimSpace(o.Query)))
	out := make([]model.Agent, 0, len(list))
	for _, a := range list {
		if o.StateOn && a.State != o.StateFilter {
			continue
		}
		if query != "" && !matches(a, query, o.Home) {
			continue
		}
		out = append(out, a)
	}
	return model.Sorted(out)
}

// matches searches the fields a row draws plus the context a user would type.
// Fields and query are clipped first: untrusted text must not make a frame
// linear in its raw size.
func matches(a model.Agent, query, home string) bool {
	hay := strings.ToLower(strings.Join([]string{
		model.Clip(a.Session), AgentName(a, home), model.Clip(a.Harness), model.Clip(a.Model),
		model.Clip(a.Doing), model.Clip(a.Kind), model.Clip(a.Cwd), model.Clip(a.Branch),
	}, "\n"))
	return strings.Contains(hay, query)
}

// Layout draws the pane for one arrangement. A new arrangement is one new file.
type Layout interface {
	Draw(agents []model.Agent, o Options) Frame
	Name() string
}

// LayoutFor picks the arrangement for the size, count and requested mode.
func LayoutFor(o Options, count int) Layout {
	switch ClassOf(o.Width) {
	case XS, S, M:
		// Narrow panes are always stacked cards; side and board need width.
		return stackLayout{}
	}
	switch o.Layout {
	case LayoutBoard:
		return boardLayout{}
	case LayoutStack:
		return stackLayout{}
	case LayoutSide:
		return sideLayout{}
	default:
		return autoPick(o, count)
	}
}

const tallHeight = 40

// Render picks the layout for the options and draws exactly Width x Height.
func Render(agents []model.Agent, o Options) Frame {
	if o.Width <= 0 || o.Height <= 0 {
		// No size yet: drawing a guessed frame is worse than drawing nothing.
		return Frame{}
	}
	list := Visible(agents, o)
	return LayoutFor(o, len(list)).Draw(agents, o)
}

// blankFrame is the exact-size fallback for panes too small for chrome.
func blankFrame(w, h int, d drawer) Frame {
	if w <= 0 || h <= 0 {
		return Frame{}
	}
	lines := make([]Line, h)
	for i := range lines {
		lines[i] = Line{Text: d.fit("", w)}
	}
	return Frame{Lines: lines}
}
