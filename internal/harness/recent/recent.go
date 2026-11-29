// Package recent limits a directory walk to the newest matching files so an
// adapter never head-reads an unbounded session history.
package recent

import (
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type file struct {
	path string
	mod  time.Time
}

// Files returns up to max files under root with suffix, newest first by mtime.
// The walk still visits every entry, but only max file heads are candidates.
func Files(root, suffix string, max int) []string {
	if max <= 0 {
		return nil
	}
	best := make([]file, 0, max)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(d.Name(), suffix) {
			return nil
		}
		fi, err := d.Info()
		if err != nil || fi.IsDir() {
			return nil
		}
		c := file{path: path, mod: fi.ModTime()}
		i := sort.Search(len(best), func(i int) bool { return best[i].mod.Before(c.mod) })
		best = append(best, file{})
		copy(best[i+1:], best[i:])
		best[i] = c
		if len(best) > max {
			best = best[:max]
		}
		return nil
	})
	if err != nil {
		return nil
	}
	paths := make([]string, len(best))
	for i, f := range best {
		paths[i] = f.path
	}
	return paths
}
