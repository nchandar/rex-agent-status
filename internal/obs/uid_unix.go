//go:build unix

package obs

import (
	"os"
	"syscall"
)

// ownerOK reports whether the file belongs to this user.
func ownerOK(fi os.FileInfo) bool {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	return int(st.Uid) == os.Getuid()
}

// linkCount is the hardlink count; one means the only name for the inode.
func linkCount(fi os.FileInfo) uint64 {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return 1
	}
	return uint64(st.Nlink)
}

// openLog opens path without following a symlink and without blocking on a
// FIFO, then clears non-blocking mode for a regular file. Lstat-then-open is a
// race; these flags make the open itself safe.
func openLog(path string, flag int, perm os.FileMode) (*os.File, error) {
	f, err := os.OpenFile(path, flag|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, perm)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err != nil {
		_ = f.Close()
		return nil, err
	}
	if fi.Mode().IsRegular() {
		if err := syscall.SetNonblock(int(f.Fd()), false); err != nil {
			_ = f.Close()
			return nil, err
		}
	}
	return f, nil
}
