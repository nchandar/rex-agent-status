package recent_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nchandar/rex-agent-status/internal/harness/recent"
)

func TestFilesKeepsNewestByMtime(t *testing.T) {
	dir := t.TempDir()
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i, name := range []string{"old.jsonl", "new.jsonl", "mid.jsonl", "skip.txt"} {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		at := base.Add(time.Duration(i) * time.Minute)
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}

	got := recent.Files(dir, ".jsonl", 2)
	want := []string{filepath.Join(dir, "mid.jsonl"), filepath.Join(dir, "new.jsonl")}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("Files = %q, want %q", got, want)
	}
}
