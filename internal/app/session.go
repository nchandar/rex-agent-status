package app

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
	"strings"

	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/rex"
)

// sessionIDPattern is the shape every session id must have before it is
// compared or passed to rex.
var sessionIDPattern = regexp.MustCompile(`^session:[A-Za-z0-9-]+$`)

// CurrentSession finds the session the pane runs in. REX_BLOCK is set in a
// Rex pane; REX_SESSION and a single open session are fallbacks for scripts.
// Any Rex failure returns empty so the pane still starts and shows the banner.
func CurrentSession(ctx context.Context, runner rex.Runner, getenv func(string) string) string {
	if getenv == nil {
		getenv = os.Getenv
	}
	if block := strings.TrimSpace(getenv("REX_BLOCK")); block != "" {
		if id := sessionOfBlock(ctx, runner, block); id != "" {
			return id
		}
	}
	if id := strings.TrimSpace(getenv("REX_SESSION")); sessionIDPattern.MatchString(id) {
		return id
	}
	return singleSession(ctx, runner)
}

// SessionLabel resolves the session's human name from rex ls --json. An empty
// label or a failed lookup returns empty so the caller can fall back to the id.
func SessionLabel(ctx context.Context, runner rex.Runner, sessionID string) string {
	if sessionID == "" {
		return ""
	}
	var out struct {
		Sessions []struct {
			SessionID string `json:"session_id"`
			Label     string `json:"label"`
		} `json:"sessions"`
	}
	if !query(ctx, runner, &out, "ls", "--json") {
		return ""
	}
	for _, s := range out.Sessions {
		if strings.TrimSpace(s.SessionID) == sessionID {
			return model.Sanitize(s.Label)
		}
	}
	return ""
}

func sessionOfBlock(ctx context.Context, runner rex.Runner, block string) string {
	var out struct {
		SessionID string `json:"session_id"`
	}
	if !query(ctx, runner, &out, "block", "inspect", block, "--json") {
		return ""
	}
	id := strings.TrimSpace(out.SessionID)
	if !sessionIDPattern.MatchString(id) {
		return ""
	}
	return id
}

func singleSession(ctx context.Context, runner rex.Runner) string {
	var out struct {
		Sessions []struct {
			SessionID string `json:"session_id"`
		} `json:"sessions"`
	}
	if !query(ctx, runner, &out, "ls", "--json") || len(out.Sessions) != 1 {
		return ""
	}
	id := strings.TrimSpace(out.Sessions[0].SessionID)
	if !sessionIDPattern.MatchString(id) {
		return ""
	}
	return id
}

func query(ctx context.Context, runner rex.Runner, v any, args ...string) bool {
	if runner == nil {
		return false
	}
	out, err := runner.Output(ctx, args...)
	if err != nil {
		return false
	}
	return json.Unmarshal(out, v) == nil
}
