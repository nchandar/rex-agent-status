package ui

import (
	"slices"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/obs"
	"github.com/nchandar/rex-agent-status/internal/theme"
	"github.com/nchandar/rex-agent-status/internal/ui/components"
)

// tickMsg drives the working spinner at 1 Hz.
type tickMsg struct{}

// JumpMsg asks the app to focus the agent's block.
type JumpMsg struct{ Agent model.Agent }

// Config is the initial state of a live pane.
type Config struct {
	Agents              []model.Agent
	CurrentSession      string
	CurrentSessionLabel string
	// Home abbreviates a drawn cwd; empty leaves paths as given.
	Home    string
	Palette theme.Palette
	Scope   model.Scope
	Layout  LayoutMode
	Outline Outline
	Surface Surface
	// Dev turns on the diagnostic overlay and its key hint; production draws
	// neither, because a user cannot act on counters.
	Dev bool
}

// Model is the Bubble Tea state for the pane.
type Model struct {
	agents      []model.Agent
	scope       model.Scope
	current     string
	currentName string
	home        string
	palette     theme.Palette
	layout      LayoutMode
	outline     Outline
	surface     Surface
	width       int
	height      int
	sel         int
	selectedID  string
	spinner     int
	frame       Frame
	scroll      int
	partial     bool
	activity    []model.Activity
	query       string
	filtering   bool
	stateOn     bool
	stateFilter model.State
	unreachable string
	notice      string
	ticking     bool
	// pressSeen and dragged tell a click from a drag across its press and release.
	pressSeen bool
	dragged   bool
	// lastClickID and lastClickAt pair a click with its predecessor; now is
	// injectable so the window tests never sleep.
	lastClickID string
	lastClickAt time.Time
	now         func() time.Time
	// devMode is fixed at startup; debug is the overlay the user toggled.
	devMode bool
	debug   bool
	// renders counts frame builds so tests can prove one paint per change.
	renders int
}

// NewLive builds a pane from the resolved config. The model starts unsized:
// drawing a guessed frame before the first WindowSizeMsg is how a real pane
// flashes the wrong width.
func NewLive(c Config) Model {
	if c.CurrentSession == "" {
		// No session context: filtering to it would hide every row.
		c.Scope = model.ScopeAll
	}
	m := Model{
		agents:      c.Agents,
		scope:       c.Scope,
		current:     c.CurrentSession,
		currentName: c.CurrentSessionLabel,
		home:        c.Home,
		palette:     c.Palette,
		layout:      c.Layout,
		outline:     c.Outline,
		surface:     c.Surface,
		devMode:     c.Dev,
		now:         time.Now,
	}
	m.refresh()
	return m
}

// New builds a pane for the given agents and current session.
func New(agents []model.Agent, currentSession string, palette theme.Palette) Model {
	return NewLive(Config{Agents: agents, CurrentSession: currentSession, Palette: palette, Scope: model.ScopeSession})
}

// SetAgents swaps the data and keeps the selection valid. Identical data is
// ignored: a poll that changed nothing must not rebuild the frame.
func (m *Model) SetAgents(agents []model.Agent) {
	if agentsEqual(m.agents, agents) {
		return
	}
	m.agents = agents
	m.refresh()
}

// SetData applies the agents and the activity feed in one paint; two setters
// used to build the frame twice.
func (m *Model) SetData(agents []model.Agent, activity []model.Activity) {
	changed := !agentsEqual(m.agents, agents)
	if !changed && !activityEqual(m.activity, activity) {
		changed = true
	}
	if !changed {
		obs.FrameSkipped()
		return
	}
	m.agents = agents
	m.activity = append(m.activity[:0], activity...)
	m.refresh()
}

// agentsEqual compares the drawn fields plus history; it is a linear scan, far
// cheaper than a frame build.
func agentsEqual(a, b []model.Agent) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !agentEqual(a[i], b[i]) {
			return false
		}
	}
	return true
}

func agentEqual(x, y model.Agent) bool {
	return x.ID == y.ID &&
		x.PID == y.PID &&
		x.SessionID == y.SessionID &&
		x.Session == y.Session &&
		x.Tab == y.Tab &&
		x.WindowLabel == y.WindowLabel &&
		x.Title == y.Title &&
		x.WindowID == y.WindowID &&
		x.Harness == y.Harness &&
		x.Model == y.Model &&
		x.Effort == y.Effort &&
		x.State == y.State &&
		x.Kind == y.Kind &&
		x.Age == y.Age &&
		x.Turns == y.Turns &&
		x.CtxPct == y.CtxPct &&
		x.Approx == y.Approx &&
		x.TokensIn == y.TokensIn &&
		x.TokensOut == y.TokensOut &&
		x.Cache == y.Cache &&
		x.Doing == y.Doing &&
		x.Cwd == y.Cwd &&
		x.CwdRaw == y.CwdRaw &&
		x.Branch == y.Branch &&
		slices.Equal(x.History, y.History)
}

func activityEqual(a, b []model.Activity) bool {
	return slices.Equal(a, b)
}

// SetUnreachable shows or clears the connection banner.
func (m *Model) SetUnreachable(msg string) {
	if m.unreachable == msg {
		return
	}
	m.unreachable = msg
	m.refresh()
}

// SetNotice shows or clears a one-line message such as a refused jump.
func (m *Model) SetNotice(msg string) {
	if m.notice == msg {
		return
	}
	m.notice = msg
	m.refresh()
}

// SetActivity replaces the activity feed shown under the list.
func (m *Model) SetActivity(events []model.Activity) {
	m.activity = append(m.activity[:0], events...)
	m.refresh()
}

// SetChrome applies layout, outline and surface choices at runtime.
func (m *Model) SetChrome(l LayoutMode, o Outline, s Surface) {
	if m.layout == l && m.outline == o && m.surface == s {
		return
	}
	m.layout, m.outline, m.surface = l, o, s
	m.refresh()
}

// Scope reports which sessions the pane is showing.
func (m Model) Scope() model.Scope { return m.scope }

// Notice is the current one-line message, empty when there is none.
func (m Model) Notice() string { return m.notice }

// Selected returns the visible agent under the cursor.
func (m Model) Selected() (model.Agent, bool) {
	list := Visible(m.agents, m.options())
	if m.sel < 0 || m.sel >= len(list) {
		return model.Agent{}, false
	}
	return list[m.sel], true
}

func (m Model) options() Options {
	return Options{
		Width:               m.width,
		Height:              m.height,
		Scope:               m.scope,
		CurrentSession:      m.current,
		CurrentSessionLabel: m.currentName,
		Home:                m.home,
		Selected:            m.sel,
		Spinner:             m.spinner,
		Palette:             m.palette,
		Layout:              m.layout,
		Outline:             m.outline,
		Surface:             m.surface,
		Scroll:              m.scroll,
		Partial:             m.partial,
		Activity:            m.activity,
		Query:               m.query,
		Filtering:           m.filtering,
		StateOn:             m.stateOn,
		StateFilter:         m.stateFilter,
		Unreachable:         m.unreachable,
		Notice:              m.notice,
		Dev:                 m.devMode,
		Debug:               m.debug && m.devMode,
	}
}

func (m *Model) refresh() {
	list := Visible(m.agents, m.options())
	idx := -1
	if m.selectedID != "" {
		for i := range list {
			if list[i].ID == m.selectedID {
				idx = i
				break
			}
		}
	}
	if idx < 0 {
		// The selected agent is gone; keep the cursor near its last row.
		idx = min(max(m.sel, 0), max(0, len(list)-1))
	}
	m.sel = idx
	if len(list) == 0 {
		m.selectedID = ""
	} else {
		m.selectedID = list[m.sel].ID
	}
	start := time.Now()
	m.frame = Render(m.agents, m.options())
	obs.FrameBuild(time.Since(start), m.width, m.height, len(list))
	m.renders++
	m.scroll = m.frame.Offset
}

// hasWorking reports whether any visible agent is working, in or out of the
// window; the header counts animate from it too.
func (m Model) hasWorking() bool {
	for _, a := range Visible(m.agents, m.options()) {
		if a.State == model.Working {
			return true
		}
	}
	return false
}

// visibleWorking reports whether any spinner glyph is drawn, in a card or in
// the header counts, so a tick that moves nothing on screen can skip the
// frame rebuild while one that moves the header glyph still redraws.
func (m Model) visibleWorking() bool {
	for _, l := range m.frame.Lines {
		if components.HasSpinner(l.Text) {
			return true
		}
	}
	return false
}

// Init starts the spinner only when a visible agent is working.
func (m Model) Init() tea.Cmd {
	return m.tick()
}

func (m Model) tick() tea.Cmd {
	if !m.hasWorking() {
		return nil
	}
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return tickMsg{} })
}

// EnsureTick starts the spinner when live data first brings in working agents.
// It never starts a second tick while one is pending.
func (m *Model) EnsureTick() tea.Cmd {
	if m.ticking || !m.hasWorking() {
		return nil
	}
	m.ticking = true
	return m.tick()
}

// Update handles keys, clicks, resizes and the spinner tick.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.refresh()
	case tea.KeyPressMsg:
		if msg.Mod == tea.ModCtrl && msg.Code == 'c' {
			return m, tea.Quit
		}
		if m.filtering {
			m.typeFilter(msg)
			return m, nil
		}
		switch msg.String() {
		case "q":
			return m, tea.Quit
		case "enter":
			if a, ok := m.Selected(); ok {
				return m, jump(a)
			}
		case "/":
			m.filtering = true
			m.refresh()
		case "f":
			m.cycleState()
		case "j", "down":
			m.move(1)
		case "k", "up":
			m.move(-1)
		case "pgdown":
			m.scrollBy(max(1, (m.height-8)/2))
		case "pgup":
			m.scrollBy(-max(1, (m.height-8)/2))
		case "home":
			m.moveTo(0)
		case "end":
			m.moveTo(len(Visible(m.agents, m.options())) - 1)
		case "a":
			if m.current == "" {
				m.scope = model.ScopeAll
			} else if m.scope == model.ScopeAll {
				m.scope = model.ScopeSession
			} else {
				m.scope = model.ScopeAll
			}
			m.refresh()
		case "D":
			if m.devMode {
				m.debug = !m.debug
				m.refresh()
			}
		}
	case tea.MouseWheelMsg:
		switch msg.Button {
		case tea.MouseWheelDown:
			m.scrollBy(3)
		case tea.MouseWheelUp:
			m.scrollBy(-3)
		}
	case tea.MouseMotionMsg:
		// Motion between a press and its release turns the gesture into a drag.
		if m.pressSeen {
			m.dragged = true
		}
		return m, nil
	case tea.MouseClickMsg:
		if msg.Button != tea.MouseLeft {
			return m, nil
		}
		// Wait for the release: a drag starts with the same press.
		m.pressSeen, m.dragged = true, false
		return m, nil
	case tea.MouseReleaseMsg:
		if msg.Button != tea.MouseLeft {
			return m, nil
		}
		pressed, dragged := m.pressSeen, m.dragged
		m.pressSeen, m.dragged = false, false
		if pressed && dragged {
			return m, nil
		}
		// Rex eats the press that focuses an unfocused pane, so a release with
		// no press before it is the user's click.
		return m, m.click(msg.X, msg.Y)
	case tickMsg:
		m.ticking = false
		if !m.hasWorking() {
			return m, nil
		}
		m.ticking = true
		m.spinner++
		if m.visibleWorking() {
			m.refresh()
		}
		return m, m.tick()
	}
	return m, nil
}

// doubleClickWindow is the longest gap between two clicks on one card that
// still jumps: long enough for a deliberate double click, short enough that two
// separate selections never pair.
const doubleClickWindow = 400 * time.Millisecond

// click selects the card under x,y; a second click on the same card within
// doubleClickWindow jumps. Enter still jumps on the visible selection.
func (m *Model) click(x, y int) tea.Cmd {
	if y < 0 || y >= len(m.frame.Lines) {
		m.lastClickID, m.lastClickAt = "", time.Time{}
		return nil
	}
	i := m.frame.Lines[y].AgentAt(x)
	if i < 0 {
		m.lastClickID, m.lastClickAt = "", time.Time{}
		return nil
	}
	list := Visible(m.agents, m.options())
	if i >= len(list) {
		return nil
	}
	a := list[i]
	m.sel, m.selectedID = i, a.ID
	m.partial = false
	m.refresh()
	now := m.now()
	if m.lastClickID == a.ID && now.Sub(m.lastClickAt) <= doubleClickWindow {
		// Clear the pair so a third quick click starts a new one.
		m.lastClickID, m.lastClickAt = "", time.Time{}
		return jump(a)
	}
	m.lastClickID, m.lastClickAt = a.ID, now
	return nil
}

func (m *Model) move(delta int) {
	list := Visible(m.agents, m.options())
	if len(list) == 0 {
		m.sel, m.selectedID = 0, ""
		return
	}
	m.sel = min(max(0, m.sel+delta), len(list)-1)
	m.selectedID = list[m.sel].ID
	m.partial = false
	m.refresh()
}

// moveTo jumps the cursor to an absolute row and recenters the viewport.
func (m *Model) moveTo(i int) {
	list := Visible(m.agents, m.options())
	if len(list) == 0 {
		m.sel, m.selectedID = 0, ""
		return
	}
	m.sel = min(max(0, i), len(list)-1)
	m.selectedID = list[m.sel].ID
	m.partial = false
	m.refresh()
}

// scrollBy moves the viewport without moving the cursor; the renderer still
// keeps the selected card visible.
func (m *Model) scrollBy(delta int) {
	if delta == 0 {
		return
	}
	m.scroll = max(0, m.scroll+delta)
	m.partial = true
	m.refresh()
}

// jump defers the Rex call to the app so the UI goroutine never blocks on it.
func jump(a model.Agent) tea.Cmd {
	return func() tea.Msg { return JumpMsg{Agent: a} }
}

func (m *Model) typeFilter(msg tea.KeyPressMsg) {
	switch msg.Code {
	case tea.KeyEscape:
		m.query = ""
		m.filtering = false
	case tea.KeyEnter:
		m.filtering = false
	case tea.KeyBackspace:
		if r := []rune(m.query); len(r) > 0 {
			m.query = string(r[:len(r)-1])
		}
	default:
		if msg.Text != "" && unicode.IsPrint([]rune(msg.Text)[0]) {
			m.query += msg.Text
		}
	}
	m.refresh()
}

// cycleState walks every state then back to unfiltered.
func (m *Model) cycleState() {
	if !m.stateOn {
		m.stateOn, m.stateFilter = true, model.Blocked
	} else if m.stateFilter >= model.Unknown {
		m.stateOn = false
	} else {
		m.stateFilter++
	}
	m.refresh()
}

// View draws the pane on the alternate screen and turns on click reporting.
func (m Model) View() tea.View {
	v := tea.NewView(m.frame.String())
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	return v
}
