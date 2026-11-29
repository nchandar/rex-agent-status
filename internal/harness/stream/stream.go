// Package stream counts JSONL records by reading a file once and resuming
// from the last complete line, so a large transcript is never reread.
package stream

import (
	"bufio"
	"errors"
	"hash/fnv"
	"io"
	"os"
	"time"

	"github.com/nchandar/rex-agent-status/internal/harness/lines"
	"github.com/nchandar/rex-agent-status/internal/obs"
)

const (
	// HeadWindow is the prefix compared to notice a rewritten file.
	HeadWindow = 4 << 10
	// DefaultMaxSeen bounds the duplicate-id set per file. Claude repeats one
	// assistant message only on adjacent content-block lines.
	DefaultMaxSeen = 4096
	// DefaultMaxLine skips a hostile record over 8 MiB instead of buffering it.
	DefaultMaxLine = 8 << 20
)

// Limits bound one Read. A zero field takes its default.
type Limits struct {
	Budget  time.Duration
	MaxScan int64
	MaxLine int
	OnSkip  func()
}

// State is the resume point and identity of one file. The caller owns it.
type State struct {
	file     os.FileInfo
	size     int64
	modNano  int64
	head     uint64
	headLen  int
	armed    bool
	offset   int64
	scanned  int64
	complete bool
	capped   bool
	skipped  int
	seen     map[string]struct{}
	order    []string
}

// Stable reports that fi is the same file at the size and mtime already read.
func (s *State) Stable(fi os.FileInfo) bool {
	return s.file != nil && os.SameFile(s.file, fi) &&
		s.size == fi.Size() && s.modNano == fi.ModTime().UnixNano()
}

// Done reports that no further read can add a byte.
func (s *State) Done() bool { return s.complete || s.capped }

// Complete reports that the whole file was read.
func (s *State) Complete() bool { return s.complete }

// Capped reports that the hard scan limit froze the counters.
func (s *State) Capped() bool { return s.capped }

// Offset is the first byte not yet consumed.
func (s *State) Offset() int64 { return s.offset }

// Scanned is the total bytes consumed since the last reset.
func (s *State) Scanned() int64 { return s.scanned }

// Skipped is the number of over-long lines discarded.
func (s *State) Skipped() int { return s.skipped }

// SeenIDCount is the number of remembered message ids.
func (s *State) SeenIDCount() int { return len(s.seen) }

// Seen reports whether id was counted before and remembers it. An empty id is
// never deduped, matching a line with no message id.
func (s *State) Seen(id string) bool {
	if id == "" {
		return false
	}
	if s.seen == nil {
		s.seen = make(map[string]struct{})
	}
	if _, ok := s.seen[id]; ok {
		return true
	}
	s.seen[id] = struct{}{}
	s.order = append(s.order, id)
	if len(s.order) > DefaultMaxSeen {
		delete(s.seen, s.order[0])
		s.order = s.order[1:]
	}
	return false
}

// Prepare decides whether fi continues the counted file. It returns reset true
// when the caller must drop its counters, which happens for a new inode, a
// shrink, or a rewritten head. A call on an unchanged file reads nothing.
func (s *State) Prepare(f *os.File, fi os.FileInfo) (bool, error) {
	size := fi.Size()
	if s.file != nil && os.SameFile(s.file, fi) && size >= s.offset && s.armed {
		if size == s.size && fi.ModTime().UnixNano() == s.modNano {
			return false, nil
		}
		same, err := s.sameHead(f, size)
		if err != nil {
			return false, err
		}
		if same {
			s.size, s.modNano = size, fi.ModTime().UnixNano()
			s.complete = false
			return false, nil
		}
	}
	s.resetProgress()
	s.file, s.armed = fi, true
	s.size = size
	s.modNano = fi.ModTime().UnixNano()
	return true, s.readHead(f, size)
}

func (s *State) resetProgress() {
	s.offset, s.scanned, s.skipped = 0, 0, 0
	s.complete, s.capped = false, false
	s.seen, s.order = nil, nil
}

func (s *State) readHead(f *os.File, size int64) error {
	n := int64(HeadWindow)
	if size < n {
		n = size
	}
	s.headLen, s.head = int(n), hash(nil)
	if n == 0 {
		return nil
	}
	buf := make([]byte, n)
	if _, err := f.ReadAt(buf, 0); err != nil {
		return err
	}
	s.head = hash(buf)
	return nil
}

func (s *State) sameHead(f *os.File, size int64) (bool, error) {
	if int64(s.headLen) > size {
		return false, nil
	}
	buf := make([]byte, s.headLen)
	if _, err := f.ReadAt(buf, 0); err != nil {
		return false, err
	}
	return hash(buf) == s.head, nil
}

// Read consumes complete lines from the saved offset until the file ends, the
// per-call budget runs out or the hard limit is reached. A partial last line
// stays unread for the next call.
func (s *State) Read(f *os.File, fi os.FileInfo, lim Limits, apply func([]byte)) error {
	if s.file == nil || !os.SameFile(s.file, fi) || fi.Size() < s.offset {
		return errors.New("stream: state is not prepared for this file")
	}
	if lim.MaxLine <= 0 {
		lim.MaxLine = DefaultMaxLine
	}
	if lim.MaxScan <= 0 {
		lim.MaxScan = 512 << 20
	}
	if s.capped {
		return nil
	}
	size := fi.Size()
	s.size, s.modNano = size, fi.ModTime().UnixNano()
	if s.offset >= size {
		s.complete = true
		return nil
	}
	s.complete = false
	if _, err := f.Seek(s.offset, io.SeekStart); err != nil {
		return err
	}
	n := size - s.offset
	cappedByLimit := false
	if rem := lim.MaxScan - s.scanned; rem <= n {
		n, cappedByLimit = rem, true
	}
	if n <= 0 {
		s.capped = true
		return nil
	}
	src := &counter{r: io.LimitReader(f, n)}
	br := bufio.NewReaderSize(src, 64<<10)
	start := time.Now()
	for s.offset < size {
		if s.scanned >= lim.MaxScan {
			s.capped = true
			break
		}
		line, got, err := lines.Read(br, lim.MaxLine)
		obs.HarnessBytes(got)
		s.offset += got
		s.scanned += got
		if errors.Is(err, lines.ErrTooLong) {
			s.skipped++
			if lim.OnSkip != nil {
				lim.OnSkip()
			}
			continue
		}
		if err != nil {
			break
		}
		apply(line)
		if lim.Budget > 0 && time.Since(start) >= lim.Budget {
			break
		}
	}
	if !s.capped && s.offset >= size {
		s.complete = true
	}
	if !s.complete && cappedByLimit && src.n >= n {
		s.capped = true
	}
	return nil
}

// counter reports how much of a limited source the reader pulled, so a line
// cut by the hard cap is recognized as capped rather than merely partial.
type counter struct {
	r io.Reader
	n int64
}

func (c *counter) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}

func hash(b []byte) uint64 {
	h := fnv.New64a()
	h.Write(b)
	return h.Sum64()
}
