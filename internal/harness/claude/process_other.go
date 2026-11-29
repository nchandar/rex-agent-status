//go:build !unix

package claude

import "time"

// processAlive cannot be checked portably here, so a name match is refused
// rather than trusted on a platform this pane does not ship for.
func processAlive(int) bool { return false }

// processStart is unavailable without ps, so a recorded procStart is not
// verifiable and the name match is refused.
func processStart(int) (time.Time, bool) { return time.Time{}, false }
