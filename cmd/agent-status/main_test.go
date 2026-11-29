package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/nchandar/rex-agent-status/internal/obs"
)

// TestMain keeps every CLI test's logger inside a temp state dir, so a warning
// in a test never writes to the developer's real ~/.local/state.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "agent-status-test-state")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("XDG_STATE_HOME", filepath.Join(dir, "state"))
	// run() stamps this on every command; do it once here so a test that calls
	// runDoctor directly does not depend on another test having run first.
	obs.SetBuild(version, "", "")
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}
