package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"time"

	"github.com/nchandar/rex-agent-status/internal/obs"
)

// runLogs prints the newest log lines. It reads the file through obs.Tail, so a
// symlink, FIFO or foreign-owned file is refused instead of followed.
func runLogs(args []string, stdout, stderr io.Writer) error {
	fl := flag.NewFlagSet("logs", flag.ContinueOnError)
	fl.SetOutput(stderr)
	count := fl.Int("n", 50, "lines to print")
	follow := fl.Bool("follow", false, "print new lines as they arrive")
	if err := fl.Parse(args); err != nil {
		return err
	}
	if fl.NArg() > 0 {
		return fmt.Errorf("logs: unexpected argument %q", fl.Arg(0))
	}
	if *count <= 0 {
		return errors.New("logs: -n must be positive")
	}
	path := obs.Path()
	if *follow {
		return followLog(path, *count, stdout)
	}
	lines, err := obs.Tail(path, *count)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			fmt.Fprintf(stdout, "no log yet at %s\n", obs.HomePath(path))
			return nil
		}
		return fmt.Errorf("logs: %w", err)
	}
	for _, line := range lines {
		fmt.Fprintln(stdout, line)
	}
	return nil
}

// followInterval is the poll period; a variable so tests need not sleep long.
var followInterval = 500 * time.Millisecond

// lineSanitizer writes complete lines through obs.SanitizeValue and keeps a
// partial line across reads, so an escape split across polls is still removed.
// followLog reads a file another process may have written, so this is the
// same on-read rule Tail and doctor apply.
type lineSanitizer struct {
	w       io.Writer
	pending []byte
	err     error
}

// maxFollowLine bounds the partial line kept between polls, so a file with no
// newline cannot grow memory.
const maxFollowLine = 64 << 10

func (s *lineSanitizer) Write(p []byte) (int, error) {
	s.pending = append(s.pending, p...)
	for {
		i := bytes.IndexByte(s.pending, '\n')
		if i < 0 {
			break
		}
		if err := s.emit(string(s.pending[:i])); err != nil {
			return 0, err
		}
		s.pending = s.pending[i+1:]
	}
	if len(s.pending) > maxFollowLine {
		chunk := string(s.pending[:maxFollowLine])
		s.pending = append([]byte(nil), s.pending[maxFollowLine:]...)
		if err := s.emit(chunk); err != nil {
			return 0, err
		}
	}
	return len(p), nil
}

func (s *lineSanitizer) emit(line string) error {
	if s.err != nil {
		return s.err
	}
	if _, err := fmt.Fprintln(s.w, obs.SanitizeValue(line)); err != nil {
		s.err = err
		return err
	}
	return nil
}

// flush writes the trailing partial line, used when the file rotates.
func (s *lineSanitizer) flush() error {
	if len(s.pending) == 0 {
		return s.err
	}
	line := string(s.pending)
	s.pending = nil
	return s.emit(line)
}

// followLog prints the tail, then polls for new bytes. Rotation is detected by
// inode change or a smaller size, and the new file is read from the start.
func followLog(path string, n int, w io.Writer) error {
	if lines, err := obs.Tail(path, n); err == nil {
		for _, line := range lines {
			fmt.Fprintln(w, line)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("logs: %w", err)
	}
	var offset int64
	var current os.FileInfo
	if fi, err := os.Stat(path); err == nil {
		offset, current = fi.Size(), fi
	}
	san := &lineSanitizer{w: w}
	ticker := time.NewTicker(followInterval)
	defer ticker.Stop()
	for range ticker.C {
		fi, err := os.Stat(path)
		if err != nil {
			offset, current = 0, nil
			continue
		}
		if current == nil || !os.SameFile(current, fi) {
			if current != nil {
				_ = san.flush()
				fmt.Fprintln(w, "--- log rotated ---")
			}
			offset = 0
		} else if fi.Size() < offset {
			_ = san.flush()
			offset = 0
		}
		current = fi
		if fi.Size() == offset {
			continue
		}
		n, err := copyFrom(path, offset, san)
		if err != nil {
			if san.err != nil {
				return fmt.Errorf("logs: %w", san.err)
			}
			continue
		}
		offset += n
	}
	return nil
}

// copyFrom writes the bytes after offset, capped per poll so a burst cannot
// dump an unbounded buffer. It returns how many bytes were written.
func copyFrom(path string, offset int64, w io.Writer) (int64, error) {
	f, err := obs.OpenRegular(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return 0, err
	}
	buf := make([]byte, 1<<20)
	n, err := f.Read(buf)
	if n > 0 {
		if _, werr := w.Write(buf[:n]); werr != nil {
			return 0, werr
		}
	}
	if err != nil && !errors.Is(err, io.EOF) {
		return 0, err
	}
	return int64(n), nil
}
