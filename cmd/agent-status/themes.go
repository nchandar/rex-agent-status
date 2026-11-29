package main

import (
	"fmt"
	"io"

	"github.com/nchandar/rex-agent-status/internal/theme"
)

// runThemes prints built-in and user theme names, marking the default.
func runThemes(args []string, w io.Writer) error {
	if len(args) != 0 {
		return fmt.Errorf("themes: unexpected argument %q", args[0])
	}
	seen := make(map[string]bool)
	for _, name := range theme.Names() {
		mark := ""
		if name == theme.DefaultName {
			mark = " (default)"
		}
		fmt.Fprintf(w, "%s%s\n", name, mark)
		seen[name] = true
	}
	for _, name := range theme.UserNames() {
		if !seen[name] {
			fmt.Fprintln(w, name)
		}
	}
	return nil
}
