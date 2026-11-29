// Package jump focuses the Rex block of a selected agent.
package jump

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"time"

	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/rex"
)

// ErrNoWindow means no Rex app window could move to the target, so the jump
// reached only rex focus. The UI turns it into a one-line notice.
var ErrNoWindow = errors.New("no Rex window found")

// Session and block ids are passed to rex as positionals; anything outside
// this shape is refused rather than risk rex reading it as a flag.
var (
	sessionIDPattern = regexp.MustCompile(`^session:[A-Za-z0-9-]+$`)
	blockIDPattern   = regexp.MustCompile(`^block:[A-Za-z0-9-]+$`)
	windowIDPattern  = regexp.MustCompile(`^window:[A-Za-z0-9-]+$`)
	// clientIDPattern guards the -C value that selects the app client.
	clientIDPattern = regexp.MustCompile(`^client:[A-Za-z0-9-]+$`)
)

// Focuser focuses blocks through rex.
type Focuser struct {
	Runner rex.Runner
}

// Jump moves the Rex app to the agent's window and focuses its block. Focus
// alone changes only the server's focus, so the app keeps drawing its old
// view; session.select is what switches the user's screen.
func (f *Focuser) Jump(ctx context.Context, currentSession string, a model.Agent) error {
	if a.ID == "" {
		return errors.New("jump: agent has no block")
	}
	if !blockIDPattern.MatchString(a.ID) {
		return fmt.Errorf("jump: invalid block id %q", a.ID)
	}
	if !sessionIDPattern.MatchString(a.SessionID) {
		return fmt.Errorf("jump: invalid session id %q", a.SessionID)
	}
	if a.WindowID != "" && !windowIDPattern.MatchString(a.WindowID) {
		return fmt.Errorf("jump: invalid window id %q", a.WindowID)
	}

	apps, err := f.appClients(ctx, currentSession, a.SessionID)
	if err != nil {
		return err
	}
	// No app at all: focus is all there is, and there is nothing to warn about.
	if apps.total == 0 {
		return f.focus(ctx, a)
	}
	for _, client := range apps.attached {
		args := []string{"-C", client, "do", "session.select", "session_id=" + a.SessionID}
		if a.WindowID != "" {
			args = append(args, "window_id="+a.WindowID)
		}
		if _, err := f.Runner.Output(ctx, args...); err == nil {
			return f.focus(ctx, a)
		}
	}
	if err := f.focus(ctx, a); err != nil {
		return err
	}
	return ErrNoWindow
}

func (f *Focuser) focus(ctx context.Context, a model.Agent) error {
	_, err := f.Runner.Output(ctx, "focus", "-s", a.SessionID, a.ID)
	return err
}

type appClients struct {
	total    int      // every connected app client on the server
	attached []string // those showing the pane's session, newest first
}

// appClients lists the app clients that can move the user's screen: the ones
// showing the pane's session or the target session, newest first.
func (f *Focuser) appClients(ctx context.Context, currentSession, targetSession string) (appClients, error) {
	out, err := f.Runner.Output(ctx, "client", "ls", "--json")
	if err != nil {
		return appClients{}, fmt.Errorf("jump: list clients: %w", err)
	}
	var reply struct {
		Clients []struct {
			ClientID        string    `json:"client_id"`
			ConnectedAt     time.Time `json:"connected_at"`
			ConnectionState string    `json:"connection_state"`
			SessionIDs      []string  `json:"session_ids"`
			Info            struct {
				Kind string `json:"kind"`
			} `json:"info"`
		} `json:"clients"`
	}
	if err := json.Unmarshal(out, &reply); err != nil {
		return appClients{}, fmt.Errorf("jump: decode clients: %w", err)
	}

	type candidate struct {
		id string
		at time.Time
	}
	var apps appClients
	var attached []candidate
	for _, c := range reply.Clients {
		if c.Info.Kind != "app" {
			continue
		}
		if c.ConnectionState != "" && c.ConnectionState != "connected" {
			continue
		}
		apps.total++
		if !clientIDPattern.MatchString(c.ClientID) {
			continue
		}
		if !contains(c.SessionIDs, currentSession) && !contains(c.SessionIDs, targetSession) {
			continue
		}
		attached = append(attached, candidate{id: c.ClientID, at: c.ConnectedAt})
	}
	sort.SliceStable(attached, func(i, j int) bool { return attached[i].at.After(attached[j].at) })
	for _, c := range attached {
		apps.attached = append(apps.attached, c.id)
	}
	return apps, nil
}

func contains(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}
