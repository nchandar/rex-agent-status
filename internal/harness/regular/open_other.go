//go:build !unix

package regular

import "os"

// openNonBlocking has no portable non-blocking flag; the Lstat check and the
// descriptor re-check still reject anything that is not a regular file.
func openNonBlocking(path string) (*os.File, error) { return os.Open(path) }
