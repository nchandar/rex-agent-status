package components

import (
	"strings"

	"github.com/nchandar/rex-agent-status/internal/theme"
)

// Panel is the bordered detail frame beside the wide table.
type Panel struct {
	width int
	p     theme.Palette
	lines []string
}

// NewPanel starts a panel that draws at exactly width cells.
func NewPanel(width int, p theme.Palette) *Panel {
	return &Panel{width: width, p: p}
}

// Line adds one interior line, fitting styled content to the frame.
func (p *Panel) Line(content string) {
	p.lines = append(p.lines, Span(p.p.Line, nil, false, "│")+Fit(content, p.width-2, nil)+Span(p.p.Line, nil, false, "│"))
}

// Title adds the purple session and tab heading.
func (p *Panel) Title(s string) {
	p.Line(" " + Fit(Span(p.p.Purple, nil, true, s), p.width-4, nil) + " ")
}

// KV adds a label and value row.
func (p *Panel) KV(label, value string) {
	p.Line(" " + Pad(Span(p.p.Dim, nil, false, label), 9) + " " + Fit(value, p.width-14, nil) + " ")
}

// Divider adds the dashed rule above the history.
func (p *Panel) Divider() {
	p.Line(" " + Span(p.p.Dim, nil, false, strings.Repeat("╌", p.width-4)) + " ")
}

// Box returns the frame with its border.
func (p *Panel) Box() []string {
	out := []string{Span(p.p.Line, nil, false, "╭"+strings.Repeat("─", p.width-2)+"╮")}
	out = append(out, p.lines...)
	return append(out, Span(p.p.Line, nil, false, "╰"+strings.Repeat("─", p.width-2)+"╯"))
}
