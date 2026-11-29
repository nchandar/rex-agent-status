//go:build !unix

package place

import (
	"errors"
	"os"
)

// errLockUnsupported marks a platform without advisory file locks.
var errLockUnsupported = errors.New("place: locks are unsupported on this platform")

func flockExclusive(*os.File) error { return errLockUnsupported }

func flockRelease(*os.File) {}

func fileUID(os.FileInfo) (int, bool) { return 0, false }
