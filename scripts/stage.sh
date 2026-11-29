#!/usr/bin/env bash
# Run one check stage beside the others: its output goes to a log, the console
# gets one timed line, and a failure cancels the still-running stages so a
# broken format check does not make you wait for the whole test suite.
#
# Usage: scripts/stage.sh <name> <command> [args...]
# Environment: STAGE_LOG_DIR (default bin/logs).
# Exit: the command's status, or 1 when another stage cancelled this one.

set -uo pipefail

name=$1
shift
logdir=${STAGE_LOG_DIR:-bin/logs}
mkdir -p "$logdir"
log="$logdir/$name.log"
status_file="$logdir/$name.status"
abort="$logdir/abort"
rm -f "$status_file"
start=$(date +%s)

# A separate process group lets the abort path kill the stage and its children.
set -m
bash -c 'log=$1; status=$2; shift 2; "$@" >"$log" 2>&1; echo $? >"$status"' \
	_ "$log" "$status_file" "$@" &
main=$!
set +m

# Seconds are coarse on macOS sh; say "<1s" instead of a bare 0s.
elapsed() {
	local s=$(($(date +%s) - start))
	if [[ $s -eq 0 ]]; then printf '<1s'; else printf '%ss' "$s"; fi
}

while [[ ! -e "$status_file" ]]; do
	if [[ -e "$abort" ]]; then
		kill -TERM -"$main" 2>/dev/null
		wait "$main" 2>/dev/null
		printf 'cancel  %-12s %5s  (%s failed first)\n' "$name" "$(elapsed)" "$(cat "$abort")"
		exit 1
	fi
	sleep 0.1
done
wait "$main" 2>/dev/null

status=$(cat "$status_file")
if [[ $status -ne 0 ]]; then
	# First failure wins, so the other stages can stop early.
	[[ -e "$abort" ]] || printf '%s\n' "$name" >"$abort"
	printf 'FAIL    %-12s %5s  (log: %s)\n' "$name" "$(elapsed)" "$log"
	cat "$log"
	exit "$status"
fi
printf 'ok      %-12s %5s\n' "$name" "$(elapsed)"
rm -f "$log"
