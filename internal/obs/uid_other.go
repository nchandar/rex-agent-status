//go:build !unix

package obs

import "os"

// ownerOK is unavailable off unix; ownership is then trusted to the OS ACLs.
func ownerOK(os.FileInfo) bool { return true }

// linkCount is not portable; treat every file as singly linked.
func linkCount(os.FileInfo) uint64 { return 1 }

// openLog has no O_NOFOLLOW or O_NONBLOCK off unix.
func openLog(path string, flag int, perm os.FileMode) (*os.File, error) {
	return os.OpenFile(path, flag, perm)
}
