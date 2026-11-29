package claude

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/nchandar/rex-agent-status/internal/harness"
	"github.com/nchandar/rex-agent-status/internal/model"
)

const (
	// maxSessionFiles bounds the name scan, so a crowded sessions dir cannot
	// turn one lookup into unbounded work.
	maxSessionFiles = 200
	// procStartSkew tolerates the second-level rounding between ps and Claude.
	procStartSkew = 2 * time.Minute
	// psStartLayout is ps's lstart format on macOS and Linux.
	psStartLayout = "Mon Jan _2 15:04:05 2006"
)

// LookupName finds the session named name. A multiplexer or a background
// session is not a descendant of the pane, so the pane pid names nothing; the
// session's own name is the only link. An exact, unique live match is required.
func (p *Provider) LookupName(name string) (harness.Info, bool) {
	name = model.Sanitize(name)
	if name == "" {
		return harness.Info{}, false
	}
	sf, ok := p.sessionByName(name)
	if !ok {
		return harness.Info{}, false
	}
	info, ok := p.usage(sf)
	if !ok {
		return harness.Info{}, false
	}
	// The name link can pick the wrong session, but the counters it reports are
	// exact for the file it picked; only an unfinished scan marks them.
	return info, true
}

type namedFile struct {
	path string
	mod  time.Time
}

// sessionByName reads the newest session files and returns the one live
// session named name. Malformed, dead and reused-pid files are ignored.
func (p *Provider) sessionByName(name string) (sessionFile, bool) {
	dir := filepath.Join(p.home, ".claude", "sessions")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return sessionFile{}, false
	}
	files := make([]namedFile, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, namedFile{path: filepath.Join(dir, e.Name()), mod: fi.ModTime()})
	}
	// Newest first: a live session is recent, so the cap still reaches it.
	sort.Slice(files, func(i, j int) bool { return files[i].mod.After(files[j].mod) })
	if len(files) > maxSessionFiles {
		files = files[:maxSessionFiles]
	}

	var found sessionFile
	matches := 0
	for _, f := range files {
		sf, err := readSessionPath(f.path)
		if err != nil || !sessionShape(sf) || sf.PID <= 0 || !processAlive(sf.PID) {
			continue
		}
		if model.Sanitize(sf.Name) != name {
			continue
		}
		if !startPlausible(sf.PID, sf.ProcStart) {
			continue
		}
		matches++
		if matches > 1 {
			return sessionFile{}, false
		}
		found = sf
	}
	return found, matches == 1
}

// startPlausible rejects a stale session file whose pid now belongs to another
// process. Claude writes procStart in UTC while ps prints local time, so both
// readings of the same wall clock are tried.
func startPlausible(pid int, procStart string) bool {
	procStart = strings.TrimSpace(procStart)
	if procStart == "" {
		return true
	}
	got, ok := processStart(pid)
	if !ok {
		return false
	}
	for _, loc := range []*time.Location{time.UTC, time.Local} {
		t, err := time.ParseInLocation(psStartLayout, procStart, loc)
		if err != nil {
			continue
		}
		if d := t.Sub(got); d > -procStartSkew && d < procStartSkew {
			return true
		}
	}
	return false
}
