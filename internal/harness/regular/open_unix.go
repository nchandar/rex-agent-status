//go:build unix

package regular

import (
	"os"
	"syscall"
)

// openNonBlocking keeps a FIFO swapped in after the Lstat from blocking open.
func openNonBlocking(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}
