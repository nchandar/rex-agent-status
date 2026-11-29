package claude

import "strings"

// Anthropic documents a 200k context window for Claude 3 and 4 model families.
// The 1M window is a gated beta, so a model we do not recognize keeps 200k
// rather than losing the context percentage entirely.
const defaultContextWindow int64 = 200000

var contextWindows = []struct {
	prefix string
	tokens int64
}{
	{"claude-opus", 200000},
	{"claude-sonnet", 200000},
	{"claude-haiku", 200000},
	{"claude-3", 200000},
}

func contextWindow(modelName string) int64 {
	name := strings.ToLower(modelName)
	for _, w := range contextWindows {
		if strings.HasPrefix(name, w.prefix) {
			return w.tokens
		}
	}
	return defaultContextWindow
}

func contextPct(used, window int64) int {
	if window <= 0 {
		return 0
	}
	return int((used*100 + window/2) / window)
}
