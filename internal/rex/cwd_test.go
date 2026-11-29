package rex_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/rex"
)

// A directory whose name has two spaces and a control character must reach
// isDir and git unchanged; only the drawn copy is sanitized.
func TestSnapshotUsesRawCwdForGit(t *testing.T) {
	base := t.TempDir()
	cwd := filepath.Join(base, "a  b\x01x")
	if err := os.Mkdir(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	proc, err := json.Marshal(map[string]any{"foreground": map[string]any{"pid": 7, "name": "claude", "cwd": cwd}})
	if err != nil {
		t.Fatal(err)
	}

	f := newFake()
	f.out["ls --json"] = `{"sessions":[{"session_id":"s1","label":"S"}]}`
	f.out["block ls -s s1 --json"] = `{"blocks":[{"block_id":"b1","window_id":"w1"}]}`
	f.out["window ls -s s1 --json"] = `{"windows":[{"window_id":"w1","label":"Tab","layers":[{"blocks":[{"block_id":"b1"}]}]}]}`
	f.out["block call -s s1 --block b1 program_status --timeout 3s"] = `{"records":[{"id":"","state":"working","app":"claude-code","owner":{"pid":7}}]}`
	f.out["block call -s s1 --block b1 process --timeout 3s"] = string(proc)

	var gotDir string
	c := rex.New(f, rex.Config{Git: func(_ context.Context, dir string, _ ...string) ([]byte, error) {
		gotDir = dir
		return []byte("main"), nil
	}})
	agents, err := c.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot: %v", err)
	}
	if len(agents) != 1 {
		t.Fatalf("got %d agents, want 1", len(agents))
	}
	if gotDir != cwd {
		t.Fatalf("git -C dir = %q, want the raw cwd %q", gotDir, cwd)
	}
	if agents[0].CwdRaw != cwd {
		t.Fatalf("CwdRaw = %q, want %q", agents[0].CwdRaw, cwd)
	}
	if agents[0].Cwd != model.Sanitize(cwd) || agents[0].Cwd == cwd {
		t.Fatalf("Cwd display = %q, want the sanitized copy %q", agents[0].Cwd, model.Sanitize(cwd))
	}
	if agents[0].Branch != "main" {
		t.Fatalf("branch = %q, want main", agents[0].Branch)
	}
}
