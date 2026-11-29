#!/usr/bin/env bash
# End-to-end resize check for R16 against a live Rex server.
#
# Creates its own scratch session (spike-agentpane-polish2) with two idle agents
# (opencode and pi), opens the pane, then drives a rapid sequence of terminal
# sizes and checks every capture: exact line count, exact cell width, one header,
# the bottom border on the last row. Also exercises open, close and toggle.
# The scratch session is always killed on exit; no other session is touched.
#
# Requirements: bash, rex, opencode, pi, a running Rex server.
# Run: scripts/live-resize.sh
# Exit: 0 when every step passes, 1 when any check fails, 2 when setup fails.

set -uo pipefail

HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
ROOT=$(cd "$HERE/.." && pwd)
BIN="$ROOT/bin/agent-status"
SPIKE="spike-agentpane-polish2"

TMP=$(mktemp -d "${TMPDIR:-/tmp}/live-resize.XXXXXX") || exit 2
CAPS="${CAPTURE_DIR:-$TMP/captures}"
mkdir -p "$CAPS" || exit 2
RESULTS=()
FAILS=0
S=""
PANE=""

note() { printf '%s\n' "$*" >&2; }
die() { printf 'live-resize: %s\n' "$*" >&2; exit 2; }

record() { # scenario, expected, actual, result
	RESULTS+=("$1|$2|$3|$4")
	case "$4" in
	FAIL) FAILS=$((FAILS + 1)) ;;
	esac
}

# shellcheck disable=SC2329 # invoked through the exit trap
cleanup() {
	if [[ -n "$S" && -n "${REX:-}" ]]; then
		"$REX" kill "$S" >/dev/null 2>&1 || true
	fi
	rm -rf "$TMP"
}
trap cleanup EXIT INT TERM

find_rex() {
	if [[ -n "${REX_BIN:-}" ]]; then
		printf '%s\n' "$REX_BIN"
		return 0
	fi
	if command -v rex >/dev/null 2>&1; then
		command -v rex
		return 0
	fi
	local candidate
	for candidate in \
		"/Applications/Rex Beta.app/Contents/Helpers/Rex Server.rex/Contents/MacOS/rex" \
		"/Applications/Rex.app/Contents/Helpers/Rex Server.rex/Contents/MacOS/rex"; do
		if [[ -x "$candidate" ]]; then
			printf '%s\n' "$candidate"
			return 0
		fi
	done
	return 1
}

json_string() {
	local key=$1
	sed -n "s/^[[:space:]]*\"${key}\": \"\\([^\"]*\\)\".*/\\1/p" | head -n 1
}

session_by_label() {
	"$REX" ls --json | awk -v want="$1" '
		/^[[:space:]]*"session_id":/ { id=$2; gsub(/[",]/, "", id) }
		/^[[:space:]]*"label":/      { lbl=$2; gsub(/[",]/, "", lbl) }
		/^[[:space:]]*"label":/ && lbl == want { print id; exit }'
}

window_field() {
	"$REX" window ls -s "$S" --json | awk -v want="$1" -v field="$2" '
		/^[[:space:]]*"window_id":/         { wid=$2; gsub(/[",]/, "", wid) }
		/^[[:space:]]*"label":/             { lbl=$2; gsub(/[",]/, "", lbl) }
		/^[[:space:]]*"focused_block_id":/  { blk=$2; gsub(/[",]/, "", blk)
			if (lbl == want) { print (field == "wid" ? wid : blk); exit } }'
}

block_by_label() {
	"$REX" block ls -s "$S" --json | awk -v want="$1" '
		/^[[:space:]]*"block_id":/  { blk=$2; gsub(/[",]/, "", blk) }
		/^[[:space:]]*"label":/     { lbl=$2; gsub(/[",]/, "", lbl) }
		/^[[:space:]]*"window_id":/ { if (lbl == want) { print blk; exit } }'
}

# cells prints the cell width of every line; sed runs in a UTF-8 locale so one
# multibyte character becomes one x before awk counts bytes.
cells() {
	LC_ALL=en_US.UTF-8 sed 's/./x/g' "$1" | awk '{ print length($0) }'
}

pane_size() {
	"$REX" block call -s "$S" -b "$PANE" size 2>/dev/null |
		sed -n 's/.*"columns":\([0-9]*\),"rows":\([0-9]*\).*/\1 \2/p'
}

wait_size() { # columns rows
	local want="$1 $2"
	for _ in $(seq 1 40); do
		if [[ "$(pane_size)" == "$want" ]]; then
			return 0
		fi
		sleep 0.05
	done
	return 1
}

check_capture() { # name columns rows
	local name=$1 columns=$2 rows=$3
	local cap="$CAPS/$name.txt" lines widths headers bottom
	"$REX" block capture -s "$S" -b "$PANE" --trim >"$cap" 2>/dev/null
	lines=$(awk 'END { print NR }' "$cap")
	widths=$(cells "$cap" | sort -u | tr '\n' ' ')
	headers=$(grep -c '╭─ agent-status' "$cap")
	bottom=$(tail -n 1 "$cap")
	if [[ "$lines" == "$rows" ]]; then
		record "$name line count" "$rows rows" "$lines rows" PASS
	else
		record "$name line count" "$rows rows" "$lines rows" FAIL
	fi
	if [[ "$widths" == "$columns " ]]; then
		record "$name cell width" "$columns cells" "$widths" PASS
	else
		record "$name cell width" "$columns cells" "$widths" FAIL
	fi
	if [[ "$headers" == "1" ]]; then
		record "$name single header" "1 header" "$headers header" PASS
	else
		record "$name single header" "1 header" "$headers headers" FAIL
	fi
	if [[ "$bottom" == *"╰"* && "$bottom" == *"╯"* ]]; then
		record "$name bottom border" "on the last row" "on row $lines" PASS
	else
		record "$name bottom border" "on the last row" "missing" FAIL
	fi
}

note "building $BIN"
if ! (cd "$ROOT" && make build >"$TMP/build.log" 2>&1); then
	cat "$TMP/build.log" >&2
	die "make build failed"
fi

REX=$(find_rex) || die "rex not found; set REX_BIN to the rex binary"
REX_DIR=$(dirname "$REX")
export PATH="$REX_DIR:$PATH"

for agent in opencode pi; do
	command -v "$agent" >/dev/null 2>&1 || die "agent CLI $agent not found"
done

stale=$(session_by_label "$SPIKE")
if [[ -n "$stale" ]]; then
	note "killing stale scratch session $stale"
	"$REX" kill "$stale" >/dev/null 2>&1 || true
fi

note "creating scratch session $SPIKE"
if ! OUT=$("$REX" session new "$SPIKE" --json 2>"$TMP/new.err"); then
	cat "$TMP/new.err" >&2
	die "session new failed"
fi
S=$(printf '%s\n' "$OUT" | json_string session_id)
[[ "$S" == session:* ]] || die "could not parse the scratch session id"

INITIAL=$(block_by_label shell)
[[ -n "$INITIAL" ]] || die "scratch session has no initial block"

for pair in resize-a:opencode resize-b:pi; do
	name=${pair%%:*}
	agent=${pair#*:}
	note "creating window $name running $agent"
	if ! "$REX" window new -s "$S" "$name" --focus=false -- "$(command -v "$agent")" >"$TMP/win-$name.out" 2>"$TMP/win-$name.err"; then
		cat "$TMP/win-$name.err" >&2
		die "window new $name failed"
	fi
done
"$REX" block close -s "$S" "$INITIAL" >/dev/null 2>&1 || true

BLOCK_A=$(window_field resize-a block)
[[ -n "$BLOCK_A" ]] || die "could not resolve the resize-a block"

note "opening agent-status beside resize-a"
if ! env -u DEVKIT_DEPTH REX_BLOCK="$BLOCK_A" "$BIN" open --pane >"$TMP/open.out" 2>"$TMP/open.err"; then
	cat "$TMP/open.err" >&2
	die "agent-status open failed"
fi

for _ in $(seq 1 50); do
	PANE=$(block_by_label agent-status)
	[[ -n "$PANE" ]] && break
done
[[ -n "$PANE" ]] || die "the agent-status pane did not appear"

note "waiting for both agent cards"
ready=0
for _ in $(seq 1 80); do
	if "$REX" block capture -s "$S" -b "$PANE" --trim 2>/dev/null >"$TMP/ready.txt" &&
		grep -q resize-a "$TMP/ready.txt" && grep -q resize-b "$TMP/ready.txt"; then
		ready=1
		break
	fi
done
[[ "$ready" == 1 ]] || die "agent cards did not appear in the pane"

# Rapid sequence: back-to-back resize calls, each settled by polling the
# terminal size, then one capture and the four frame checks.
for size in 34x34 80x24 120x40 48x36 110x64 34x12; do
	columns=${size%x*}
	rows=${size#*x}
	note "resizing to $size"
	if ! "$REX" block call -s "$S" -b "$PANE" resize "{\"columns\":$columns,\"rows\":$rows}" >/dev/null 2>&1; then
		die "resize to $size was refused"
	fi
	if ! wait_size "$columns" "$rows"; then
		record "$size applied" "$columns x $rows" "terminal reports $(pane_size)" FAIL
		continue
	fi
	check_capture "$size" "$columns" "$rows"
done

# Placement commands from the README, on this same scratch pane.
note "checking close"
if REX_BLOCK="$BLOCK_A" "$BIN" close >"$TMP/close.out" 2>"$TMP/close.err"; then
	gone=0
	for _ in $(seq 1 30); do
		if [[ -z "$(block_by_label agent-status)" ]]; then
			gone=1
			break
		fi
	done
	if [[ "$gone" == 1 ]]; then
		record "agent-status close" "pane gone" "pane gone" PASS
	else
		record "agent-status close" "pane gone" "pane still listed" FAIL
	fi
else
	cat "$TMP/close.err" >&2
	record "agent-status close" "exit 0" "failed" FAIL
fi

note "checking toggle twice"
if REX_BLOCK="$BLOCK_A" "$BIN" toggle --pane >"$TMP/toggle1.out" 2>"$TMP/toggle1.err"; then
	PANE=$(block_by_label agent-status)
	if [[ -n "$PANE" ]]; then
		record "agent-status toggle (closed)" "pane opens" "pane $PANE" PASS
	else
		record "agent-status toggle (closed)" "pane opens" "no pane" FAIL
	fi
else
	cat "$TMP/toggle1.err" >&2
	record "agent-status toggle (closed)" "pane opens" "failed" FAIL
fi
if REX_BLOCK="$BLOCK_A" "$BIN" toggle --pane >"$TMP/toggle2.out" 2>"$TMP/toggle2.err"; then
	gone=0
	for _ in $(seq 1 30); do
		if [[ -z "$(block_by_label agent-status)" ]]; then
			gone=1
			break
		fi
	done
	if [[ "$gone" == 1 ]]; then
		record "agent-status toggle (open)" "pane closes" "pane gone" PASS
	else
		record "agent-status toggle (open)" "pane closes" "pane still listed" FAIL
	fi
else
	cat "$TMP/toggle2.err" >&2
	record "agent-status toggle (open)" "pane closes" "failed" FAIL
fi

note ""
printf '%-30s  %-22s  %-30s  %s\n' "SCENARIO" "EXPECTED (R16)" "ACTUAL" "RESULT"
printf '%-30s  %-22s  %-30s  %s\n' "------------------------------" "----------------------" "------------------------------" "------"
for row in "${RESULTS[@]}"; do
	IFS='|' read -r scenario expected actual result <<<"$row"
	printf '%-30s  %-22s  %-30s  %s\n' "$scenario" "$expected" "$actual" "$result"
done
note ""
note "captures: $CAPS"
note "scratch session $SPIKE will be killed on exit"

if ((FAILS > 0)); then
	note "$FAILS check(s) failed R16"
	exit 1
fi
note "all resize checks passed"
exit 0
