package rex

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/nchandar/rex-agent-status/internal/model"
	"github.com/nchandar/rex-agent-status/internal/obs"
)

// ErrUnreachable means Rex could not be run or the server could not be reached.
var ErrUnreachable = errors.New("rex unreachable")

// ErrCommand means rex ran and answered with a nonzero exit, such as a refused
// client action. Unlike ErrUnreachable, the server was there to answer.
var ErrCommand = errors.New("rex command failed")

// Runner runs the rex CLI. Output serves finite queries; Stream serves the
// long-lived event feed.
type Runner interface {
	Output(ctx context.Context, args ...string) ([]byte, error)
	Stream(ctx context.Context, args ...string) (io.ReadCloser, error)
}

// Exec is the Runner backed by a rex binary.
type Exec struct {
	Bin     string
	Timeout time.Duration
}

// maxOutput bounds one rex CLI reply. A hostile or buggy server must not be
// able to make the pane allocate without limit.
const maxOutput = 8 << 20

// maxStderrLine bounds the reason kept from a failed CLI call.
const maxStderrLine = 200

// Output runs one finite rex call under the configured timeout.
func (e *Exec) Output(ctx context.Context, args ...string) (out []byte, err error) {
	start := time.Now()
	defer func() {
		obs.RexCall(callKind(args), time.Since(start), err, len(out), exitCode(err))
	}()
	ctx, cancel := context.WithTimeout(ctx, e.timeout())
	defer cancel()
	cmd := exec.CommandContext(ctx, e.bin(), args...)
	cmd.WaitDelay = 100 * time.Millisecond
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("%w: rex %s: %v", ErrUnreachable, strings.Join(args, " "), err)
	}
	// Keep only the first stderr line: it carries the server's refusal reason.
	stderr := &firstLine{}
	cmd.Stderr = stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("%w: rex %s: %v", ErrUnreachable, strings.Join(args, " "), err)
	}
	out, readErr := io.ReadAll(io.LimitReader(stdout, maxOutput+1))
	if readErr == nil && len(out) > maxOutput {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return nil, fmt.Errorf("%w: rex %s: output exceeds %d bytes", ErrUnreachable, strings.Join(args, " "), maxOutput)
	}
	waitErr := cmd.Wait()
	if readErr != nil {
		return nil, fmt.Errorf("%w: rex %s: %v", ErrUnreachable, strings.Join(args, " "), readErr)
	}
	if waitErr != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, fmt.Errorf("%w: rex %s: timeout", ErrUnreachable, strings.Join(args, " "))
		}
		// A killed call is unreachable; a call rex itself completed is an answer.
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%w: rex %s: %v", ErrUnreachable, strings.Join(args, " "), waitErr)
		}
		err := fmt.Errorf("%w: rex %s: %v", ErrCommand, strings.Join(args, " "), waitErr)
		if reason := stderr.String(); reason != "" {
			err = fmt.Errorf("%w: %s", err, reason)
		}
		return nil, err
	}
	return out, nil
}

// firstLine drains stderr but keeps one bounded, sanitized line for the error.
type firstLine struct {
	line []byte
	done bool
}

func (w *firstLine) Write(p []byte) (int, error) {
	if !w.done {
		for _, b := range p {
			if b == '\n' {
				w.done = true
				break
			}
			if len(w.line) < maxStderrLine {
				w.line = append(w.line, b)
			}
		}
	}
	return len(p), nil
}

func (w *firstLine) String() string {
	s := model.Sanitize(string(w.line))
	if len(s) <= maxStderrLine {
		return s
	}
	cut := maxStderrLine
	for cut > 0 && s[cut]&0xC0 == 0x80 {
		cut--
	}
	return s[:cut]
}

// callKind names a rex call for metrics without logging argv values.
func callKind(args []string) string {
	if len(args) == 0 {
		return "other"
	}
	second := ""
	if len(args) > 1 {
		second = args[1]
	}
	switch args[0] {
	case "ls":
		return "ls"
	case "block":
		switch second {
		case "ls":
			return "block.ls"
		case "close":
			return "place"
		case "call":
			for _, a := range args[2:] {
				switch a {
				case "program_status":
					return "program_status"
				case "process":
					return "process"
				}
			}
		}
	case "window":
		if second == "ls" {
			return "window.ls"
		}
	case "focus":
		return "focus"
	case "split", "run":
		return "place"
	}
	return "other"
}

// Stream starts the event feed. Its lifetime follows ctx, not the call timeout.
func (e *Exec) Stream(ctx context.Context, args ...string) (io.ReadCloser, error) {
	cmd := exec.CommandContext(ctx, e.bin(), args...)
	cmd.WaitDelay = 100 * time.Millisecond
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("%w: rex %s: %v", ErrUnreachable, strings.Join(args, " "), err)
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("%w: rex %s: %v", ErrUnreachable, strings.Join(args, " "), err)
	}
	obs.StreamOpen()
	return &procStream{rc: stdout, cmd: cmd}, nil
}

func (e *Exec) bin() string {
	if e.Bin == "" {
		return "rex"
	}
	return e.Bin
}

func (e *Exec) timeout() time.Duration {
	if e.Timeout <= 0 {
		return 3 * time.Second
	}
	return e.Timeout
}

type procStream struct {
	rc   io.ReadCloser
	cmd  *exec.Cmd
	once sync.Once
}

func (s *procStream) Read(p []byte) (int, error) { return s.rc.Read(p) }

func (s *procStream) Close() error {
	s.once.Do(func() {
		if s.cmd.Process != nil {
			_ = s.cmd.Process.Kill()
		}
		_ = s.rc.Close()
		_ = s.cmd.Wait()
	})
	return nil
}

// exitCode reports the CLI exit status, or -1 when the process never started
// (spawn failure, decode failure) or was killed on timeout.
func exitCode(err error) int {
	if err == nil {
		return 0
	}
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		return ee.ExitCode()
	}
	return -1
}
