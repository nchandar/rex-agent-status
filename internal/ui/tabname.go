package ui

import (
	"path"
	"regexp"
	"strings"

	"github.com/nchandar/rex-agent-status/internal/model"
)

// rexDefaultWindow matches the label Rex gives a new window; it names nothing.
var rexDefaultWindow = regexp.MustCompile(`^Window [0-9a-f]{8}$`)

// AgentTitle is the title part of a card name: a user-set window label, else a
// pane title that names the work. Empty means the name shows only the session.
func AgentTitle(a model.Agent, home string) string {
	label := rawWindowLabel(a)
	if label != "" && !rexDefaultWindow.MatchString(label) {
		return label
	}
	title := model.Sanitize(a.Title)
	if !meaningfulTitle(title, a, home) {
		return ""
	}
	return title
}

// AgentName is the resolved name for places without a session column, with the
// harness as the last resort.
func AgentName(a model.Agent, home string) string {
	if title := AgentTitle(a, home); title != "" {
		return title
	}
	return model.Sanitize(a.Harness)
}

// meaningfulTitle drops titles that name a folder instead of the work: Rex's
// default label, a bare folder, or the terminal's own "<program> - <folder>".
func meaningfulTitle(title string, a model.Agent, home string) bool {
	if title == "" || rexDefaultWindow.MatchString(title) {
		return false
	}
	cwd := strings.TrimSpace(a.Cwd)
	if cwd == "" {
		cwd = strings.TrimSpace(a.CwdRaw)
	}
	if title == cwd || title == strings.TrimSpace(home) {
		return false
	}
	folders := map[string]bool{}
	for _, p := range []string{cwd, home} {
		if name := folderName(p); name != "" {
			folders[name] = true
		}
	}
	if folders[title] {
		return false
	}
	for _, sep := range []string{" - ", ": "} {
		if i := strings.LastIndex(title, sep); i >= 0 {
			if folders[strings.TrimSpace(title[i+len(sep):])] {
				return false
			}
		}
	}
	return true
}

// folderName is the last element of a path, empty for the home root itself.
func folderName(p string) string {
	p = strings.TrimSuffix(strings.TrimSpace(p), "/")
	if p == "" || p == "~" || p == "." || p == "/" {
		return ""
	}
	return path.Base(p)
}

// rawWindowLabel is Rex's window label. Tab carries the same value for callers
// that predate WindowLabel.
func rawWindowLabel(a model.Agent) string {
	if label := model.Sanitize(a.WindowLabel); label != "" {
		return label
	}
	return model.Sanitize(a.Tab)
}
