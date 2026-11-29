package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/nchandar/rex-agent-status/internal/fakerex"
	"github.com/nchandar/rex-agent-status/internal/harness"
	"github.com/nchandar/rex-agent-status/internal/obs"
	"github.com/nchandar/rex-agent-status/internal/rex"
)

// TestRedactCoversEveryStringField seeds every string in the report with a
// home path and the user name, then requires redact to remove both. A new
// field therefore cannot skip redaction.
func TestRedactCoversEveryStringField(t *testing.T) {
	home := filepath.Join(t.TempDir(), "home")
	t.Setenv("HOME", home)
	t.Setenv("USER", "secretuser")
	seed := home + "/secretuser/seed/secretuser"
	var d doctorReport
	seedStrings(reflect.ValueOf(&d).Elem(), seed)
	d.redact()
	checkStrings(t, reflect.ValueOf(&d).Elem(), home, "secretuser")
}

// TestRedactScrubsUserCaseInsensitively proves the user name is replaced
// whatever its case, and only as a whole word so a longer name survives.
func TestRedactScrubsUserCaseInsensitively(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USER", "bob")
	d := doctorReport{
		Sample:     "BOB ran bobcat in " + strings.ToUpper(home) + "/work",
		RexVersion: "Bob 2.0",
	}
	d.redact()
	if strings.Contains(d.Sample, "BOB") || strings.Contains(d.RexVersion, "Bob") {
		t.Fatalf("user name survived: sample=%q rex=%q", d.Sample, d.RexVersion)
	}
	if !strings.Contains(d.Sample, "bobcat") {
		t.Fatalf("scrub broke a longer word: %q", d.Sample)
	}
	if !strings.Contains(d.Sample, "~/work") {
		t.Fatalf("home with different case survived: %q", d.Sample)
	}
}

// TestRedactScrubsShortUser proves a two-letter user name is scrubbed; the old
// length check skipped it entirely.
func TestRedactScrubsShortUser(t *testing.T) {
	t.Setenv("USER", "go")
	d := doctorReport{Sample: "go ran gopher", RexVersion: "go"}
	d.redact()
	if strings.Contains(d.Sample, "go ran") || d.RexVersion == "go" {
		t.Fatalf("short user survived: sample=%q rex=%q", d.Sample, d.RexVersion)
	}
	if !strings.Contains(d.Sample, "gopher") {
		t.Fatalf("scrub broke a longer word: %q", d.Sample)
	}
}

// TestRedactScrubsHostname proves the machine name is replaced too.
func TestRedactScrubsHostname(t *testing.T) {
	host, err := os.Hostname()
	if err != nil || host == "" {
		t.Skip("no hostname")
	}
	d := doctorReport{Sample: "host=" + strings.ToUpper(host)}
	d.redact()
	if strings.Contains(strings.ToLower(d.Sample), strings.ToLower(host)) {
		t.Fatalf("hostname survived: %q", d.Sample)
	}
}

// seedStrings writes seed into every string reachable from v, creating one
// element for each empty slice or map so the walk actually reaches it.
func seedStrings(v reflect.Value, seed string) {
	switch v.Kind() {
	case reflect.String:
		if v.CanSet() {
			v.SetString(seed)
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			seedStrings(v.Field(i), seed)
		}
	case reflect.Slice:
		elem := reflect.New(v.Type().Elem()).Elem()
		seedStrings(elem, seed)
		v.Set(reflect.Append(v, elem))
	case reflect.Array:
		for i := 0; i < v.Len(); i++ {
			seedStrings(v.Index(i), seed)
		}
	case reflect.Map:
		if v.Type().Elem().Kind() != reflect.String {
			return
		}
		if v.IsNil() {
			v.Set(reflect.MakeMap(v.Type()))
		}
		v.SetMapIndex(reflect.ValueOf("seeded"), reflect.ValueOf(seed))
	}
}

// checkStrings fails when any reachable string still carries one of the bad
// substrings, compared without case so host and home spelling differences count.
func checkStrings(t *testing.T, v reflect.Value, bad ...string) {
	t.Helper()
	switch v.Kind() {
	case reflect.String:
		for _, b := range bad {
			if strings.Contains(strings.ToLower(v.String()), strings.ToLower(b)) {
				t.Fatalf("report field kept %q: %q", b, v.String())
			}
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			checkStrings(t, v.Field(i), bad...)
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			checkStrings(t, v.Index(i), bad...)
		}
	case reflect.Map:
		for _, k := range v.MapKeys() {
			checkStrings(t, v.MapIndex(k), bad...)
		}
	}
}

// doctorFixture builds a synthetic home and a fake rex so doctor never reads a
// real agent directory or talks to a real server.
func doctorFixture(t *testing.T) (home string, fake *fakerex.Fake) {
	t.Helper()
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USER", "secretuser")
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("COLORTERM", "truecolor")
	t.Setenv("REX_SESSION", "session:abc123")
	t.Setenv("REX_BLOCK", "block:def456")
	// main stamps the build before dispatch, as a real `doctor` run has it.
	obs.SetBuild(version, "", "")

	for _, dir := range []string{".claude", ".codex", ".local/share/opencode", ".pi/agent"} {
		if err := os.MkdirAll(filepath.Join(home, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	// A hostile transcript name must never reach the report.
	if err := os.WriteFile(filepath.Join(home, ".claude", "SECRET_AGENT_TEXT.txt"), []byte("prompt"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgDir := filepath.Join(home, ".config", "rex-agent-status")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "config.toml"), []byte("theme = \"tokyo-night\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	logDir := filepath.Join(home, ".local", "state", "rex-agent-status")
	if err := os.MkdirAll(logDir, 0o700); err != nil {
		t.Fatal(err)
	}
	warn := "time=x level=WARN msg=\"config.load\" path=" + filepath.Join(home, "secret") + "\n"
	if err := os.WriteFile(filepath.Join(logDir, "agent-status.log"), []byte(warn), 0o600); err != nil {
		t.Fatal(err)
	}

	fake = fakerex.Install(t)
	fake.Respond([]string{"--version"}, "rex 1.2.3\n")
	fake.Respond([]string{"ls", "--json"}, `{"sessions":[{"session_id":"session:abc123","label":"SECRET_AGENT_TEXT"}]}`)
	return home, fake
}

func TestDoctorReportRedacted(t *testing.T) {
	home, _ := doctorFixture(t)
	var stdout, stderr bytes.Buffer
	if err := runDoctor([]string{"--report"}, false, &stdout, &stderr); err != nil {
		t.Fatalf("doctor: %v (%s)", err, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{
		"## agent-status doctor report",
		"agent-status " + version,
		"rex 1.2.3",
		"connection ok: 1 sessions",
		"session set (valid), block set (valid)",
		"harness claude: dir ~/.claude present, readable",
		"REX_SESSION=set",
		"level=WARN",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("report missing %q:\n%s", want, out)
		}
	}
	for _, bad := range []string{home, "secretuser", "SECRET_AGENT_TEXT", "session:abc123", "block:def456"} {
		if bad != "" && strings.Contains(out, bad) {
			t.Fatalf("report leaked %q:\n%s", bad, out)
		}
	}
	// The home path in the warning line must be tilde-redacted too.
	if !strings.Contains(out, "~/.local/state/rex-agent-status/agent-status.log") {
		t.Fatalf("log path not redacted:\n%s", out)
	}
}

func TestDoctorJSONRedacted(t *testing.T) {
	home, _ := doctorFixture(t)
	var stdout, stderr bytes.Buffer
	if err := runDoctor([]string{"--json"}, false, &stdout, &stderr); err != nil {
		t.Fatalf("doctor: %v (%s)", err, stderr.String())
	}
	var parsed map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &parsed); err != nil {
		t.Fatalf("json: %v\n%s", err, stdout.String())
	}
	if got := parsed["session"]; got != "set (valid)" {
		t.Fatalf("session shape = %v", got)
	}
	if strings.Contains(stdout.String(), home) || strings.Contains(stdout.String(), "SECRET_AGENT_TEXT") {
		t.Fatalf("json leaked private data:\n%s", stdout.String())
	}
}

// TestDoctorShowsMode proves a bug report says which mode the pane ran in, in
// both the text and the pasted report.
func TestDoctorShowsMode(t *testing.T) {
	doctorFixture(t)
	var stdout, stderr bytes.Buffer
	if err := runDoctor(nil, false, &stdout, &stderr); err != nil {
		t.Fatalf("doctor: %v (%s)", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "mode production") {
		t.Fatalf("production mode missing:\n%s", stdout.String())
	}
	stdout.Reset()
	if err := runDoctor([]string{"--report"}, true, &stdout, &stderr); err != nil {
		t.Fatalf("doctor report: %v (%s)", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "mode dev") {
		t.Fatalf("dev mode missing from the report:\n%s", stdout.String())
	}
}

// sampleResponses answers the rex calls sampleLookup makes for one pane whose
// foreground pid owns no session file.
func sampleResponses(t *testing.T, fake *fakerex.Fake, app string) string {
	t.Helper()
	const (
		session = "session:abc123"
		block   = "block:def456"
		title   = "Herder plugin research and plan for Rex"
	)
	fake.Respond([]string{"block", "ls", "-s", session, "--json"},
		`{"blocks":[{"block_id":"`+block+`"}]}`)
	fake.Respond([]string{"block", "call", "-s", session, "--block", block, "process", "--timeout", "3s"},
		`{"foreground":{"pid":29283,"name":"herdr","cwd":"/work"}}`)
	if app != "" {
		fake.Respond([]string{"block", "call", "-s", session, "--block", block, "program_status", "--timeout", "3s"},
			`{"records":[{"id":"","app":"`+app+`"}]}`)
		fake.Respond([]string{"block", "call", "-s", session, "--block", block, "title", "--timeout", "3s"},
			`{"title":"`+title+`"}`)
	}
	return title
}

func TestDoctorSampleLookupFallsBackToThePaneTitle(t *testing.T) {
	_, fake := doctorFixture(t)
	title := sampleResponses(t, fake, "claude-code")
	var gotHarness, gotName string
	deps := doctorDeps{
		Runner: &rex.Exec{},
		Lookup: func(int) (harness.Info, bool) { return harness.Info{}, false },
		LookupName: func(id, name string) (harness.Info, bool) {
			gotHarness, gotName = id, name
			return harness.Info{Model: "sonnet", Approx: true}, true
		},
		Getenv: os.Getenv,
	}

	if got := sampleLookup(context.Background(), deps); got != "hit: approximate counters" {
		t.Fatalf("sample = %q, want the approximate name hit", got)
	}
	if gotHarness != "claude" || gotName != title {
		t.Fatalf("name lookup = (%q, %q)", gotHarness, gotName)
	}
}

func TestDoctorSampleLookupSkipsTheNamePathForOtherHarnesses(t *testing.T) {
	_, fake := doctorFixture(t)
	sampleResponses(t, fake, "codex")
	deps := doctorDeps{
		Runner: &rex.Exec{},
		Lookup: func(int) (harness.Info, bool) { return harness.Info{}, false },
		LookupName: func(string, string) (harness.Info, bool) {
			t.Fatal("the name path ran for a codex pane")
			return harness.Info{}, false
		},
		Getenv: os.Getenv,
	}

	if got := sampleLookup(context.Background(), deps); got != "miss: no adapter matched pid 29283" {
		t.Fatalf("sample = %q, want the pid miss", got)
	}
}

func TestDoctorUsesFakeRexOnly(t *testing.T) {
	_, fake := doctorFixture(t)
	var stdout, stderr bytes.Buffer
	if err := runDoctor(nil, false, &stdout, &stderr); err != nil {
		t.Fatalf("doctor: %v", err)
	}
	calls := strings.Join(fake.Calls(), "\n")
	if !strings.Contains(calls, "--version") || !strings.Contains(calls, "ls --json") {
		t.Fatalf("doctor did not use the fake rex: %q", calls)
	}
}

func TestLogsTail(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	dir := filepath.Join(state, "rex-agent-status")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "agent-status.log")
	body := "line one\nline two\nline three\n"
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if err := runLogs([]string{"-n", "2"}, &stdout, &stderr); err != nil {
		t.Fatalf("logs: %v", err)
	}
	if got := stdout.String(); got != "line two\nline three\n" {
		t.Fatalf("logs output = %q", got)
	}
}

func TestLogsRefusesSymlink(t *testing.T) {
	state := t.TempDir()
	t.Setenv("XDG_STATE_HOME", state)
	dir := filepath.Join(state, "rex-agent-status")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "outside.log")
	if err := os.WriteFile(target, []byte("outside\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, "agent-status.log")); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	err := runLogs(nil, &stdout, &stderr)
	if err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("logs followed a symlink: err=%v out=%q", err, stdout.String())
	}
}
