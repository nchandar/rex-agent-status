package rex

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/nchandar/rex-agent-status/internal/model"
)

type lsResponse struct {
	Sessions []struct {
		SessionID string `json:"session_id"`
		Label     string `json:"label"`
	} `json:"sessions"`
}

type blockList struct {
	Blocks []struct {
		BlockID  string `json:"block_id"`
		WindowID string `json:"window_id"`
	} `json:"blocks"`
}

type windowList struct {
	Windows []struct {
		WindowID string `json:"window_id"`
		Label    string `json:"label"`
		Layers   []struct {
			Blocks []struct {
				BlockID string `json:"block_id"`
			} `json:"blocks"`
		} `json:"layers"`
	} `json:"windows"`
}

type statusRecord struct {
	ID           string `json:"id"`
	State        string `json:"state"`
	App          string `json:"app"`
	EffectiveApp string `json:"effective_app"`
	Title        string `json:"title"`
	UpdatedAt    string `json:"updated_at"`
	Owner        struct {
		PID  int    `json:"pid"`
		Name string `json:"name"`
	} `json:"owner"`
}

type programStatus struct {
	Records []statusRecord `json:"records"`
}

type processInfo struct {
	Foreground struct {
		PID  int    `json:"pid"`
		Name string `json:"name"`
		Cwd  string `json:"cwd"`
	} `json:"foreground"`
}

func parseState(word string) model.State {
	switch strings.ToLower(strings.TrimSpace(word)) {
	case "working":
		return model.Working
	case "idle":
		return model.Idle
	case "blocked":
		return model.Blocked
	case "done":
		return model.Done
	case "error":
		return model.Error
	default:
		return model.Unknown
	}
}

func parseAge(now time.Time, stamp string) time.Duration {
	t, err := time.Parse(time.RFC3339, stamp)
	if err != nil || t.IsZero() {
		return 0
	}
	if d := now.Sub(t); d > 0 {
		return d
	}
	return 0
}

var eventNames = map[string]bool{
	EventBlockCreated:         true,
	EventBlockClosed:          true,
	EventWindowLabelChanged:   true,
	EventSessionLabelChanged:  true,
	EventSessionCreated:       true,
	EventSessionDestroyed:     true,
	EventProgramStatusChanged: true,
	EventProcessChanged:       true,
	EventTitleChanged:         true,
}

type eventWalker struct {
	name      string
	sessionID string
	blockID   string
	windowID  string
	label     string
}

// parseEvent walks the nested server envelope so version drift in intermediate
// wrappers does not lose the event name or ids.
func parseEvent(line []byte) (Event, bool) {
	var v any
	if err := json.Unmarshal(line, &v); err != nil {
		return Event{}, false
	}
	var w eventWalker
	w.walk(v)
	name := canonicalName(w.name)
	if name == "" {
		return Event{}, false
	}
	return Event{
		Type:      name,
		SessionID: w.sessionID,
		BlockID:   w.blockID,
		WindowID:  w.windowID,
		Label:     w.label,
	}, true
}

func (w *eventWalker) walk(v any) {
	switch t := v.(type) {
	case map[string]any:
		if s, ok := t["name"].(string); ok && eventNames[canonicalName(s)] {
			w.name = s
		}
		// Direct block/window/session events carry the name in "type".
		if s, ok := t["type"].(string); ok && w.name == "" && eventNames[canonicalName(s)] {
			w.name = s
		}
		if s, ok := t["session_id"].(string); ok && s != "" {
			w.sessionID = s
		}
		if s, ok := t["block_id"].(string); ok && s != "" {
			w.blockID = s
		}
		if s, ok := t["window_id"].(string); ok && s != "" {
			w.windowID = s
		}
		if s, ok := t["label"].(string); ok && s != "" {
			w.label = s
		}
		for _, x := range t {
			w.walk(x)
		}
	case []any:
		for _, x := range t {
			w.walk(x)
		}
	}
}

func canonicalName(s string) string {
	if eventNames[s] {
		return s
	}
	if i := strings.LastIndexByte(s, '.'); i >= 0 {
		if tail := s[i+1:]; eventNames[tail] {
			return tail
		}
	}
	return ""
}
