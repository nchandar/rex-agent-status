// Package harness describes what the UI can learn about a running agent.
package harness

import (
	"context"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/obs"
)

// appAliases maps the names sources report to the id the UI draws. Unknown
// apps keep their own name so a new tool still gets a row.
var appAliases = map[string]string{
	"claude-code": "claude",
}

// NormalizeApp turns a program_status app name into a harness id. Rex reports
// Claude as "claude-code"; everything else passes through.
func NormalizeApp(app string) string {
	app = strings.TrimSpace(app)
	if id, ok := appAliases[strings.ToLower(app)]; ok {
		return id
	}
	return app
}

// Info is the usage snapshot for one foreground process. A field the source
// cannot supply is left at its zero value; callers draw "-" for model.NA.
type Info struct {
	Model     string
	Effort    string
	Turns     int
	CtxPct    int
	TokensIn  int64
	TokensOut int64
	Cache     int64
	Approx    bool // the scan is incomplete or capped, so counters may grow
}

// Provider maps a foreground pid to the agent session behind it.
type Provider interface {
	Name() string
	Lookup(pid int) (Info, bool)
}

// NameLookuper is the optional provider capability for finding a session by its
// human name when the agent process is not under the pane: a multiplexer or a
// background session. Only an exact, unique match counts.
type NameLookuper interface {
	LookupName(name string) (Info, bool)
}

var (
	mu        sync.RWMutex
	providers []Provider
	fallbacks []*Fallback
)

// Register adds a provider. Adapters register themselves at import time;
// fallbacks are always tried after specific providers.
func Register(p Provider) {
	if p == nil {
		return
	}
	mu.Lock()
	defer mu.Unlock()
	if f, ok := p.(*Fallback); ok {
		fallbacks = append(fallbacks, f)
		return
	}
	providers = append(providers, p)
}

// Lookup asks registered providers in order and returns the first match.
func Lookup(pid int) (Info, bool) {
	if pid <= 0 {
		return Info{}, false
	}
	mu.RLock()
	ps := append([]Provider(nil), providers...)
	fs := append([]*Fallback(nil), fallbacks...)
	mu.RUnlock()

	for _, p := range ps {
		start := time.Now()
		before := obs.Counters.HarnessBytes.Load()
		info, ok := p.Lookup(pid)
		obs.HarnessLookup(p.Name(), ok, info.Approx, time.Since(start), obs.Counters.HarnessBytes.Load()-before)
		if ok {
			return info, true
		}
	}
	for _, f := range fs {
		start := time.Now()
		info, ok := f.Lookup(pid)
		obs.HarnessLookup(f.Name(), ok, info.Approx, time.Since(start), 0)
		if ok {
			return info, true
		}
	}
	return Info{}, false
}

// LookupName asks the adapter for harnessID for its session named name. It is
// the pane-title fallback for an agent that the pid walk cannot reach, so a
// provider without a name index is never scanned.
func LookupName(harnessID, name string) (Info, bool) {
	name = model.Sanitize(name)
	if harnessID == "" || name == "" {
		return Info{}, false
	}
	id := NormalizeApp(harnessID)
	mu.RLock()
	ps := append([]Provider(nil), providers...)
	mu.RUnlock()

	for _, p := range ps {
		if p.Name() != id {
			continue
		}
		nl, ok := p.(NameLookuper)
		if !ok {
			return Info{}, false
		}
		start := time.Now()
		before := obs.Counters.HarnessBytes.Load()
		info, ok := nl.LookupName(name)
		obs.HarnessNameLookup(p.Name(), ok, info.Approx, time.Since(start), obs.Counters.HarnessBytes.Load()-before)
		return info, ok
	}
	return Info{}, false
}

// Unknown returns Info with every number marked unknown.
func Unknown() Info {
	return Info{
		Turns:     model.NA,
		CtxPct:    model.NA,
		TokensIn:  model.NA,
		TokensOut: model.NA,
		Cache:     model.NA,
	}
}

// Fallback reports an agent that has no usage adapter of its own. Match decides
// whether pid belongs to it; when matched, only the agent name is known.
type Fallback struct {
	Agent string
	Match func(pid int) bool
}

// Name identifies the fallback's agent.
func (f *Fallback) Name() string {
	if f.Agent == "" {
		return "unknown"
	}
	return f.Agent
}

// Lookup matches pid and reports the agent with unknown usage.
func (f *Fallback) Lookup(pid int) (Info, bool) {
	if pid <= 0 || f.Match == nil || !f.Match(pid) {
		return Info{}, false
	}
	return Unknown(), true
}

// Runner runs one read-only command and returns its stdout.
type Runner func(name string, args ...string) ([]byte, error)

// execTimeout keeps lsof, ps and sqlite3 from stalling a UI poll.
const execTimeout = 2 * time.Second

// ExecRunner is the Runner that runs the real command with a short timeout.
func ExecRunner(name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), execTimeout)
	defer cancel()
	return exec.CommandContext(ctx, name, args...).Output()
}
