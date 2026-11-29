#!/usr/bin/env bash
# End-to-end click and tap check for R17 against a live Rex server.
#
# Creates its own scratch session (spike-agentpane-click) with three idle agent
# windows, opens the pane from window click-a, injects SGR mouse bytes, and
# prints a PASS/FAIL table. One click selects and expands; two clicks on the
# same card within 400 ms jump. The scratch session is always killed on exit;
# no other session is read or written.
#
# Each jump row also captures `rex events --all --json` and requires either a
# performed session.select sent to an app client or the no-window fallback
# notice. The event carries the action but not the window id, so the exact
# window target is proven by the unit tests; the final screen move is verified
# by the user on a real double click or tap.
#
# Requirements: bash, rex, opencode or pi, a running Rex server.
# Run: scripts/live-click.sh
# Exit: 0 when every scenario passes, 1 when any fails, 2 when setup fails.

set -uo pipefail

HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
ROOT=$(cd "$HERE/.." && pwd)
BIN="$ROOT/bin/agent-status"
SPIKE="spike-agentpane-click"
AGENT_NAME="${CLICK_AGENT:-opencode}"

TMP=$(mktemp -d "${TMPDIR:-/tmp}/live-click.XXXXXX") || exit 2
RESULTS=()
FAILS=0
S=""
PANE=""
MODES_BLOCK=""
EVENTS="$TMP/events.jsonl"
EVENT_PID=""

note() { printf '%s\n' "$*" >&2; }
die() { printf 'live-click: %s\n' "$*" >&2; exit 2; }

record() { # scenario, expected, actual, result
	RESULTS+=("$1|$2|$3|$4")
	case "$4" in
	FAIL) FAILS=$((FAILS + 1)) ;;
	esac
}

# shellcheck disable=SC2329 # invoked through the exit trap
cleanup() {
	events_stop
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

# json_string reads the first string value for a top-level key.
json_string() {
	local key=$1
	sed -n "s/^[[:space:]]*\"${key}\": \"\\([^\"]*\\)\".*/\\1/p" | head -n 1
}

# session_by_label finds a session id without touching sessions by id.
session_by_label() {
	"$REX" ls --json | awk -v want="$1" '
		/^[[:space:]]*"session_id":/ { id=$2; gsub(/[",]/, "", id) }
		/^[[:space:]]*"label":/      { lbl=$2; gsub(/[",]/, "", lbl) }
		/^[[:space:]]*"label":/ && lbl == want { print id; exit }'
}

# window_field prints the window id or focused block id for a window label.
window_field() {
	"$REX" window ls -s "$S" --json | awk -v want="$1" -v field="$2" '
		/^[[:space:]]*"window_id":/         { wid=$2; gsub(/[",]/, "", wid) }
		/^[[:space:]]*"label":/             { lbl=$2; gsub(/[",]/, "", lbl) }
		/^[[:space:]]*"focused_block_id":/  { blk=$2; gsub(/[",]/, "", blk)
			if (lbl == want) { print (field == "wid" ? wid : blk); exit } }'
}

# block_by_label finds a block id from its label.
block_by_label() {
	"$REX" block ls -s "$S" --json | awk -v want="$1" '
		/^[[:space:]]*"block_id":/  { blk=$2; gsub(/[",]/, "", blk) }
		/^[[:space:]]*"label":/     { lbl=$2; gsub(/[",]/, "", lbl) }
		/^[[:space:]]*"window_id":/ { if (lbl == want) { print blk; exit } }'
}

active_label() {
	local out
	for _ in $(seq 1 10); do
		out=$("$REX" window ls -s "$S" 2>/dev/null | awk '$NF == "*" { print $2; exit }')
		if [[ -n "$out" ]]; then
			printf '%s' "$out"
			return 0
		fi
		sleep 0.1
	done
}

capture() {
	"$REX" block capture -s "$S" -b "$PANE" --trim >"$TMP/cap.txt" 2>"$TMP/cap.err"
}

row_of() { awk -v want="$1" 'index($0, want) { print NR; exit }' "$TMP/cap.txt"; }
col_of() { awk -v want="$1" 'index($0, want) { print index($0, want); exit }' "$TMP/cap.txt"; }

sgr() { printf '\033[<%s;%s;%s%s' "$1" "$2" "$3" "$4"; }
send_bytes() { "$REX" block send -s "$S" -b "$PANE" "$1" >/dev/null 2>&1; }
press() { send_bytes "$(sgr 0 "$1" "$2" M)"; }
release() { send_bytes "$(sgr 0 "$1" "$2" m)"; }
click() { send_bytes "$(sgr 0 "$1" "$2" M)$(sgr 0 "$1" "$2" m)"; }
# double_click sends both clicks in one burst so the gap stays well inside 400 ms.
double_click() { send_bytes "$(sgr 0 "$1" "$2" M)$(sgr 0 "$1" "$2" m)$(sgr 0 "$1" "$2" M)$(sgr 0 "$1" "$2" m)"; }
drag() { send_bytes "$(sgr 0 "$1" "$2" M)$(sgr 32 "$1" "$2" M)$(sgr 0 "$1" "$2" m)"; }
wheel() { send_bytes "$(sgr "$1" "$2" "$3" M)"; }

events_start() {
	: >"$EVENTS"
	"$REX" events --all --json >"$EVENTS" 2>/dev/null &
	EVENT_PID=$!
	sleep 0.5
}

events_stop() {
	if [[ -n "$EVENT_PID" ]]; then
		kill "$EVENT_PID" >/dev/null 2>&1 || true
		wait "$EVENT_PID" 2>/dev/null || true
		EVENT_PID=""
	fi
}

events_mark() { wc -l <"$EVENTS" | tr -d ' '; }

# gui_action reports how the app was moved since mark: a session.select the
# app performed, or the fallback notice. Empty means the click left the app.
gui_action() { # mark
	local mark=$1
	if tail -n +"$((mark + 1))" "$EVENTS" 2>/dev/null |
		grep '"type":"client_performed"' |
		grep '"action":"session.select"' |
		grep '"outcome":"performed"' >/dev/null; then
		printf 'session.select performed'
		return 0
	fi
if capture && grep -qF 'no Rex window found' "$TMP/cap.txt" && ! grep -qF 'no Rex window found' "$TMP/before.txt" 2>/dev/null; then
		printf 'no-window notice'
		return 0
	fi
	return 1
}

focus_block() { "$REX" focus -s "$S" "$1" >/dev/null 2>&1; }
focused_block() { window_field "$1" block; }

# top_list scrolls the pane back to its first row. A selected card's detail
# grows and can push earlier cards out of the viewport.
top_list() { "$REX" block send-key -s "$S" -b "$PANE" home >/dev/null 2>&1; sleep 0.2; }

wait_active() {
	local want=$1
	for _ in $(seq 1 30); do
		if [[ "$(active_label)" == "$want" ]]; then
			return 0
		fi
		sleep 0.1
	done
	return 1
}

modes_json() {
	"$REX" block call -s "$S" -b "$1" modes >"$TMP/modes.json" 2>/dev/null
}

mode_is() { # name, true|false
	tr -d '[:space:]' <"$TMP/modes.json" | grep -Eq "\"name\":\"$1\"[^}]*\"set\":$2"
}

# settle waits for two captures to agree. A jump selects a card, and its detail
# finishes loading a moment later, which reflows every row below it.
settle() {
	local i prev="" now
	for i in $(seq 1 25); do
		capture
		now=$(cat "$TMP/cap.txt")
		if [[ -n "$prev" && "$now" == "$prev" ]]; then
			return 0
		fi
		prev=$now
		sleep 0.2
	done
}

# cell_of prints the column and row of a card label in a settled capture.
cell_of() { # label
	settle
	printf '%s %s' "$(col_of "$1")" "$(row_of "$1")"
}

# chrome_rows finds the heading, rule, empty and footer rows of a settled frame.
chrome_rows() {
	settle
	HEADER_ROW=$(awk 'index($0, "STATE") || index($0, "NEED YOU") || index($0, "WORKING") || index($0, "DONE / IDLE") { print NR; exit }' "$TMP/cap.txt")
	RULE_ROW=$(awk 'index($0, "───") { print NR; exit }' "$TMP/cap.txt")
	EMPTY_ROW=$(awk '/^[[:space:]]*$/ { print NR; exit }' "$TMP/cap.txt")
	FOOTER_ROW=$(awk 'index($0, "quit") { print NR; exit }' "$TMP/cap.txt")
	WIDTH=$(awk 'NR == 1 { print length($0); exit }' "$TMP/cap.txt")
}

# single_click checks the jump gesture on one card: two clicks in one burst,
# with another window active before them.
single_click() { # label, base block
	local label=$1 base=$2 x y before after changed mark gui
	focus_block "$base"
	sleep 0.3
	top_list
	read -r x y <<<"$(cell_of "$label")"
	capture
	cp "$TMP/cap.txt" "$TMP/before.txt"
	mark=$(events_mark)
	double_click "$x" "$y"
	sleep 0.5
	capture
	after=$(active_label)
	gui=$(gui_action "$mark") || gui=""
	if [[ "$after" == "$label" && -n "$gui" ]]; then
		record "double click on $label" "focus $label on the second click" "active window $after, $gui" PASS
	elif [[ "$after" == "$label" ]]; then
		record "double click on $label" "focus $label on the second click" "active window $after, no gui action or notice" FAIL
	else
		changed="no visible change"
		cmp -s "$TMP/before.txt" "$TMP/cap.txt" || changed="selection moved, no jump"
		record "double click on $label" "focus $label on the second click" "active window $after, $changed" FAIL
	fi
}

# single_select asserts the first click only selects and expands: the active
# window stays put and the capture shows the new selection.
single_select() { # label, base block
	local label=$1 base=$2 x y before_active after mark gui changed
	focus_block "$base"
	sleep 0.3
	top_list
	read -r x y <<<"$(cell_of "$label")"
	capture
	cp "$TMP/cap.txt" "$TMP/before.txt"
	before_active=$(active_label)
	mark=$(events_mark)
	click "$x" "$y"
	sleep 0.5
	capture
	after=$(active_label)
	gui=$(gui_action "$mark") || gui=""
	changed=""
	cmp -s "$TMP/before.txt" "$TMP/cap.txt" || changed="selection moved, card expanded"
	if [[ "$after" == "$before_active" && -z "$gui" && -n "$changed" ]]; then
		record "single click on $label selects" "stay on $before_active, select $label" "active $after, $changed, no jump" PASS
	else
		record "single click on $label selects" "stay on $before_active, select $label" "active $after, gui=${gui:-none}, ${changed:-no change}" FAIL
	fi
}

# negative_click asserts that a click changes neither the active window nor the
# rendered view, used for headings, rules, empty rows and card edges.
negative_click() { # scenario, expected, x, y
	local scenario=$1 expected=$2 x=$3 y=$4 before elsewhere mark gui
	capture
	cp "$TMP/cap.txt" "$TMP/before.txt"
	before=$(active_label)
	mark=$(events_mark)
	click "$x" "$y"
	sleep 0.4
	capture
	elsewhere=$(active_label)
	gui=$(gui_action "$mark") || gui=""
	if [[ "$elsewhere" != "$before" ]]; then
		record "$scenario" "$expected" "jumped to $elsewhere" FAIL
	elif [[ -n "$gui" ]]; then
		record "$scenario" "$expected" "a jump was sent: $gui" FAIL
	elif ! cmp -s "$TMP/before.txt" "$TMP/cap.txt"; then
		record "$scenario" "$expected" "selection moved, no jump" FAIL
	else
		record "$scenario" "$expected" "nothing changed" PASS
	fi
}

note "building $BIN"
if ! (cd "$ROOT" && make build >"$TMP/build.log" 2>&1); then
	cat "$TMP/build.log" >&2
	die "make build failed"
fi

REX=$(find_rex) || die "rex not found; set REX_BIN to the rex binary"
# agent-status runs rex through PATH, so expose the same binary to it.
REX_DIR=$(dirname "$REX")
export PATH="$REX_DIR:$PATH"

AGENT_BIN=$(command -v "$AGENT_NAME" || true)
[[ -n "$AGENT_BIN" ]] || die "agent CLI $AGENT_NAME not found; set CLICK_AGENT=opencode|pi"

stale=$(session_by_label "$SPIKE")
if [[ -n "$stale" ]]; then
	note "killing stale scratch session $stale"
	"$REX" kill "$stale" >/dev/null 2>&1 || true
	sleep 0.5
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

for name in click-a click-b click-c; do
	note "creating window $name running $AGENT_NAME"
	if ! "$REX" window new -s "$S" "$name" --focus=false -- "$AGENT_BIN" >"$TMP/win-$name.out" 2>"$TMP/win-$name.err"; then
		cat "$TMP/win-$name.err" >&2
		die "window new $name failed"
	fi
done
"$REX" block close -s "$S" "$INITIAL" >/dev/null 2>&1 || true

BLOCK_A=$(window_field click-a block)
BLOCK_B=$(window_field click-b block)
BLOCK_C=$(window_field click-c block)
[[ -n "$BLOCK_A" && -n "$BLOCK_B" && -n "$BLOCK_C" ]] || die "could not resolve the three window blocks"

note "opening agent-status beside click-a"
if ! env -u DEVKIT_DEPTH REX_BLOCK="$BLOCK_A" "$BIN" open --pane >"$TMP/open.out" 2>"$TMP/open.err"; then
	cat "$TMP/open.err" >&2
	die "agent-status open failed"
fi

for _ in $(seq 1 50); do
	PANE=$(block_by_label agent-status)
	[[ -n "$PANE" ]] && break
	sleep 0.2
done
[[ -n "$PANE" ]] || die "the agent-status pane did not appear"

note "waiting for the three agent cards"
ready=0
for _ in $(seq 1 80); do
	if capture && [[ -n "$(row_of click-a)" && -n "$(row_of click-b)" && -n "$(row_of click-c)" ]]; then
		ready=1
		break
	fi
	sleep 0.25
done
[[ "$ready" == 1 ]] || {
	cat "$TMP/cap.txt" >&2
	die "agent cards did not appear in the pane"
}

capture
note ""
note "pane $PANE is $(awk 'NR == 1 { print length($0); exit }' "$TMP/cap.txt") columns"
note "cards: click-a row $(row_of click-a) col $(col_of click-a), click-b row $(row_of click-b) col $(col_of click-b), click-c row $(row_of click-c) col $(col_of click-c)"
note ""

if modes_json "$PANE" && mode_is mouse_event_button true && mode_is mouse_format_sgr true; then
	record "mouse reporting while running" "SGR cell motion on" "1002 and 1006 set" PASS
else
	record "mouse reporting while running" "SGR cell motion on" "flags missing" FAIL
fi

note "watching server events for the GUI action"
events_start

# Double click on each card, with a different window active each time.
single_click click-b "$BLOCK_A"

# Keyboard control: the jump path itself still works end to end.
"$REX" block send-key -s "$S" -b "$PANE" enter >/dev/null 2>&1
if wait_active click-b && [[ "$(focused_block click-b)" == "$BLOCK_B" ]]; then
	record "enter on the selected card" "focus click-b" "active click-b, focused its block" PASS
else
	record "enter on the selected card" "focus click-b" "active $(active_label), focused $(focused_block "$(active_label)")" FAIL
fi

single_click click-c "$BLOCK_A"

# One click must only select and expand, leaving the active window alone.
single_select click-b "$BLOCK_C"

# Double click: two complete clicks in one burst.
focus_block "$BLOCK_B"
sleep 0.3
top_list
read -r cx cy <<<"$(cell_of click-c)"
double_click "$cx" "$cy"
if wait_active click-c && [[ "$(focused_block click-c)" == "$BLOCK_C" ]]; then
	record "double click on a card" "focus click-c on the second click" "active click-c, focused its block" PASS
else
	record "double click on a card" "focus click-c on the second click" "active $(active_label), focused $(focused_block "$(active_label)")" FAIL
fi

# Rex eats the press that focuses an unfocused pane, so a release with no press
# before it is the first click of the pair; a normal click within 400 ms jumps.
focus_block "$BLOCK_A"
sleep 0.3
top_list
read -r bx by <<<"$(cell_of click-b)"
cp "$TMP/cap.txt" "$TMP/before.txt"
mark=$(events_mark)
release "$bx" "$by"
click "$bx" "$by"
sleep 0.5
after=$(active_label)
gui=$(gui_action "$mark") || gui=""
if [[ "$after" == click-b && -n "$gui" ]]; then
	record "release-only click on click-b" "focus click-b on the follow-up click" "active click-b, $gui" PASS
else
	record "release-only click on click-b" "focus click-b on the follow-up click" "active $after, gui=${gui:-none}" FAIL
fi

# A press, motion and release is a drag, not a click, and must not jump.
focus_block "$BLOCK_B"
sleep 0.3
top_list
read -r cx cy <<<"$(cell_of click-c)"
cp "$TMP/cap.txt" "$TMP/before.txt"
before_active=$(active_label)
mark=$(events_mark)
drag "$cx" "$cy"
sleep 0.5
capture
elsewhere=$(active_label)
gui=$(gui_action "$mark") || gui=""
if [[ "$elsewhere" == "$before_active" && -z "$gui" ]] && cmp -s "$TMP/before.txt" "$TMP/cap.txt"; then
	record "drag across a card" "never jumps" "nothing changed" PASS
else
	record "drag across a card" "never jumps" "active $elsewhere, gui=${gui:-none}, view changed" FAIL
fi

# Wheel must never jump. The scroll offset row is gone, so a list that fits
# must stay put; an overflowing one must move.
focus_block "$BLOCK_A"
sleep 0.3
top_list
capture
cp "$TMP/cap.txt" "$TMP/before.txt"
before_active=$(active_label)
mark=$(events_mark)
wheel 65 40 8
sleep 0.4
capture
scrolled=0
cmp -s "$TMP/before.txt" "$TMP/cap.txt" || scrolled=1
fits=0
if [[ -n "$(row_of click-a)" && -n "$(row_of click-b)" && -n "$(row_of click-c)" ]]; then
	fits=1
fi
wheel 64 40 8
sleep 0.2
capture
settled=0
cmp -s "$TMP/before.txt" "$TMP/cap.txt" && settled=1
gui=$(gui_action "$mark") || gui=""
if [[ "$(active_label)" != "$before_active" ]]; then
	record "wheel up and down" "never jumps" "jumped to $(active_label)" FAIL
elif [[ -n "$gui" ]]; then
	record "wheel up and down" "never jumps" "a jump was sent: $gui" FAIL
else
	record "wheel up and down" "never jumps" "active window unchanged" PASS
fi
if [[ "$fits" == 1 && "$settled" == 0 ]]; then
	record "wheel scrolls the body" "a fitting list stays put" "a fitting list moved" FAIL
elif [[ "$scrolled" == 1 ]]; then
	record "wheel scrolls the body" "body scrolls" "view moved" PASS
elif [[ "$fits" == 0 ]]; then
	record "wheel scrolls the body" "body scrolls" "body overflows but did not move" FAIL
else
	record "wheel scrolls the body" "a fitting list stays put" "list fits; frame unchanged" PASS
fi

# Chrome and empty rows must do nothing. Rows are re-read here because the
# selected card's detail changes the frame after the jumps above.
top_list
chrome_rows
COL_B=$(col_of click-b)
if [[ -n "$HEADER_ROW" ]]; then
	negative_click "click on the heading" "nothing" "$COL_B" "$HEADER_ROW"
fi
if [[ -n "$RULE_ROW" ]]; then
	negative_click "click on the rule" "nothing" "$COL_B" "$RULE_ROW"
fi
if [[ -n "$FOOTER_ROW" ]]; then
	negative_click "click on the footer" "nothing" "$COL_B" "$FOOTER_ROW"
fi
if [[ -n "$EMPTY_ROW" ]]; then
	negative_click "click on empty space" "nothing" "$COL_B" "$EMPTY_ROW"
fi

# Card edges: x=1 and x=width are outside the content, so R17 expects nothing.
focus_block "$BLOCK_A"
sleep 0.2
top_list
capture
WIDTH=$(awk 'NR == 1 { print length($0); exit }' "$TMP/cap.txt")
ROW_C=$(row_of click-c)
ROW_A=$(row_of click-a)
negative_click "click on the left card edge" "nothing" 1 "$ROW_C"
negative_click "click on the right card edge" "nothing" "$WIDTH" "$ROW_A"

# The pane lives in click-a's window; jump to click-a last so the window layout
# shift cannot move the cards under the later coordinates.
single_click click-a "$BLOCK_B"

events_stop

# Mouse reporting must be released when the pane quits. q closes the block, so
# a shell-backed pane keeps the terminal alive for the off reading.
"$REX" block send -s "$S" -b "$PANE" q >/dev/null 2>&1
sleep 0.8

note "checking mouse mode release in a shell-backed pane"
MODES_BLOCK=$("$REX" split -s "$S" -b "$BLOCK_A" --split=right --ratio 30 --focus=false \
	--label click-modes --shell=none -- /bin/sh -c "$BIN; sleep 120" 2>/dev/null)
if [[ "$MODES_BLOCK" == block:* ]]; then
	modes_ready=0
	for _ in $(seq 1 40); do
		if "$REX" block capture -s "$S" -b "$MODES_BLOCK" 2>/dev/null | grep -q "agents"; then
			modes_ready=1
			break
		fi
		sleep 0.25
	done
	modes_on=0
	if [[ "$modes_ready" == 1 ]] && modes_json "$MODES_BLOCK" &&
		mode_is mouse_event_button true && mode_is mouse_format_sgr true; then
		modes_on=1
	fi
	"$REX" block send -s "$S" -b "$MODES_BLOCK" q >/dev/null 2>&1
	modes_off=0
	for _ in $(seq 1 40); do
		if modes_json "$MODES_BLOCK" &&
			mode_is mouse_event_button false && mode_is mouse_format_sgr false; then
			modes_off=1
			break
		fi
		sleep 0.1
	done
	if [[ "$modes_on" == 1 && "$modes_off" == 1 ]]; then
		record "mouse reporting released after q" "SGR mouse off" "1002 and 1006 clear" PASS
	else
		record "mouse reporting released after q" "SGR mouse off" "on=$modes_on off=$modes_off" FAIL
	fi
	"$REX" block close -s "$S" "$MODES_BLOCK" >/dev/null 2>&1 || true
else
	record "mouse reporting released after q" "SGR mouse off" "shell-backed pane did not start" FAIL
fi

note ""
printf '%-34s  %-38s  %-46s  %s\n' "SCENARIO" "EXPECTED (R17)" "ACTUAL TODAY" "RESULT"
printf '%-34s  %-38s  %-46s  %s\n' "----------------------------------" "--------------------------------------" "----------------------------------------------" "------"
for row in "${RESULTS[@]}"; do
	IFS='|' read -r scenario expected actual result <<<"$row"
	printf '%-34s  %-38s  %-46s  %s\n' "$scenario" "$expected" "$actual" "$result"
done
note ""
note "bytes: left press \\x1b[<0;x;yM, left release \\x1b[<0;x;ym, wheel up \\x1b[<64;x;yM, wheel down \\x1b[<65;x;yM"
note "scratch session $SPIKE will be killed on exit"

if ((FAILS > 0)); then
	note "$FAILS scenario(s) failed R17"
	exit 1
fi
note "all scenarios passed"
exit 0
