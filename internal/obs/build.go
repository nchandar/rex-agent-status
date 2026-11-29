package obs

import (
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
)

// Build is what the binary reports about itself.
type Build struct {
	Version string
	Commit  string
	Date    string
}

var (
	buildMu sync.Mutex
	build   = Build{Version: "0.0.0-dev"}
)

// SetBuild records the stamped version; empty fields fall back to build info.
func SetBuild(v, commit, date string) {
	buildMu.Lock()
	defer buildMu.Unlock()
	if v != "" {
		build.Version = v
	}
	if commit != "" {
		build.Commit = commit
	}
	if date != "" {
		build.Date = date
	}
}

// BuildInfo returns the version, short commit and build date.
func BuildInfo() Build {
	buildMu.Lock()
	b := build
	buildMu.Unlock()
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return b
	}
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			if b.Commit == "" {
				b.Commit = shortCommit(s.Value)
			}
		case "vcs.time":
			if b.Date == "" {
				b.Date = s.Value
			}
		}
	}
	if b.Version == "" || b.Version == "0.0.0-dev" {
		if v := info.Main.Version; v != "" && v != "(devel)" {
			b.Version = v
		}
	}
	return b
}

func shortCommit(s string) string {
	if len(s) > 7 {
		return s[:7]
	}
	return s
}

// RuntimeLine is the go version and platform, as doctor and the panel print it.
func RuntimeLine() string {
	return runtime.Version() + " " + runtime.GOOS + "/" + runtime.GOARCH
}

// HomePath replaces the user's home directory with ~ for anything printable.
func HomePath(path string) string {
	home, err := userHomeDir()
	if err != nil || home == "" || home == "/" {
		return path
	}
	if path == home {
		return "~"
	}
	if strings.HasPrefix(path, home+"/") {
		return "~" + strings.TrimPrefix(path, home)
	}
	return path
}

// userHomeDir is a variable so tests can pin a synthetic home.
var userHomeDir = os.UserHomeDir
