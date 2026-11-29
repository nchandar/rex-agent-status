package obs

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"sync"
)

// Defaults for the on-disk log.
const (
	DefaultMaxBytes int64 = 1 << 20
	DefaultKeep           = 3
	defaultDirPerm        = 0o700
	defaultFilePerm       = 0o600
)

// rotator appends to one log file, rotating to path.1, path.2 before the file
// would pass max. Every open is checked with Lstat: a symlink, FIFO or foreign
// owner is refused rather than followed, the same rule internal/place uses.
type rotator struct {
	mu     sync.Mutex
	path   string
	max    int64
	keep   int
	f      *os.File
	size   int64
	closed bool
}

func newRotator(path string, max int64, keep int) *rotator {
	if max <= 0 {
		max = DefaultMaxBytes
	}
	if keep <= 0 {
		keep = DefaultKeep
	}
	return &rotator{path: path, max: max, keep: keep}
}

// validatePath is the cheap pre-flight Open runs so an unsafe path fails at
// startup, not on the first warning in the middle of a session.
func validatePath(path string) error {
	fi, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return safeFile(path, fi)
}

func safeFile(path string, fi os.FileInfo) error {
	if fi.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s: refusing symlink", path)
	}
	if !fi.Mode().IsRegular() {
		return fmt.Errorf("%s: not a regular file", path)
	}
	if linkCount(fi) > 1 {
		return fmt.Errorf("%s: refusing hardlink", path)
	}
	if !ownerOK(fi) {
		return fmt.Errorf("%s: not owned by this user", path)
	}
	return nil
}

func (r *rotator) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return 0, os.ErrClosed
	}
	if err := r.ensure(); err != nil {
		return 0, err
	}
	if r.size > 0 && r.size+int64(len(p)) > r.max {
		if err := r.rotate(); err != nil {
			return 0, err
		}
	}
	n, err := r.f.Write(p)
	r.size += int64(n)
	return n, err
}

func (r *rotator) ensure() error {
	if r.f != nil {
		return nil
	}
	if err := ensureDir(filepath.Dir(r.path)); err != nil {
		return err
	}
	if err := validatePath(r.path); err != nil {
		return err
	}
	f, err := openLog(r.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, defaultFilePerm)
	if err != nil {
		return err
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return err
	}
	if err := safeFile(r.path, fi); err != nil {
		_ = f.Close()
		return err
	}
	if fi.Mode().Perm()&0o077 != 0 {
		if err := f.Chmod(defaultFilePerm); err != nil {
			_ = f.Close()
			return err
		}
	}
	r.f, r.size = f, fi.Size()
	return nil
}

// ensureDir creates and verifies the state directory: 0700, this user, not a
// symlink. A world-readable state dir would expose the log to every account.
func ensureDir(dir string) error {
	if err := os.MkdirAll(dir, defaultDirPerm); err != nil {
		return err
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if fi.Mode()&os.ModeSymlink != 0 || !fi.IsDir() {
		return fmt.Errorf("%s: refusing unsafe state directory", dir)
	}
	if !ownerOK(fi) {
		return fmt.Errorf("%s: not owned by this user", dir)
	}
	if fi.Mode().Perm()&0o077 != 0 {
		if err := os.Chmod(dir, defaultDirPerm); err != nil {
			return err
		}
	}
	return nil
}

func (r *rotator) rotate() error {
	if r.f != nil {
		if err := r.f.Close(); err != nil {
			return err
		}
		r.f = nil
	}
	// The oldest backup falls off first, then every slot shifts up one.
	_ = os.Remove(r.path + "." + strconv.Itoa(r.keep))
	for i := r.keep - 1; i >= 1; i-- {
		from := r.path + "." + strconv.Itoa(i)
		to := r.path + "." + strconv.Itoa(i+1)
		if err := os.Rename(from, to); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	if err := os.Rename(r.path, r.path+".1"); err != nil && !os.IsNotExist(err) {
		return err
	}
	r.size = 0
	return r.ensure()
}

func (r *rotator) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil
	}
	r.closed = true
	if r.f == nil {
		return nil
	}
	err := r.f.Close()
	r.f = nil
	return err
}

var _ io.Writer = (*rotator)(nil)
