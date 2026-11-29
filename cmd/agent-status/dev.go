package main

// devEnv turns on diagnostics without a flag; the value must be 1 or true.
const devEnv = "AGENT_STATUS_DEV"

// resolveDev picks the pane's mode once: the flag wins over the environment.
func resolveDev(flagValue bool, getenv func(string) string) bool {
	if flagValue {
		return true
	}
	v := getenv(devEnv)
	return v == "1" || v == "true"
}

// extractDev pulls --dev out of any command's arguments, like --log-level, so
// the mode is resolved in one place before dispatch.
func extractDev(args []string) (rest []string, dev bool) {
	rest = make([]string, 0, len(args))
	for _, arg := range args {
		if arg == "--dev" {
			dev = true
			continue
		}
		rest = append(rest, arg)
	}
	return rest, dev
}
