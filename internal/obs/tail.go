package obs

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// MaxTailBytes bounds how much of the log a read touches. A hostile or runaway
// file cannot make `agent-status logs` load gigabytes.
const MaxTailBytes int64 = 512 << 10

// OpenRegular opens path only when Lstat, ownership and the opened inode all
// agree it is this user's regular file. Opening a FIFO would block forever.
func OpenRegular(path string) (*os.File, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if err := safeFile(path, fi); err != nil {
		return nil, err
	}
	f, err := openLog(path, os.O_RDONLY, 0)
	if err != nil {
		return nil, err
	}
	opened, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(fi, opened) {
		_ = f.Close()
		return nil, fmt.Errorf("%s: changed while opening", path)
	}
	return f, nil
}

// Tail returns the last n lines of the log, reading at most MaxTailBytes.
func Tail(path string, n int) ([]string, error) { return tailLines(path, n, false) }

// ReadLevels returns the last n warning and error lines.
func ReadLevels(path string, n int) ([]string, error) { return tailLines(path, n, true) }

func tailLines(path string, n int, onlyLevels bool) ([]string, error) {
	if n <= 0 {
		return nil, nil
	}
	f, err := OpenRegular(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := fi.Size()
	offset := int64(0)
	if size > MaxTailBytes {
		offset = size - MaxTailBytes
	}
	buf := make([]byte, size-offset)
	read, readErr := f.ReadAt(buf, offset)
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return nil, readErr
	}
	buf = buf[:read]
	text := string(buf)
	if offset > 0 {
		// The first line is a fragment; drop it.
		if i := strings.IndexByte(text, '\n'); i >= 0 {
			text = text[i+1:]
		} else {
			text = ""
		}
	}
	raw := strings.Split(strings.TrimRight(text, "\n"), "\n")
	out := make([]string, 0, n)
	for i := len(raw) - 1; i >= 0 && len(out) < n; i-- {
		line := raw[i]
		if line == "" {
			continue
		}
		if onlyLevels {
			switch lineLevel(line) {
			case LevelWarn, LevelError:
			default:
				continue
			}
		}
		out = append(out, line)
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	// Sanitize on read as well as on write: another same-user process, an
	// older build or a hand edit can leave control bytes in the file.
	for i := range out {
		out[i] = SanitizeValue(out[i])
	}
	return out, nil
}
