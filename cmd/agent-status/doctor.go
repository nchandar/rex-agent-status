package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/nchandar/rex-agent-status/internal/config"
	"github.com/nchandar/rex-agent-status/internal/harness"
	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/obs"
	"github.com/nchandar/rex-agent-status/internal/rex"
	"github.com/nchandar/rex-agent-status/internal/theme"
)

// doctorReport is everything doctor prints. It contains ids, counts, paths and
// error classes; redact rewrites the home directory, user name and host name.
// It never contains agent text, prompts or tokens.
type doctorReport struct {
	Version     string `json:"version"`
	Commit      string `json:"commit"`
	BuildDate   string `json:"build_date"`
	GoVersion   string `json:"go_version"`
	Mode        string `json:"mode"`
	OS          string `json:"os"`
	Arch        string `json:"arch"`
	TERM        string `json:"term"`
	COLORTERM   string `json:"colorterm"`
	TermWidth   int    `json:"terminal_width,omitempty"`
	TermHeight  int    `json:"terminal_height,omitempty"`
	TerminalSrc string `json:"terminal_size_source,omitempty"`

	RexPath    string `json:"rex_path"`
	RexVersion string `json:"rex_version"`
	RexOK      bool   `json:"rex_connected"`
	RexError   string `json:"rex_error,omitempty"`
	Sessions   int    `json:"rex_sessions"`

	Session string `json:"session"`
	Block   string `json:"block"`

	ConfigPath  string            `json:"config_path"`
	Config      map[string]string `json:"config"`
	ConfigError string            `json:"config_error,omitempty"`

	Themes    []string      `json:"themes"`
	Harnesses []harnessItem `json:"harnesses"`
	Gadgets   []gadgetItem  `json:"tools"`
	Sample    string        `json:"sample_lookup"`

	LogPath  string   `json:"log_path"`
	LogLines []string `json:"log_warnings,omitempty"`

	Env [][2]string `json:"env"`
}

type harnessItem struct {
	Name     string `json:"name"`
	Dir      string `json:"dir"`
	Present  bool   `json:"present"`
	Readable bool   `json:"readable"`
}

type gadgetItem struct {
	Name    string `json:"name"`
	Path    string `json:"path,omitempty"`
	Present bool   `json:"present"`
}

// doctorDeps are injectable so tests never read a real agent directory.
type doctorDeps struct {
	Runner     rex.Runner
	Lookup     func(pid int) (harness.Info, bool)
	LookupName func(harnessID, name string) (harness.Info, bool)
	Getenv     func(string) string
	Home       string
	Config     string
	LogPath    string
	RexPath    string
}

// rexFallbacks are the app bundle helpers, used when rex is not on PATH (the
// pane inherits the Rex server's PATH, a shell usually does not).
var rexFallbacks = []string{
	"/Applications/Rex Beta.app/Contents/Helpers/Rex Server.rex/Contents/MacOS/rex",
	"/Applications/Rex.app/Contents/Helpers/Rex Server.rex/Contents/MacOS/rex",
}

func resolveRex() string {
	if p, err := exec.LookPath("rex"); err == nil {
		return p
	}
	for _, p := range rexFallbacks {
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && fi.Mode().Perm()&0o111 != 0 {
			return p
		}
	}
	return ""
}

func runDoctor(args []string, dev bool, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	fs.SetOutput(stderr)
	asJSON := fs.Bool("json", false, "print JSON")
	report := fs.Bool("report", false, "print a redacted markdown block")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("doctor: unexpected argument %q", fs.Arg(0))
	}
	if *asJSON && *report {
		return errors.New("doctor: choose one of --json or --report")
	}
	home, _ := os.UserHomeDir()
	rexPath := resolveRex()
	runner := &rex.Exec{}
	if rexPath != "" {
		runner.Bin = rexPath
	}
	d := collectDoctor(doctorDeps{
		Runner:     runner,
		Lookup:     harness.Lookup,
		LookupName: harness.LookupName,
		Getenv:     os.Getenv,
		Home:       home,
		Config:     filepath.Join(theme.ConfigDir(), "config.toml"),
		LogPath:    obs.Path(),
		RexPath:    rexPath,
	})
	d.Mode = "production"
	if dev {
		d.Mode = "dev"
	}
	d.redact()

	switch {
	case *asJSON:
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(d)
	case *report:
		fmt.Fprint(stdout, doctorMarkdown(d))
	default:
		fmt.Fprint(stdout, doctorText(d))
	}
	return nil
}

func collectDoctor(deps doctorDeps) doctorReport {
	b := obs.BuildInfo()
	d := doctorReport{
		Version:   b.Version,
		Commit:    b.Commit,
		BuildDate: b.Date,
		GoVersion: runtime.Version(),
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
		TERM:      deps.Getenv("TERM"),
		COLORTERM: deps.Getenv("COLORTERM"),
		RexPath:   "not found",
	}

	if w, h := terminalSize(deps.Getenv); w > 0 && h > 0 {
		d.TermWidth, d.TermHeight = w, h
	}

	if p, err := exec.LookPath("rex"); err == nil {
		d.RexPath = p
	}
	if deps.RexPath != "" {
		d.RexPath = deps.RexPath
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	if out, err := deps.Runner.Output(ctx, "--version"); err == nil {
		d.RexVersion = firstLine(out)
	} else {
		d.RexVersion = "unknown"
	}
	if out, err := deps.Runner.Output(ctx, "ls", "--json"); err == nil {
		var ls struct {
			Sessions []struct {
				SessionID string `json:"session_id"`
			} `json:"sessions"`
		}
		if json.Unmarshal(out, &ls) == nil {
			d.RexOK = true
			d.Sessions = len(ls.Sessions)
		} else {
			d.RexError = "decode"
		}
	} else {
		d.RexError = obs.Classify(err)
	}

	d.Session = envShape(deps.Getenv("REX_SESSION"), sessionIDPattern)
	d.Block = envShape(deps.Getenv("REX_BLOCK"), blockIDPattern)

	cfg, cfgErr := config.Load()
	d.ConfigPath = deps.Config
	d.Config = map[string]string{
		"theme":   cfg.Theme,
		"scope":   scopeWord(cfg.Scope),
		"layout":  cfg.Layout.String(),
		"outline": cfg.Outline.String(),
		"surface": cfg.Surface.String(),
	}
	if cfgErr != nil {
		d.ConfigError = obs.SanitizeValue(cfgErr.Error())
	}

	d.Themes = append(d.Themes, theme.Names()...)
	for _, name := range theme.UserNames() {
		d.Themes = append(d.Themes, name+" (user)")
	}

	d.Harnesses = harnessChecks(deps.Home)
	d.Gadgets = []gadgetItem{
		toolCheck("sqlite3"),
		toolCheck("lsof"),
	}
	d.Sample = sampleLookup(ctx, deps)
	d.LogPath = deps.LogPath
	if lines, err := obs.ReadLevels(deps.LogPath, 20); err == nil {
		d.LogLines = lines
	} else if !errors.Is(err, fs.ErrNotExist) {
		d.LogLines = []string{"log unreadable: " + obs.Classify(err)}
	}

	for _, key := range []string{"TERM", "COLORTERM", "XDG_STATE_HOME", "XDG_CONFIG_HOME"} {
		d.Env = append(d.Env, [2]string{key, deps.Getenv(key)})
	}
	d.Env = append(d.Env,
		[2]string{"REX_SESSION", envPresence(deps.Getenv("REX_SESSION"))},
		[2]string{"REX_BLOCK", envPresence(deps.Getenv("REX_BLOCK"))})
	return d
}

func harnessChecks(home string) []harnessItem {
	dirs := []struct{ name, path string }{
		{"claude", filepath.Join(home, ".claude")},
		{"codex", filepath.Join(home, ".codex")},
		{"opencode", filepath.Join(home, ".local", "share", "opencode")},
		{"pi", filepath.Join(home, ".pi", "agent")},
	}
	out := make([]harnessItem, 0, len(dirs))
	for _, d := range dirs {
		item := harnessItem{Name: d.name, Dir: d.path}
		if fi, err := os.Lstat(d.path); err == nil && fi.IsDir() {
			item.Present = true
			item.Readable = dirReadable(d.path)
		}
		out = append(out, item)
	}
	return out
}

// dirReadable opens the directory and reads one name, so a huge directory is
// not loaded just to answer "readable?".
func dirReadable(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	_, err = f.Readdirnames(1)
	return err == nil || errors.Is(err, io.EOF)
}

func toolCheck(name string) gadgetItem {
	item := gadgetItem{Name: name}
	if p, err := exec.LookPath(name); err == nil {
		item.Path, item.Present = p, true
	}
	return item
}

// sampleLookup proves the harness path end to end with one real pid. It reports
// only hit or miss, never anything the adapter read.
func sampleLookup(ctx context.Context, deps doctorDeps) string {
	sess := deps.Getenv("REX_SESSION")
	if sess == "" {
		return "skipped: no REX_SESSION"
	}
	if !sessionIDPattern.MatchString(sess) {
		return "skipped: REX_SESSION has an unexpected shape"
	}
	out, err := deps.Runner.Output(ctx, "block", "ls", "-s", sess, "--json")
	if err != nil {
		return "skipped: rex block ls " + obs.Classify(err)
	}
	var blocks struct {
		Blocks []struct {
			BlockID string `json:"block_id"`
		} `json:"blocks"`
	}
	if json.Unmarshal(out, &blocks) != nil || len(blocks.Blocks) == 0 {
		return "skipped: no blocks"
	}
	block := blocks.Blocks[0].BlockID
	if !blockIDPattern.MatchString(block) {
		return "skipped: unexpected block id"
	}
	out, err = deps.Runner.Output(ctx, "block", "call", "-s", sess, "--block", block, "process", "--timeout", "3s")
	if err != nil {
		return "skipped: rex process " + obs.Classify(err)
	}
	var proc struct {
		Foreground struct {
			PID int `json:"pid"`
		} `json:"foreground"`
	}
	if json.Unmarshal(out, &proc) != nil || proc.Foreground.PID <= 0 {
		return "skipped: no foreground pid"
	}
	if deps.Lookup == nil {
		return "skipped: no adapters registered"
	}
	info, ok := deps.Lookup(proc.Foreground.PID)
	if !ok {
		info, ok = sampleNameLookup(ctx, deps, sess, block)
	}
	if !ok {
		return "miss: no adapter matched pid " + strconv.Itoa(proc.Foreground.PID)
	}
	if info.Approx {
		return "hit: approximate counters"
	}
	return "hit"
}

// sampleNameLookup proves the pane-title fallback when the foreground pid owns
// no session file, as with a multiplexer or a background session. It asks rex
// for the harness and the pane title, then the same name lookup the pane uses.
func sampleNameLookup(ctx context.Context, deps doctorDeps, sess, block string) (harness.Info, bool) {
	if deps.LookupName == nil {
		return harness.Info{}, false
	}
	out, err := deps.Runner.Output(ctx, "block", "call", "-s", sess, "--block", block, "program_status", "--timeout", "3s")
	if err != nil {
		return harness.Info{}, false
	}
	var ps struct {
		Records []struct {
			ID           string `json:"id"`
			App          string `json:"app"`
			EffectiveApp string `json:"effective_app"`
		} `json:"records"`
	}
	if json.Unmarshal(out, &ps) != nil || len(ps.Records) == 0 {
		return harness.Info{}, false
	}
	// Prefer the block-level record, as the pane does.
	app := ps.Records[0].EffectiveApp
	if app == "" {
		app = ps.Records[0].App
	}
	for _, r := range ps.Records {
		if r.ID == "" {
			app = r.EffectiveApp
			if app == "" {
				app = r.App
			}
			break
		}
	}
	if harness.NormalizeApp(app) != "claude" {
		return harness.Info{}, false
	}

	out, err = deps.Runner.Output(ctx, "block", "call", "-s", sess, "--block", block, "title", "--timeout", "3s")
	if err != nil {
		return harness.Info{}, false
	}
	var bt struct {
		Title string `json:"title"`
	}
	if json.Unmarshal(out, &bt) != nil {
		return harness.Info{}, false
	}
	title := model.Sanitize(bt.Title)
	if title == "" {
		return harness.Info{}, false
	}
	return deps.LookupName("claude", title)
}

// redact removes the user's home, name and host from every string a report
// prints. It walks the struct by reflection so a new field cannot skip
// redaction. Doctor output is meant to be pasted into a public issue.
func (d *doctorReport) redact() {
	home, _ := os.UserHomeDir()
	homes := []string{home}
	if p, err := filepath.EvalSymlinks(home); err == nil && p != home {
		homes = append(homes, p)
	}
	users := []string{os.Getenv("USER")}
	if cu, err := user.Current(); err == nil {
		users = append(users, cu.Username)
	}
	host, _ := os.Hostname()
	hosts := []string{host}
	if i := strings.IndexByte(host, '.'); i > 0 {
		hosts = append(hosts, host[:i])
	}
	clean := func(s string) string {
		s = obs.HomePath(s)
		for _, h := range homes {
			if h != "" && h != "/" {
				s = replaceFold(s, h, "~")
			}
		}
		for _, u := range users {
			s = scrubWord(s, u, "user")
		}
		for _, h := range hosts {
			s = scrubWord(s, h, "host")
		}
		return obs.SanitizeValue(s)
	}
	cleanStrings(reflect.ValueOf(d).Elem(), clean)
}

// replaceFold is strings.ReplaceAll without case sensitivity; a case-
// insensitive volume can spell the same home directory differently.
func replaceFold(s, old, repl string) string {
	if old == "" {
		return s
	}
	ls, lo := strings.ToLower(s), strings.ToLower(old)
	if len(ls) != len(s) || len(lo) != len(old) {
		// A case fold that changes byte length (some non-ASCII letters) makes
		// byte offsets unsafe; HomePath still covers the leading path.
		return s
	}
	var b strings.Builder
	for {
		i := strings.Index(ls, lo)
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:i])
		b.WriteString(repl)
		s, ls = s[i+len(old):], ls[i+len(old):]
	}
}

// scrubWord replaces a whole-word, case-insensitive match, so a user named
// "go" or "agent" rewrites "go ran" but not "gopher" or "agent-status".
func scrubWord(s, word, repl string) string {
	if len(word) < 2 {
		return s
	}
	ls, lw := strings.ToLower(s), strings.ToLower(word)
	if len(ls) != len(s) || len(lw) != len(word) {
		// A fold that changes byte length makes byte offsets unsafe.
		return s
	}
	var b strings.Builder
	for {
		i := strings.Index(ls, lw)
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		end := i + len(lw)
		if (i == 0 || !wordByte(ls[i-1])) && (end == len(ls) || !wordByte(ls[end])) {
			b.WriteString(s[:i])
			b.WriteString(repl)
		} else {
			b.WriteString(s[:end])
		}
		s, ls = s[end:], ls[end:]
	}
}

// wordByte reports whether b can be part of a name, so a scrub keeps whole
// words (including hyphenated and path-like ones) intact.
func wordByte(b byte) bool {
	switch {
	case b >= 'a' && b <= 'z', b >= 'A' && b <= 'Z', b >= '0' && b <= '9':
		return true
	case b == '_', b == '-':
		return true
	}
	return false
}

// cleanStrings rewrites every settable string reachable from v. Map keys are
// left alone: they are field names the code chose, not user data.
func cleanStrings(v reflect.Value, clean func(string) string) {
	switch v.Kind() {
	case reflect.String:
		if v.CanSet() {
			v.SetString(clean(v.String()))
		}
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			cleanStrings(v.Field(i), clean)
		}
	case reflect.Slice, reflect.Array:
		for i := 0; i < v.Len(); i++ {
			cleanStrings(v.Index(i), clean)
		}
	case reflect.Map:
		if v.Type().Elem().Kind() != reflect.String {
			return
		}
		for _, k := range v.MapKeys() {
			v.SetMapIndex(k, reflect.ValueOf(clean(v.MapIndex(k).String())))
		}
	}
}

func doctorText(d doctorReport) string {
	var b strings.Builder
	fmt.Fprintf(&b, "agent-status %s (commit %s) built %s\n", d.Version, short(d.Commit), short(d.BuildDate))
	fmt.Fprintf(&b, "mode %s\n", d.Mode)
	fmt.Fprintf(&b, "go %s %s/%s\n", d.GoVersion, d.OS, d.Arch)
	fmt.Fprintf(&b, "terminal %s %s %s\n", valueOr(d.TERM, "unknown"),
		valueOr(d.COLORTERM, "no colorterm"), sizeText(d))
	fmt.Fprintf(&b, "rex %s (%s)\n", d.RexPath, d.RexVersion)
	if d.RexOK {
		fmt.Fprintf(&b, "connection ok: %d sessions\n", d.Sessions)
	} else {
		fmt.Fprintf(&b, "connection failed: %s\n", valueOr(d.RexError, "unknown"))
	}
	fmt.Fprintf(&b, "session %s, block %s\n", d.Session, d.Block)
	fmt.Fprintf(&b, "config %s: theme=%s scope=%s layout=%s outline=%s surface=%s\n",
		d.ConfigPath, d.Config["theme"], d.Config["scope"], d.Config["layout"], d.Config["outline"], d.Config["surface"])
	if d.ConfigError != "" {
		fmt.Fprintf(&b, "config error: %s\n", d.ConfigError)
	}
	fmt.Fprintf(&b, "themes (%d): %s\n", len(d.Themes), strings.Join(d.Themes, ", "))
	for _, h := range d.Harnesses {
		fmt.Fprintf(&b, "harness %s: dir %s %s\n", h.Name, h.Dir, presence(h))
	}
	for _, g := range d.Gadgets {
		if g.Present {
			fmt.Fprintf(&b, "tool %s: %s\n", g.Name, g.Path)
		} else {
			fmt.Fprintf(&b, "tool %s: missing\n", g.Name)
		}
	}
	fmt.Fprintf(&b, "sample lookup: %s\n", d.Sample)
	fmt.Fprintf(&b, "log %s (%d warnings or errors)\n", d.LogPath, len(d.LogLines))
	for _, line := range d.LogLines {
		fmt.Fprintf(&b, "  %s\n", line)
	}
	fmt.Fprintf(&b, "env %s\n", envText(d.Env))
	return b.String()
}

func doctorMarkdown(d doctorReport) string {
	var b strings.Builder
	b.WriteString("## agent-status doctor report\n\n")
	b.WriteString("Paste this block into the issue. Paths under your home directory, your user name and your host name are replaced. It has no agent text, prompts or tokens.\n\n")
	b.WriteString("```\n")
	b.WriteString(doctorText(d))
	b.WriteString("```\n")
	return b.String()
}

func envText(env [][2]string) string {
	parts := make([]string, 0, len(env))
	for _, kv := range env {
		parts = append(parts, kv[0]+"="+valueOr(kv[1], "unset"))
	}
	return strings.Join(parts, " ")
}

func sizeText(d doctorReport) string {
	if d.TermWidth > 0 && d.TermHeight > 0 {
		return fmt.Sprintf("%dx%d", d.TermWidth, d.TermHeight)
	}
	return "size unknown"
}

func presence(h harnessItem) string {
	if !h.Present {
		return "missing"
	}
	if !h.Readable {
		return "present, unreadable"
	}
	return "present, readable"
}

func valueOr(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

func short(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}

func firstLine(b []byte) string {
	s := strings.TrimSpace(string(b))
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return obs.SanitizeValue(s)
}

func scopeWord(s model.Scope) string {
	if s == model.ScopeAll {
		return "all"
	}
	return "session"
}

// envShape reports whether the value is present and shaped like an id without
// printing it.
func envShape(v string, pattern *regexp.Regexp) string {
	switch {
	case v == "":
		return "unset"
	case pattern.MatchString(v):
		return "set (valid)"
	default:
		return "set (odd shape)"
	}
}

func envPresence(v string) string {
	if v == "" {
		return ""
	}
	return "set"
}

// sessionIDPattern and blockIDPattern mirror internal/place: doctor never passes
// an env value to rex unless it matches.
var (
	sessionIDPattern = regexp.MustCompile(`^session:[A-Za-z0-9-]+$`)
	blockIDPattern   = regexp.MustCompile(`^block:[A-Za-z0-9-]+$`)
)
