// Package lines reads untrusted JSONL records without trusting their length.
package lines

import (
	"bufio"
	"errors"
)

// ErrTooLong reports a line over the cap. The returned count still covers the
// discarded bytes so the caller can advance its offset.
var ErrTooLong = errors.New("line exceeds cap")

// Read returns the next complete line without its newline. n is always the
// bytes consumed; on a read error nothing is consumed because the line is
// incomplete. A line over max is discarded chunk by chunk, never buffered.
func Read(br *bufio.Reader, max int) (line []byte, n int64, err error) {
	chunk, err := br.ReadSlice('\n')
	n = int64(len(chunk))
	if err == nil {
		if n-1 > int64(max) {
			return nil, n, ErrTooLong
		}
		return dropNewline(chunk), n, nil
	}
	if err != bufio.ErrBufferFull {
		return nil, 0, err
	}

	content := int64(len(chunk))
	tooLong := content > int64(max)
	var buf []byte
	if !tooLong {
		buf = append(buf, chunk...)
	}
	for {
		chunk, err = br.ReadSlice('\n')
		n += int64(len(chunk))
		switch err {
		case nil:
			content += int64(len(chunk) - 1)
			if content > int64(max) {
				return nil, n, ErrTooLong
			}
			buf = append(buf, dropNewline(chunk)...)
			return buf, n, nil
		case bufio.ErrBufferFull:
			content += int64(len(chunk))
			if content > int64(max) {
				tooLong = true
			}
			if !tooLong {
				buf = append(buf, chunk...)
			}
		default:
			return nil, 0, err
		}
	}
}

func dropNewline(b []byte) []byte {
	if len(b) > 0 && b[len(b)-1] == '\n' {
		return b[:len(b)-1]
	}
	return b
}
