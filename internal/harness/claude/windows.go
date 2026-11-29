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
	// The 5.x family ships a 1M window; the 3 and 4 families stay at 200k.
	{"claude-fable-5", 1000000},
	{"claude-opus-5", 1000000},
	{"claude-sonnet-5", 1000000},
	{"claude-haiku-5", 1000000},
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
	pct := int((used*100 + window/2) / window)
	if pct > 100 {
		return 100
	}
	return pct
}
