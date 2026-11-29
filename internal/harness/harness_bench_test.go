package harness_test

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nchandar/rex-agent-status/internal/harness/claude"
	"github.com/nchandar/rex-agent-status/internal/harness/codex"
	"github.com/nchandar/rex-agent-status/internal/harness/opencode"
	"github.com/nchandar/rex-agent-status/internal/harness/pi"
)

const (
	benchPID = 4242
	benchCwd = "/work/proj"
)

// spawns counts runner calls by command name. Fixtures live in a temp dir
// under /tmp so the repo and real user data are never touched.
type spawns struct {
	ps, lsof, sqlite, other atomic.Int64
	lsofOpen                string // path reported by "lsof -p pid -Fn", empty for none
	startedAt               time.Time
}

func (s *spawns) total() int64 { return s.ps.Load() + s.lsof.Load() + s.sqlite.Load() + s.other.Load() }

func (s *spawns) run(name string, args ...string) ([]byte, error) {
	switch name {
	case "ps":
		s.ps.Add(1)
		joined := strings.Join(args, " ")
		switch {
		case strings.Contains(joined, "lstart"):
			return []byte(s.startedAt.Local().Format("Mon Jan _2 15:04:05 2006") + "\n"), nil
		case strings.Contains(joined, "args="):
			return []byte("node /usr/lib/pi-coding-agent/cli.js\n"), nil
		default:
			return []byte(s.comm() + "\n"), nil
		}
	case "lsof":
		s.lsof.Add(1)
		if len(args) > 0 && args[0] == "-a" {
			return []byte("p4242\nfcwd\nn" + benchCwd + "\n"), nil
		}
		if s.lsofOpen != "" {
			return []byte("p4242\nfn" + s.lsofOpen + "\n"), nil
		}
		return []byte("p4242\n"), nil
	case "sqlite3":
		s.sqlite.Add(1)
		return exec.Command(name, args...).Output()
	}
	s.other.Add(1)
	return nil, fmt.Errorf("unexpected %s", name)
}

var commName = "codex"

func (s *spawns) comm() string { return commName }

func fixtureRoot(b *testing.B) string {
	b.Helper()
	dir, err := os.MkdirTemp("/tmp", "agent-status-perf-")
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { os.RemoveAll(dir) })
	return dir
}

func mustWrite(b *testing.B, path string, data []byte) {
	b.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		b.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		b.Fatal(err)
	}
}

func claudeLine(i int) string {
	if i%2 == 0 {
		return fmt.Sprintf(`{"type":"user","message":{"content":"turn %d please do the thing"}}`+"\n", i)
	}
	return fmt.Sprintf(`{"type":"assistant","message":{"id":"msg_%d","model":"claude-sonnet-5-5","content":[{"type":"text","text":"%s"}],"usage":{"input_tokens":1200,"output_tokens":340,"cache_read_input_tokens":90000,"cache_creation_input_tokens":500}}}`+"\n", i, strings.Repeat("x", 600))
}

// claudeHome writes a ~size MB transcript for benchPID.
func claudeHome(b *testing.B, size int) (home, transcript string) {
	home = fixtureRoot(b)
	slug := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, benchCwd)
	mustWrite(b, filepath.Join(home, ".claude", "sessions", fmt.Sprint(benchPID)+".json"),
		[]byte(fmt.Sprintf(`{"pid":%d,"sessionId":"sess-1","cwd":%q}`, benchPID, benchCwd)))
	var buf bytes.Buffer
	for i := 0; buf.Len() < size; i++ {
		buf.WriteString(claudeLine(i))
	}
	transcript = filepath.Join(home, ".claude", "projects", slug, "sess-1.jsonl")
	mustWrite(b, transcript, buf.Bytes())
	return home, transcript
}

// BenchmarkClaudeLookup: cold is the first read of a 50 MB transcript, warm
// is a poll after one appended turn. Bytes read is reported by the cold run.
func BenchmarkClaudeLookup(b *testing.B) {
	home, transcript := claudeHome(b, 50<<20)
	b.Run("cold-50MB", func(b *testing.B) {
		b.ReportAllocs()
		for range b.N {
			p := claude.New(home)
			if _, ok := p.Lookup(benchPID); !ok {
				b.Fatal("no lookup")
			}
		}
	})
	b.Run("warm-append-one-line", func(b *testing.B) {
		p := claude.New(home)
		p.Lookup(benchPID)
		b.ResetTimer()
		f, err := os.OpenFile(transcript, os.O_APPEND|os.O_WRONLY, 0)
		if err != nil {
			b.Fatal(err)
		}
		defer f.Close()
		b.ReportAllocs()
		for i := range b.N {
			f.WriteString(claudeLine(1000001 + 2*i + 1))
			p.Lookup(benchPID)
		}
	})
	b.Run("warm-unchanged", func(b *testing.B) {
		p := claude.New(home)
		p.Lookup(benchPID)
		b.ReportAllocs()
		b.ResetTimer()
		for range b.N {
			p.Lookup(benchPID)
		}
	})
}

// BenchmarkPiLookup builds a 500-file Pi session directory. cold drops the
// join cache every iteration (new provider); warm reuses it.
func BenchmarkPiLookup(b *testing.B) {
	home := fixtureRoot(b)
	start := time.Now().Add(-time.Hour).Truncate(time.Second)
	dir := filepath.Join(home, ".pi", "agent", "sessions", "--work-proj--")
	for i := range 500 {
		ts := start.Add(time.Duration(i-250) * time.Minute)
		head := fmt.Sprintf(`{"type":"session","version":3,"id":"s%03d","timestamp":%q,"cwd":%q}`+"\n", i, ts.UTC().Format(time.RFC3339Nano), benchCwd)
		body := `{"type":"message","id":"u1","message":{"role":"user","content":"hi"}}` + "\n" +
			`{"type":"message","id":"a1","message":{"role":"assistant","model":"gpt-5.5","provider":"openai","usage":{"input":100,"output":20,"cacheRead":3,"cacheWrite":1}}}` + "\n"
		mustWrite(b, filepath.Join(dir, fmt.Sprintf("%03d.jsonl", i)), []byte(head+body))
	}
	s := &spawns{startedAt: start}
	b.Run("cold", func(b *testing.B) {
		b.ReportAllocs()
		s.ps.Store(0)
		s.lsof.Store(0)
		for range b.N {
			p := pi.NewWithRunner(home, s.run)
			p.Lookup(benchPID)
		}
		b.ReportMetric(float64(s.total())/float64(b.N), "spawns/op")
	})
	b.Run("warm", func(b *testing.B) {
		p := pi.NewWithRunner(home, s.run)
		p.Lookup(benchPID)
		s.ps.Store(0)
		s.lsof.Store(0)
		b.ReportAllocs()
		for range b.N {
			p.Lookup(benchPID)
		}
		b.ReportMetric(float64(s.total())/float64(b.N), "spawns/op")
	})
}

// BenchmarkCodexLookup: 2000 rollout files over 100 day directories plus one
// 50 MB rollout. open-rollout resolves through lsof; by-cwd falls back to a scan.
func BenchmarkCodexLookup(b *testing.B) {
	home := fixtureRoot(b)
	root := filepath.Join(home, ".codex", "sessions")
	start := time.Now().Add(-time.Hour).Truncate(time.Second)
	head := func(id string, ts time.Time) string {
		return fmt.Sprintf(`{"timestamp":%q,"type":"session_meta","payload":{"id":%q,"timestamp":%q,"cwd":%q}}`+"\n", ts.UTC().Format(time.RFC3339Nano), id, ts.UTC().Format(time.RFC3339Nano), benchCwd)
	}
	tok := `{"timestamp":"2026-01-01T10:00:02.000Z","type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":{"input_tokens":1000,"cached_input_tokens":400,"output_tokens":50,"total_tokens":1050},"last_token_usage":{"input_tokens":200,"cached_input_tokens":100,"output_tokens":10,"total_tokens":210},"model_context_window":200000}}}` + "\n"
	big := filepath.Join(root, start.Local().Format("2006/01/02"), "rollout-big.jsonl")
	{
		var buf bytes.Buffer
		buf.WriteString(head("big", start))
		pad := `{"timestamp":"2026-01-01T10:00:01.000Z","type":"response_item","payload":{"type":"message","content":"` + strings.Repeat("y", 600) + `"}}` + "\n"
		for buf.Len() < 50<<20 {
			buf.WriteString(pad)
			buf.WriteString(tok)
		}
		os.MkdirAll(filepath.Dir(big), 0o755)
		mustWrite(b, big, buf.Bytes())
	}
	for i := range 2000 {
		ts := start.Add(-time.Duration(i+1) * 30 * time.Minute)
		path := filepath.Join(root, ts.Local().Format("2006/01/02"), fmt.Sprintf("rollout-%04d.jsonl", i))
		mustWrite(b, path, []byte(head(fmt.Sprint(i), ts)+tok))
	}
	commName = "codex"
	run := func(name string, openPath string) *spawns {
		return &spawns{startedAt: start, lsofOpen: openPath}
	}
	for _, tc := range []struct{ name, open string }{{"open-rollout-50MB", big}, {"by-cwd-scan", ""}} {
		b.Run(tc.name+"/cold", func(b *testing.B) {
			s := run("", tc.open)
			b.ReportAllocs()
			for range b.N {
				p := codex.NewWithRunner(home, s.run)
				if _, ok := p.Lookup(benchPID); !ok {
					b.Fatal("no lookup")
				}
			}
			b.ReportMetric(float64(s.total())/float64(b.N), "spawns/op")
		})
		b.Run(tc.name+"/warm", func(b *testing.B) {
			s := run("", tc.open)
			p := codex.NewWithRunner(home, s.run)
			p.Lookup(benchPID)
			s.ps.Store(0)
			s.lsof.Store(0)
			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				p.Lookup(benchPID)
			}
			b.ReportMetric(float64(s.total())/float64(b.N), "spawns/op")
		})
	}
}

// BenchmarkOpenCodeLookup uses a real sqlite3 against a synthetic DB of 300
// sessions and 60000 messages; each warm poll still spawns sqlite3.
func BenchmarkOpenCodeLookup(b *testing.B) {
	if _, err := exec.LookPath("sqlite3"); err != nil {
		b.Skip("sqlite3 not installed")
	}
	home := fixtureRoot(b)
	db := filepath.Join(home, ".local", "share", "opencode", "opencode.db")
	if err := os.MkdirAll(filepath.Dir(db), 0o755); err != nil {
		b.Fatal(err)
	}
	sql := `
create table session(id text primary key, directory text, model text, tokens_input int, tokens_output int, tokens_reasoning int, tokens_cache_read int, tokens_cache_write int, time_created int, time_updated int);
create table message(id text primary key, session_id text, data text, time_created int);
create index message_session on message(session_id);
with recursive n(i) as (select 0 union all select i+1 from n where i<299)
insert into session select 'ses_'||i, case when i=299 then '` + benchCwd + `' else '/work/other'||i end, '{"id":"gpt-5.2","providerID":"openai","variant":"high"}', 1000*i, 200*i, 10, 300, 7, 1767261600000+i, 1767261600000+i from n;
with recursive n(i) as (select 0 union all select i+1 from n where i<59999)
insert into message select 'm'||i, 'ses_'||(case when i%3=0 then 299 else i%299 end), json_object('role', case when i%2=0 then 'assistant' else 'user' end, 'tokens', json_object('total', 5000+i, 'input', 4000, 'cache', json_object('read', 100))), 1767261600000+i from n;
`
	if out, err := exec.Command("sqlite3", db, sql).CombinedOutput(); err != nil {
		b.Fatalf("sqlite3: %v: %s", err, out)
	}
	commName = "opencode"
	defer func() { commName = "codex" }()
	b.Run("cold", func(b *testing.B) {
		s := &spawns{startedAt: time.Now().Add(-time.Hour)}
		b.ReportAllocs()
		for range b.N {
			p := opencode.NewWithRunner(home, s.run)
			p.Lookup(benchPID)
		}
		b.ReportMetric(float64(s.total())/float64(b.N), "spawns/op")
	})
	b.Run("warm", func(b *testing.B) {
		s := &spawns{startedAt: time.Now().Add(-time.Hour)}
		p := opencode.NewWithRunner(home, s.run)
		p.Lookup(benchPID)
		s.ps.Store(0)
		s.lsof.Store(0)
		s.sqlite.Store(0)
		b.ReportAllocs()
		for range b.N {
			p.Lookup(benchPID)
		}
		b.ReportMetric(float64(s.total())/float64(b.N), "spawns/op")
	})
}
