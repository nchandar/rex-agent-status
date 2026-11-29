package claude_test

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/nchandar/rex-agent-status/internal/harness/claude"
)

// deadPID is far above any kernel's pid range, so signal 0 reports no process.
const deadPID = 1 << 30

// namedSession writes one session file and the transcript it points at.
func namedSession(t *testing.T, home, file string, pid int, id, name, procStart string) {
	t.Helper()
	sf := map[string]any{"pid": pid, "sessionId": id, "cwd": "/work/proj", "name": name}
	if procStart != "" {
		sf["procStart"] = procStart
	}
	body, err := json.Marshal(sf)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, home, "sessions/"+file+".json", body)
	writeFile(t, home, "projects/-work-proj/"+id+".jsonl", []byte(
		`{"type":"assistant","message":{"id":"m1","model":"name-model","usage":{"input_tokens":12,"output_tokens":3,"cache_read_input_tokens":40}}}`+"\n"))
}

func TestLookupNameFindsTheOneLiveSession(t *testing.T) {
	home := t.TempDir()
	namedSession(t, home, "live", os.Getpid(), "id-live", "Herder plugin research", "")

	info, ok := claude.New(home).LookupName("Herder plugin research")
	if !ok {
		t.Fatal("LookupName missed the only live session with that name")
	}
	if info.Model != "name-model" || info.TokensIn != 12 || info.TokensOut != 3 || info.Cache != 40 {
		t.Fatalf("info = %+v, want the transcript's counters", info)
	}
	if !info.Approx {
		t.Fatal("a name match must report approximate counters")
	}
}

func TestLookupNameRejectsTwoLiveSessionsWithTheSameName(t *testing.T) {
	home := t.TempDir()
	namedSession(t, home, "one", os.Getpid(), "id-one", "shared name", "")
	namedSession(t, home, "two", os.Getpid(), "id-two", "shared name", "")

	if _, ok := claude.New(home).LookupName("shared name"); ok {
		t.Fatal("an ambiguous name matched one of two live sessions")
	}
}

func TestLookupNameRejectsADeadPID(t *testing.T) {
	home := t.TempDir()
	namedSession(t, home, "dead", deadPID, "id-dead", "stale session", "")

	if _, ok := claude.New(home).LookupName("stale session"); ok {
		t.Fatal("a session file whose pid is dead matched")
	}
}

func TestLookupNameRejectsEmptyAndDifferentNames(t *testing.T) {
	home := t.TempDir()
	namedSession(t, home, "live", os.Getpid(), "id-live", "real title", "")
	p := claude.New(home)

	for _, name := range []string{"", "   ", "another title"} {
		if _, ok := p.LookupName(name); ok {
			t.Fatalf("LookupName(%q) matched", name)
		}
	}
}

func TestLookupNameMatchesTheSanitizedTitle(t *testing.T) {
	home := t.TempDir()
	// The session file may hold spacing and escapes an agent wrote.
	namedSession(t, home, "live", os.Getpid(), "id-live", "fix   login\tbug", "")

	if _, ok := claude.New(home).LookupName("fix login bug"); !ok {
		t.Fatal("a sanitized title no longer matched the sanitized session name")
	}
}

func TestLookupNameSanitizesAHostileTitle(t *testing.T) {
	home := t.TempDir()
	namedSession(t, home, "live", os.Getpid(), "id-live", "evil name", "")

	if _, ok := claude.New(home).LookupName("evil\n\x1b[31mname\x07"); !ok {
		t.Fatal("control characters in the title stopped a legitimate match")
	}
}

func TestLookupNameHandlesHostileNames(t *testing.T) {
	home := t.TempDir()
	namedSession(t, home, "live", os.Getpid(), "id-live", "real title", "")
	p := claude.New(home)

	for name, value := range map[string]string{
		"path separators": "../../etc/passwd",
		"absolute path":   "/etc/passwd",
		"one megabyte":    strings.Repeat("x", 1<<20),
		"newline":         "\n\n\n",
		"escape sequence": "\x1b]0;evil\x07",
	} {
		if _, ok := p.LookupName(value); ok {
			t.Fatalf("%s matched", name)
		}
	}
}

func TestLookupNameIgnoresFilesOutsideTheSessionsDir(t *testing.T) {
	home := t.TempDir()
	namedSession(t, home, "live", os.Getpid(), "id-live", "real title", "")
	// A decoy beside the sessions dir must never be read.
	writeFile(t, home, "decoy.json", []byte(fmt.Sprintf(
		`{"pid":%d,"sessionId":"id-decoy","cwd":"/work/proj","name":"real title"}`, os.Getpid())))

	if _, ok := claude.New(home).LookupName("real title"); !ok {
		t.Fatal("the real session was not found")
	}
	if _, ok := claude.New(home).LookupName("decoy"); ok {
		t.Fatal("a file outside the sessions dir was read")
	}
}

func TestLookupNameSurvivesManySessionFiles(t *testing.T) {
	home := t.TempDir()
	for i := 0; i < 240; i++ {
		writeFile(t, home, fmt.Sprintf("sessions/%d.json", i), []byte(`{"broken":`))
	}
	namedSession(t, home, "live", os.Getpid(), "id-live", "buried title", "")

	if _, ok := claude.New(home).LookupName("buried title"); !ok {
		t.Fatal("LookupName did not find the session among 240 other files")
	}
}

// ownStart is the test process's real start in ps's lstart format.
func ownStart(t *testing.T) string {
	t.Helper()
	out, err := exec.Command("ps", "-o", "lstart=", "-p", strconv.Itoa(os.Getpid())).Output()
	if err != nil {
		t.Skipf("ps: %v", err)
	}
	return strings.TrimSpace(string(out))
}

func TestLookupNameRequiresAPlausibleProcStart(t *testing.T) {
	t.Run("matching start", func(t *testing.T) {
		home := t.TempDir()
		namedSession(t, home, "live", os.Getpid(), "id-live", "started session", ownStart(t))
		if _, ok := claude.New(home).LookupName("started session"); !ok {
			t.Fatal("a session whose procStart matches the live pid was rejected")
		}
	})
	t.Run("reused pid", func(t *testing.T) {
		home := t.TempDir()
		namedSession(t, home, "live", os.Getpid(), "id-live", "stale session", "Mon Jan  2 15:04:05 1995")
		if _, ok := claude.New(home).LookupName("stale session"); ok {
			t.Fatal("a session file from another process with this pid matched")
		}
	})
}

func TestLookupNameIgnoresAnOversizedSessionFile(t *testing.T) {
	home := t.TempDir()
	// A one megabyte name must cost the size cap, not a parse.
	writeFile(t, home, "sessions/huge.json", []byte(fmt.Sprintf(
		`{"pid":%d,"sessionId":"id-huge","cwd":"/work/proj","name":"%s"}`,
		os.Getpid(), strings.Repeat("x", 1<<20))))
	namedSession(t, home, "live", os.Getpid(), "id-live", "bounded title", "")

	if _, ok := claude.New(home).LookupName("bounded title"); !ok {
		t.Fatal("an oversized session file hid the live session")
	}
	if _, ok := claude.New(home).LookupName(strings.Repeat("x", 1<<20)); ok {
		t.Fatal("an oversized session file was parsed")
	}
}

func TestLookupNameIgnoresASymlinkedSessionFile(t *testing.T) {
	home := t.TempDir()
	namedSession(t, home, "live", os.Getpid(), "id-live", "real title", "")
	outside := filepath.Join(home, "outside.json")
	if err := os.WriteFile(outside, []byte(fmt.Sprintf(
		`{"pid":%d,"sessionId":"id-outside","cwd":"/work/proj","name":"outside title"}`, os.Getpid())), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(home, ".claude", "sessions", "link.json")); err != nil {
		t.Fatal(err)
	}

	if _, ok := claude.New(home).LookupName("outside title"); ok {
		t.Fatal("a symlinked session file was followed outside the sessions dir")
	}
}

func TestLookupNameSanitizesTheSessionName(t *testing.T) {
	home := t.TempDir()
	namedSession(t, home, "live", os.Getpid(), "id-live", "fix\x1b[31m login", "")

	if _, ok := claude.New(home).LookupName("fix login"); !ok {
		t.Fatal("escapes in a session name stopped a legitimate match")
	}
}

func TestLookupNameRejectsAnUnsafeSessionID(t *testing.T) {
	home := t.TempDir()
	writeFile(t, home, "sessions/live.json", []byte(fmt.Sprintf(
		`{"pid":%d,"sessionId":"../../escape","cwd":"/work/proj","name":"unsafe title"}`, os.Getpid())))
	if _, ok := claude.New(home).LookupName("unsafe title"); ok {
		t.Fatal("a session id with path separators was accepted")
	}
}

// TestLookupNameKeepsThePidLookupWorking proves the refactor did not move the
// pid path onto the name scan.
func TestLookupNameKeepsThePidLookupWorking(t *testing.T) {
	home := t.TempDir()
	// The pid path reads <pid>.json, so this fixture also uses that name.
	namedSession(t, home, strconv.Itoa(os.Getpid()), os.Getpid(), "id-live", "a title", "")
	p := claude.New(home)

	info, ok := p.Lookup(os.Getpid())
	if !ok {
		t.Fatal("Lookup stopped matching a pid file")
	}
	if info.Model != "name-model" || info.Turns != 0 || info.TokensIn != 12 {
		t.Fatalf("info = %+v", info)
	}
}

func TestLookupNameNeedsAReadableTranscript(t *testing.T) {
	home := t.TempDir()
	namedSession(t, home, "live", os.Getpid(), "id-live", "no transcript", "")
	if err := os.Remove(filepath.Join(home, ".claude", "projects", "-work-proj", "id-live.jsonl")); err != nil {
		t.Fatal(err)
	}

	info, ok := claude.New(home).LookupName("no transcript")
	if !ok {
		t.Fatal("a known session with a missing transcript must still be recognized")
	}
	if info.Turns != -1 || info.TokensIn != -1 || !info.Approx {
		t.Fatalf("info = %+v, want unknown counters marked approximate", info)
	}
}
