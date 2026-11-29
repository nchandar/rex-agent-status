package rex_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/nchandar/rex-agent-status/internal/fakerex"
	"github.com/nchandar/rex-agent-status/internal/rex"
)

// A failed rex call must say why the server refused it: the CLI puts the
// reason on stderr, and dropping it left only "exit status 1".
func TestOutputKeepsFirstStderrLineOnCommandFailure(t *testing.T) {
	cases := []struct {
		name    string
		stderr  string
		want    string
		wantNot string
	}{
		{
			name:   "one line",
			stderr: "Error: \"iPhone\" is waiting to reconnect\n",
			want:   `rex -C client:ok do session.select session_id=session:a: exit status 1: Error: "iPhone" is waiting to reconnect`,
		},
		{
			name:   "first line only",
			stderr: "Error: Rex has no window\nsecond line\n",
			want:   ": exit status 1: Error: Rex has no window",
		},
		{
			name:   "empty stderr",
			stderr: "",
			want:   `rex -C client:ok do session.select session_id=session:a: exit status 1`,
		},
		{
			name:    "hostile escapes",
			stderr:  "\x1b[31mred\x1b]52;c;AAAA\x07\n",
			want:    ": red",
			wantNot: "\x1b",
		},
		{
			name:    "one megabyte line",
			stderr:  strings.Repeat("A", 1<<20) + "\n",
			want:    ": " + strings.Repeat("A", 200),
			wantNot: strings.Repeat("A", 201),
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := fakerex.Install(t)
			fake.Fail([]string{"-C", "client:ok", "do", "session.select", "session_id=session:a"}, tc.stderr)
			out, err := (&rex.Exec{Bin: "rex"}).Output(context.Background(),
				"-C", "client:ok", "do", "session.select", "session_id=session:a")
			if !errors.Is(err, rex.ErrCommand) {
				t.Fatalf("error = %v, want ErrCommand", err)
			}
			if out != nil {
				t.Fatalf("output = %q, want nil", out)
			}
			msg := err.Error()
			if !strings.HasPrefix(msg, "rex command failed: ") {
				t.Fatalf("error lacks the command prefix: %q", msg)
			}
			if !strings.Contains(msg, tc.want) {
				t.Fatalf("error = %q, want it to contain %q", msg, tc.want)
			}
			if tc.wantNot != "" && strings.Contains(msg, tc.wantNot) {
				t.Fatalf("error kept %q: %q", tc.wantNot, msg)
			}
			if len(msg) > 400 {
				t.Fatalf("error is not bounded: %d bytes", len(msg))
			}
		})
	}
}
