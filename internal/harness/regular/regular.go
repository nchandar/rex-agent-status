// Package regular opens agent-written files without trusting their type. A
// path under a home directory an agent can write may be a FIFO or a device:
// opening one blocks or feeds unbounded data, so only regular files pass.
package regular

import (
	"errors"
	"os"
)

// ErrNotRegular reports a path that is not a plain file.
var ErrNotRegular = errors.New("not a regular file")

// Open returns a regular file at path, or an error. The open is non-blocking
// where the platform allows it, so a swap between the check and the open
// cannot hang the caller; the descriptor is re-checked afterwards.
func Open(path string) (*os.File, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, ErrNotRegular
	}
	f, err := openNonBlocking(path)
	if err != nil {
		return nil, err
	}
	opened, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if !opened.Mode().IsRegular() {
		_ = f.Close()
		return nil, ErrNotRegular
	}
	return f, nil
}

// Stat reports a regular file at path without opening it.
func Stat(path string) (os.FileInfo, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, ErrNotRegular
	}
	return fi, nil
}
