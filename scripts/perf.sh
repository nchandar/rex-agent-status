#!/usr/bin/env bash
# Reproduces the numbers in docs/perf.md. Read-only apart from its own scratch
# files in /tmp and one scratch Rex session (spike-agentpane-perf-*), which is
# always killed on exit.
#
# usage: scripts/perf.sh [bench|soak|live|startup|all]   (default: bench)
#   bench    Go benchmarks for ui, app, rex and harness (about 5 minutes)
#   soak     real Bubble Tea loop over a fake source; goroutines and heap
#   live     idle and churn CPU/RSS of the real pane in a scratch Rex session
#   startup  binary size, exec time, first frame and shutdown time
# env: PERF_DURATION (live seconds per scenario, default 300), PERF_OUT (results dir)
# Exit: 0 ok, 2 setup failed.

set -uo pipefail

HERE=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
ROOT=$(cd "$HERE/.." && pwd)
BIN="$ROOT/bin/agent-status"
DURATION=${PERF_DURATION:-300}
OUT=${PERF_OUT:-$(mktemp -d "${TMPDIR:-/tmp}/agent-status-perf.XXXXXX")}
mkdir -p "$OUT" || exit 2
S=""
REX=""
BG=()

note() { printf '%s\n' "$*" >&2; }
die() { printf 'perf: %s\n' "$*" >&2; exit 2; }

# shellcheck disable=SC2329 # invoked through the exit trap
cleanup() {
	local p
	for p in "${BG[@]:-}"; do [[ -n "$p" ]] && kill "$p" >/dev/null 2>&1; done
	if [[ -n "$S" && -n "$REX" ]]; then "$REX" kill "$S" >/dev/null 2>&1 || true; fi
}
trap cleanup EXIT INT TERM

build() { (cd "$ROOT" && make build >"$OUT/build.log" 2>&1) || { cat "$OUT/build.log" >&2; die "make build failed"; }; }

# ms prints the wall milliseconds a command took.
ms() {
	local a b
	a=$(perl -MTime::HiRes=time -e 'printf "%.0f", time()*1000')
	"$@" >/dev/null 2>&1
	b=$(perl -MTime::HiRes=time -e 'printf "%.0f", time()*1000')
	echo $((b - a))
}
now_ms() { perl -MTime::HiRes=time -e 'printf "%.0f", time()*1000'; }

bench() {
	cd "$ROOT" || exit 2
	note "bench: ui (render matrix is large; -benchtime 5x)"
	go test ./internal/ui -run '^$' -bench 'Render$' -benchtime 5x -benchmem | tee "$OUT/bench-ui-matrix.txt"
	go test ./internal/ui -run '^$' -bench 'RenderTypical|ViewOnly|WheelEvent|Tick|SetAgentsUnchanged' -benchtime 300x -benchmem | tee "$OUT/bench-ui.txt"
	note "bench: app"
	go test ./internal/app -run '^$' -bench . -benchtime 300x -benchmem | tee "$OUT/bench-app.txt"
	note "bench: rex (the 30 ms snapshot cases take about a minute)"
	go test ./internal/rex -run '^$' -bench . -benchtime 3x -benchmem | tee "$OUT/bench-rex.txt"
	note "bench: harness (50 MB, 500 files, 2000 rollouts, 60000 messages under /tmp)"
	go test ./internal/harness -run '^$' -bench . -benchtime 200x -benchmem | tee "$OUT/bench-harness.txt"
	note "profile: render"
	go test ./internal/ui -run '^$' -bench 'RenderTypical/80x24' -benchtime 2000x -cpuprofile "$OUT/ui.cpu" -memprofile "$OUT/ui.mem" -o "$OUT/ui.test" >/dev/null
	go tool pprof -top -cum -nodecount 25 "$OUT/ui.test" "$OUT/ui.cpu" 2>/dev/null | tee "$OUT/pprof-ui-cpu.txt" | head -40
	go tool pprof -sample_index=alloc_space -top -nodecount 15 "$OUT/ui.test" "$OUT/ui.mem" 2>/dev/null | tee "$OUT/pprof-ui-mem.txt" | head -25
}

soak() {
	cd "$ROOT" || exit 2
	note "soak: 1 Hz flips for ${DURATION}s, then 20x accelerated for 60s"
	PERF_SOAK_SECONDS="$DURATION" PERF_FLIP_MS=1000 PERF_SAMPLE_SECONDS=15 go test ./internal/app -run TestPerfSoak -v -count=1 | tee "$OUT/soak-1hz.txt"
	PERF_SOAK_SECONDS=60 PERF_FLIP_MS=50 PERF_SAMPLE_SECONDS=5 go test ./internal/app -run TestPerfSoak -v -count=1 | tee "$OUT/soak-20x.txt"
}

find_rex() {
	if [[ -n "${REX_BIN:-}" ]]; then REX=$REX_BIN; return; fi
	REX=$(command -v rex) || die "rex not found; set REX_BIN"
}

json_string() { sed -n "s/^[[:space:]]*\"${1}\": \"\\([^\"]*\\)\".*/\\1/p" | head -n 1; }

block_by_label() {
	"$REX" block ls -s "$S" --json | awk -v want="$1" '
		/^[[:space:]]*"block_id":/  { blk=$2; gsub(/[",]/, "", blk) }
		/^[[:space:]]*"label":/     { lbl=$2; gsub(/[",]/, "", lbl) }
		/^[[:space:]]*"window_id":/ { if (lbl == want) { print blk; exit } }'
}

window_block() {
	"$REX" window ls -s "$S" --json | awk -v want="$1" '
		/^[[:space:]]*"label":/            { lbl=$2; gsub(/[",]/, "", lbl) }
		/^[[:space:]]*"focused_block_id":/ { blk=$2; gsub(/[",]/, "", blk); if (lbl == want) { print blk; exit } }'
}

new_session() { # label
	local stale
	stale=$("$REX" ls --json | awk -v want="$1" '
		/^[[:space:]]*"session_id":/ { id=$2; gsub(/[",]/, "", id) }
		/^[[:space:]]*"label":/      { l=$2; gsub(/[",]/, "", l); if (l == want) { print id; exit } }')
	[[ -n "$stale" ]] && "$REX" kill "$stale" >/dev/null 2>&1
	S=$("$REX" session new "$1" --json 2>/dev/null | json_string session_id)
	[[ "$S" == session:* ]] || die "could not create scratch session $1"
}

# flipper runs in its own window and emits OSC 7501 once per second.
flipper() { # app
	"$REX" window new -s "$S" "flip-$1" --focus=false -- bash -c '
		i=0; st=(working idle done working blocked idle)
		while :; do printf "\033]7501;state=%s:app=%s\033\\" "${st[$((i%6))]}" "'"$1"'"; i=$((i+1)); sleep 1; done' >/dev/null 2>&1
}

# cpu_s prints cumulative CPU seconds of a pid.
cpu_s() { ps -o cputime= -p "$1" | awk -F'[:.]' '{ if (NF==3) print $1*60+$2+$3/100; else print $1*3600+$2*60+$3+$4/100 }'; }

sample() { # label pid seconds
	local label=$1 pid=$2 secs=$3 t0 c0 t1 c1 rss maxrss=0 kids=0 seen=" " k
	t0=$(now_ms)
	c0=$(cpu_s "$pid")
	local end=$((SECONDS + secs)) rss0
	rss0=$(ps -o rss= -p "$pid")
	while ((SECONDS < end)); do
		sleep 0.1
		rss=$(ps -o rss= -p "$pid") || break
		((rss > maxrss)) && maxrss=$rss
		for k in $(pgrep -P "$pid"); do
			if [[ "$seen" != *" $k "* ]]; then seen+="$k "; kids=$((kids + 1)); fi
		done
	done
	t1=$(now_ms)
	c1=$(cpu_s "$pid")
	awk -v l="$label" -v t0="$t0" -v t1="$t1" -v c0="$c0" -v c1="$c1" -v r0="$rss0" -v r1="$rss" -v rm="$maxrss" -v k="$kids" \
		'BEGIN { printf "%s\tcpu_avg_pct=%.2f\trss_start_kb=%d\trss_end_kb=%d\trss_max_kb=%d\tchildren_seen_at_10hz=%d\twall_s=%.0f\n", l, (c1-c0)/((t1-t0)/1000)*100, r0, r1, rm, k, (t1-t0)/1000 }'
}

live() {
	find_rex
	command -v opencode >/dev/null && command -v pi >/dev/null || die "opencode and pi are required (idle agents only)"
	build
	new_session spike-agentpane-perf-idle
	local initial
	initial=$(block_by_label shell)
	for pair in perf-a:opencode perf-b:pi; do
		"$REX" window new -s "$S" "${pair%%:*}" --focus=false -- "$(command -v "${pair#*:}")" >/dev/null 2>&1 || die "window ${pair%%:*}"
	done
	[[ -n "$initial" ]] && "$REX" block close -s "$S" "$initial" >/dev/null 2>&1
	local a pane
	a=$(window_block perf-a)
	env -u DEVKIT_DEPTH REX_BLOCK="$a" "$BIN" open --pane >/dev/null 2>&1 || die "open --pane failed"
	for _ in $(seq 1 50); do pane=$(block_by_label agent-status); [[ -n "$pane" ]] && break; sleep 0.2; done
	[[ -n "$pane" ]] || die "pane did not appear"
	sleep 5
	local pid
	pid=$("$REX" block call -s "$S" -b "$pane" process --timeout 3s | sed -n 's/.*"foreground":{"pid":\([0-9]*\).*/\1/p')
	[[ -n "$pid" ]] || die "could not read the pane pid"
	note "pane pid $pid; idle sample ${DURATION}s"
	sample "idle-2-agents" "$pid" "$DURATION" | tee "$OUT/live-idle.tsv"
	note "adding two flipping agents; churn sample ${DURATION}s"
	flipper pi
	flipper opencode
	sleep 5
	sample "churn-2-idle+2-flipping-1hz" "$pid" "$DURATION" | tee "$OUT/live-churn.tsv"
}

startup() {
	find_rex
	build
	local size
	size=$(stat -f %z "$BIN" 2>/dev/null || stat -c %s "$BIN")
	printf 'binary_bytes\t%s\n' "$size" | tee "$OUT/startup.tsv"
	local first
	first=$(ms "$BIN" themes)
	printf 'exec_themes_first_ms\t%s\n' "$first" | tee -a "$OUT/startup.tsv"
	local i t=()
	for i in $(seq 1 20); do t+=("$(ms "$BIN" themes)"); done
	printf 'exec_themes_warm_ms_sorted\t%s\n' "$(printf '%s\n' "${t[@]}" | sort -n | tr '\n' ' ')" | tee -a "$OUT/startup.tsv"

	new_session spike-agentpane-perf-start
	local initial
	initial=$(block_by_label shell)
	# Baseline: a window whose first output is known, to subtract rex's own window cost.
	for round in baseline-1 baseline-2 frame-1 frame-2 frame-3; do
		local cmd=(bash -c 'printf READY; sleep 60') want=READY
		if [[ "$round" == frame-* ]]; then cmd=(env -u DEVKIT_DEPTH "$BIN"); want="agent-status"; fi
		local t0 blk t1 ok=0
		t0=$(now_ms)
		"$REX" window new -s "$S" "$round" --focus=false -- "${cmd[@]}" >/dev/null 2>&1 || die "window $round"
		blk=$(window_block "$round")
		while (($(now_ms) - t0 < 10000)); do
			if "$REX" block capture -s "$S" -b "$blk" --trim 2>/dev/null | grep -q "$want"; then ok=1; break; fi
		done
		t1=$(now_ms)
		printf 'first_frame_%s_ms\t%s\tfound=%s\n' "$round" $((t1 - t0)) "$ok" | tee -a "$OUT/startup.tsv"
		if [[ "$round" == frame-3 ]]; then
			# Shutdown: q to exit, time until the block is gone or its process ends.
			local s0 s1 gone=0
			s0=$(now_ms)
			"$REX" block send -s "$S" -b "$blk" q >/dev/null 2>&1
			while (($(now_ms) - s0 < 10000)); do
				if [[ -z "$(window_block "$round")" ]]; then gone=1; break; fi
			done
			s1=$(now_ms)
			printf 'shutdown_q_to_window_gone_ms\t%s\tgone=%s\n' $((s1 - s0)) "$gone" | tee -a "$OUT/startup.tsv"
		fi
	done
	[[ -n "$initial" ]] && "$REX" block close -s "$S" "$initial" >/dev/null 2>&1
}

mode=${1:-bench}
note "results in $OUT"
case "$mode" in
bench) bench ;;
soak) soak ;;
live) live ;;
startup) startup ;;
all) bench; soak; startup; live ;;
*) die "unknown mode $mode" ;;
esac
