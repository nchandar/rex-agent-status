# Performance review

Measured on main at 0a87123 (Apple M4, macOS, Go 1.27, 2026-11-29). Everything
here reproduces with `scripts/perf.sh` (modes `bench`, `soak`, `live`,
`startup`, `all`). Benchmark files are `*_bench_test.go` in `internal/ui`,
`internal/app`, `internal/rex`, `internal/harness` and `internal/model`; they
compile under `go vet` and never run under `go test` (the soak test skips
unless `PERF_SOAK_SECONDS` is set). No production code was changed.

Real `rex` CLI calls measured about 10 ms each (`rex ls --json` and
`rex block ls`, 5 samples, clock resolution 10 ms). The brief's 30 ms is shown
as the pessimistic case.

## Budgets and verdicts

| Area | Budget | Measured | Verdict |
|---|---|---|---|
| Idle CPU, 2 idle agents | < 0.5 % of a core | 0.05 % | pass |
| CPU, 2 agents flipping state at 1 Hz | < 3 % | 1.56 % | pass |
| RSS | < 30 MB, no growth | 16-18 MB, flat over 5 min | pass |
| Goroutines and heap over time | flat | 11-15 goroutines, heap 2-3 MB, flat over 5 min and 20x accelerated | pass |
| Render at 12 agents, any size or layout | < 5 ms | 0.7-2.0 ms | pass |
| Render at 100 / 500 agents | < 16 ms | 4.9-6.6 ms / 17.8-29.6 ms | 500 fails |
| Redraw after a snapshot, 12 agents | < 16 ms | 24.7 ms | fail |
| Redraw after a snapshot, 100 agents | < 100 ms | 934 ms | fail |
| Full snapshot, 20 sessions, 100 blocks | < 1 s | 2.4 s at 10 ms/call, 7.4 s at 30 ms/call | fail |
| Event burst of 5000 | one refresh | 1 timer, 12 reads (one per block) | pass |
| Harness lookup, cold, any fixture | < 50 ms | 0.5-1.0 ms (OpenCode 20.6 ms) | pass |
| Time to first frame | < 200 ms | about 55 ms above a trivial window (135 ms vs 80 ms) | pass |
| Shutdown after `q` | < 500 ms | 59 ms (includes poll granularity) | pass |

## 1. Idle cost and leaks

Method: `scripts/perf.sh live` builds the binary, creates scratch session
`spike-agentpane-perf-idle` with a real idle `opencode` and a real idle `pi`,
opens the pane, and samples the pane process for 300 s each: CPU from
cumulative `ps cputime` delta, RSS at 10 Hz, child processes seen at 10 Hz.
The churn scenario adds two windows that print a real OSC 7501 sequence
(`ESC ] 7501 ; state=S:app=A ESC \`) once per second, cycling working, idle,
done, working, blocked, idle. The session is killed on exit.

| Scenario | CPU avg | RSS start / end / max | Child procs seen (10 Hz sampler) |
|---|---|---|---|
| 2 idle agents, 299 s | 0.05 % | 17.5 / 16.1 / 17.6 MB | 3 |
| plus 2 agents flipping each second, 300 s | 1.56 % | 16.4 / 17.8 / 17.8 MB | 165 (at least 0.55 spawns/s; a lower bound, short-lived children are missed) |

Leak check: `TestPerfSoak` runs the real Bubble Tea loop over a fake source
that flips two agents every second for 300 s, and again every 50 ms for 60 s.
No pprof endpoint exists in the binary, so it samples `runtime.NumGoroutine`
and `runtime.ReadMemStats`.

| Run | Goroutines | HeapAlloc | Sys | Block reads |
|---|---|---|---|---|
| 1 Hz, 300 s | 11-13, no trend | 2.8 MB to 2.0 MB | 14.5 to 19.2 MB (one step, then flat) | 598, snapshots 1 |
| 20x, 60 s | 11-15, no trend | 1.7-3.1 MB | 19.2 MB flat | 422 |

Verdict: no leak found. Caveat: the flipper windows are bash, so the harness
adapters resolve them as non-agents; adapter spawn cost is covered in section 4.

## 2. Render cost

Method: `go test ./internal/ui -bench Render` (400 cases: 5 sizes x 5 counts x
4 layouts x 4 outline/surface combos). Table: microseconds per render, neutral
outline, transparent surface, allocs/op in parentheses, layouts auto / side /
stack / board.

| Size | Agents | auto | side | stack | board |
|---|---|---|---|---|---|
| 34x34 | 1 | 735 (1240) | 434 (1240) | 378 (1240) | 341 (1240) |
| 34x34 | 6 | 570 (2592) | 469 (2592) | 466 (2592) | 465 (2592) |
| 34x34 | 12 | 693 (3983) | 658 (3981) | 661 (3983) | 664 (3983) |
| 34x34 | 100 | 4126 (24320) | 3818 (24319) | 3777 (24320) | 4118 (24320) |
| 34x34 | 500 | 18706 (116732) | 19650 (116737) | 17750 (116732) | 19155 (116734) |
| 80x24 | 6 | 573 (2593) | 599 (2595) | 560 (2595) | 575 (2595) |
| 80x24 | 12 | 877 (4081) | 816 (4079) | 890 (4081) | 858 (4081) |
| 80x24 | 100 | 5082 (25786) | 4907 (25786) | 5275 (25785) | 5219 (25785) |
| 80x24 | 500 | 24829 (124494) | 24726 (124491) | 24830 (124494) | 23171 (124496) |
| 120x40 | 6 | 817 (2779) | 1034 (4293) | 850 (2779) | 979 (4154) |
| 120x40 | 12 | 1312 (6021) | 1411 (6335) | 1132 (4262) | 1291 (6019) |
| 120x40 | 100 | 5253 (33326) | 5917 (36423) | 5597 (25976) | 5113 (33325) |
| 120x40 | 500 | 23035 (156619) | 26552 (172381) | 26356 (124682) | 22395 (156618) |
| 140x42 | 6 | 984 (2814) | 1264 (4351) | 949 (2816) | 1200 (4201) |
| 140x42 | 12 | 1472 (6070) | 1607 (6401) | 1266 (4308) | 1387 (6070) |
| 140x42 | 100 | 5299 (33375) | 6713 (36491) | 6056 (26024) | 5553 (33375) |
| 140x42 | 500 | 24532 (156670) | 27605 (172446) | 28444 (124721) | 22999 (156663) |
| 200x60 | 6 | 1393 (4517) | 1505 (4903) | 1338 (4517) | 1529 (4603) |
| 200x60 | 12 | 1950 (6514) | 2025 (7001) | 1506 (4705) | 2046 (6514) |
| 200x60 | 100 | 6563 (33913) | 7515 (37077) | 6342 (26421) | 6619 (33912) |
| 200x60 | 500 | 29174 (157200) | 29552 (173034) | 26426 (125126) | 26127 (157203) |

The full 400-row output is written to `bench-ui-matrix.txt` by the script.

Findings from the matrix:

- Cost scales with total agents, not with agents on screen: 100 agents cost
  5 ms at 80x24 where about 4 fit. See P3.
- Layout choice barely matters (within about 15 %); `side` is the costliest at
  120x40 and above with few agents.
- Outline mode is free (state vs neutral: 1510 vs 1472 us at 140x42, 12 agents).
  Solid surface costs 25-30 % more (1875 vs 1472 us) and doubles allocation
  (11959 vs 6070 allocs).
- Profile (80x24, 6 agents, `pprof-ui-cpu.txt`): 53 % in `listColumn` and
  `cardLines`; 34 % in `ansi.StringWidth` and grapheme segmentation; 43 % in
  `lipgloss.Style.Render`. Allocation is led by `ansi.Style.Styled`,
  `components.Box` and `components.Fit`.

When View and Render run (12 agents at 80x24, `BenchmarkViewOnly` and friends):

| Event | Cost | Rebuilds the frame |
|---|---|---|
| `View()` | 3 us, 15 allocs | no, it joins the cached frame |
| Wheel notch | 0.84 ms (12), 4.9 ms (100), 23.4 ms (500) | yes, full `Render` |
| 1 Hz spinner tick | 0.61 ms (6), 4.9 ms (100), 23.6 ms (500) | yes, full `Render` |
| `SetAgents` with identical data | 0.60 ms (6), 5.0 ms (100) | yes, no change check |
| `rexEventMsg` | 4 us | no |
| `publish()` | 1.33 ms (6), 7.8 ms (100), 36.4 ms (500) | yes, twice (P4) |

## 3. Event and refresh cost

Method: `internal/app` and `internal/rex` benchmarks with a fake source and a
fake runner that sleeps per call.

| Measure | Result |
|---|---|
| 5000 events through `Update` (12 known blocks) | 3.4 ms total, 1-4 us/event, 1 debounce timer armed, 12 block reads, 0 snapshots |
| 5000 events parsed from a JSONL stream | 27-49 ms (100-185k events/s), 66 allocs/event |
| Full snapshot, 20 sessions, 100 blocks, 30 ms/call | 7.45 s, 241 rex calls, peak 1 in flight |
| Same, 0 ms/call (CPU only) | 0.48 ms, 10k allocs |
| Same at the measured 10 ms/call | about 2.4 s (241 x 10 ms, serial) |
| Warm repeat (process cache expired after 5 s) | 241 calls again |
| One event, targeted block read, 30 ms/call | 62 ms, 2 rex calls |
| Spawn rate under real churn | at least 0.55 rex processes/s for 2 agents at 1 Hz (live run) |
| Snapshot apply, 6 / 100 / 500 agents | 1.5 / 8.6 / 38.7 ms |
| Snapshot plus one usage result per agent, 6 / 12 / 100 | 10.2 / 24.7 / 934 ms |

Coalescing holds for events: a burst arms one 250 ms timer and reads each
distinct block once, and full snapshots are rate limited to 1 per second
(`app.go` `fullInterval`). It does not hold for usage results (P1).

Call count per snapshot is 1 + 2 per session + 1 per block (program status)
+ 1 per block (process, cached 5 s). For 20 sessions and 100 blocks: 241.

## 4. Harness cost with large inputs

Method: `go test ./internal/harness -bench .` generates fixtures under
`/tmp/agent-status-perf-*` and deletes them. ps and lsof are faked with
counters; sqlite3 is the real binary. "Warm" means the same provider polled
again.

| Provider and fixture | Cold lookup | Warm lookup | Spawns cold / warm | Notes |
|---|---|---|---|---|
| Claude, 50 MB transcript | 107 ms, 75 MB alloc | 14 us, 1.7 KB alloc | 0 / 0 | first read streams the whole file once, in 200 ms slices; a refresh reads only new bytes |
| Pi, 500-file session dir | 1.03 ms, 1.7 MB alloc | 17 us | 3 / 0 | cold walks and stats all 500 files, reads 20 heads |
| Codex, 2000 rollouts plus a 50 MB rollout, open via lsof | 97 ms | 1.9 us | 4 / 0 | first read streams the 50 MB rollout once; an unchanged refresh is one stat |
| Codex, same, join by cwd | 96 ms | 2.0 us | 4 / 0 | start-day directory hit first |
| OpenCode, 300 sessions, 60000 messages | 20.6 ms | 21.4 ms | 4 / 1 | one `sqlite3` spawn on every lookup |

Cache behaviour: process joins hit on every warm lookup (0 ps/lsof spawns warm)
for the positive TTL; a JSONL refresh checks one stat and returns the saved
counters when the size and mtime have not moved, so an unchanged file opens
nothing and allocates 1.7 KB. The first scan of a large file is split into
200 ms slices and resumes from its saved offset; a file over 512 MiB freezes at
the cap and keeps the `~` marker. OpenCode has no result cache, so each poll
costs a spawn.

Spawns per refresh: Rex side, 2 rex calls per changed block (program status and
process), plus `git rev-parse` once per cwd per 30 s. Usage side, 0 for
Claude, 0 warm for Pi and Codex, 1 sqlite3 per working OpenCode agent per
10 s.

## 5. Startup and shutdown

Method: `scripts/perf.sh startup`. First frame is the time from `rex window
new -- agent-status` until `rex block capture` first shows the header,
polled in a loop; a window printing a marker is the baseline for Rex's own
window cost.

| Measure | Result |
|---|---|
| Binary size | 7.78 MB (7,784,706 bytes) |
| First exec after build, `agent-status themes` | 156 ms (cause not isolated; macOS first-run check is the likely reason) |
| Warm exec, 20 runs | 7-9 ms |
| Baseline window to marker, 2 runs | 79, 80 ms |
| Window to first frame, 3 runs | 136, 139, 131 ms (about 55 ms over baseline) |
| `q` to window gone | 59 ms |

"Cold" here is the first exec after a fresh build; the page cache cannot be
dropped without root, so a true cold start was not measured. The first frame
is drawn before the first snapshot returns, so time to the first agent row
adds the snapshot latency from section 3.

## Findings

Confidence: high = reproduced by a benchmark with a stable number; medium =
number is solid but real-world impact depends on session count.

| ID | Severity | Location | Measurement proof | Suggested fix | Expected gain | Confidence |
|---|---|---|---|---|---|---|
| P1 | high | `internal/app/app.go:515` `receiveUsage`, `:609` `publish` | `BenchmarkSnapshotThenEnrich`: 24.7 ms at 12 agents, 934 ms at 100 (quadratic: one publish and render per usage result) | Mark the UI dirty and render once per message batch or on a short timer; skip the render when the composed agents are equal | N renders become 1: 12 agents 24.7 ms to about 2 ms, 100 agents 934 ms to about 10 ms | high |
| P2 | high | `internal/rex/snapshot.go:40-48`, `:41` | `BenchmarkSnapshot`: 241 serial calls, 7.45 s at 30 ms, peak 1 in flight; about 2.4 s at the real 10 ms | Fetch sessions and blocks with a bounded worker pool (4-8), as `fetchBlocks` already does for events | 4-8x lower snapshot latency (20 sessions, 100 blocks: 2.4 s to about 0.4 s at 10 ms) | high for the numbers; medium for impact (typical use is 3 sessions) |
| P3 | medium | `internal/ui/card.go:161-187` `listColumn`, `:191` `windowRows` | Wheel notch 0.84 ms (12), 4.9 ms (100), 23.4 ms (500); cost tracks agent count while about 4 cards fit | Compute card heights, then render only the rows inside the window; cache cards per agent and width | Render becomes O(visible): 500 agents 23 ms to about 1 ms | high |
| P4 | medium | `internal/ui/model.go:87` `SetAgents`, `:111` `SetActivity`; `app.go:609` | `BenchmarkPublish/n6` 1.33 ms vs 0.6 ms for one `Render` | Set both fields, then call `refresh` once (one setter taking both) | publish about 2x faster; compounds with P1 | high |
| P5 | low | `internal/ui/model.go:298` tick | Tick costs a full render: 0.61 ms (6), 4.9 ms (100) every second while any agent works | Cache the frame and re-draw only spinner cells, or skip when the spinner glyph is off screen | 0.06 % to about 0 % CPU at 6 agents; matters only at 100+ | high |
| P6 | low | `internal/harness/opencode/provider.go:113` `query` | Warm lookup 21.4 ms, 1 sqlite3 spawn per poll, no cache | Gate the query on the DB file mtime and size, cache the last row | 0 spawns per poll when idle | high |
| P7 | low | `internal/harness/claude/provider.go:212`, `codex/provider.go:435`, `pi/provider.go:469` | Unchanged warm lookup allocates 70 KB (a 64 KB bufio buffer) for 24 us of work | Return before allocating when `st.offset >= size` | about 70 KB less garbage per agent per poll | high |
| P8 | low | `internal/ui/model.go:87` `SetAgents` | Identical data re-renders: 0.60 ms (6), 5.0 ms (100) | Compare before `refresh`; pairs with P1 | removes redundant renders | high |

Measured and fine (no finding): idle CPU and RSS, goroutine and heap growth,
event coalescing, event parsing rate, Claude, Codex and Pi lookup cost,
`Sanitize` (0.5 us for a short field, 30 us for 4 KB), `Sorted` plus `Filter`
(105 us at 500 agents), outline mode, startup and shutdown.

Not measured: a real Claude or Codex agent (not allowed in this task), a true
cold start, and Rex server CPU.

## After the fixes

Re-measured on 2026-11-29 on the fix branch (eight fixes plus this section on top
of 0a87123) with the same command, `scripts/perf.sh bench` (300x, 5x for the
render matrix, 3x for the 30 ms rex cases). The before column is the same benchmark re-run on the
unfixed worktree the same day; the review numbers in the sections above remain
the record of 0a87123. `BenchmarkSnapshotThenEnrich` now also delivers the one
coalesced paint, so it still measures the whole snapshot plus usage cycle.

| Finding | Benchmark | Before | After |
|---|---|---|---|
| P1 | `SnapshotThenEnrich`, 12 agents | 31.7 ms | 1.36 ms |
| P1 | `SnapshotThenEnrich`, 100 agents | 1021 ms | 1.44 ms |
| P2 | `Snapshot`, 20 sessions / 100 blocks, 30 ms per call | 7.46 s, 241 calls, peak 1 in flight | 1.33 s, 241 calls, peak 6 in flight |
| P2 | same at the measured 10 ms per call | about 2.4 s | about 0.44 s |
| P3 | `WheelEvent`, 100 / 500 agents | 6.37 / 33.7 ms | 0.47 / 0.85 ms |
| P3 | render matrix, 200x60, 500 agents, auto | 29.2 ms | 7.8 ms (11.5 ms worst across layouts and surfaces) |
| P4 | `Publish`, 6 / 100 agents | 1.82 / 11.45 ms | 0.62 / 0.64 ms |
| P5 | `Tick`, 6 / 100 / 500 agents | 0.67 / 5.50 / 27.6 ms | 0.003 / 0.059 / 0.39 ms |
| P6 | OpenCode warm lookup | 19.9 ms, 1 spawn | 0.10 ms, 0 spawns |
| P7 | warm unchanged lookup, Claude / Pi / Codex | 71.6 / 82.1 / 67.6 KB | 5.0 / 9.7 / 2.2 KB |
| P8 | `SetAgents` with identical data, 6 / 100 | 0.66 / 6.85 ms | 0.0016 / 0.0036 ms |

The P4 publish number includes P3's window-first render; the two compound.
`ViewOnly` also dropped from 10.6 us to 1.8 us because the cached frame is
joined without changes.

Budgets re-checked:

| Area | Budget | Measured | Verdict |
|---|---|---|---|
| Redraw after a snapshot plus usage, 12 agents | < 16 ms | 1.36 ms | pass |
| Redraw after a snapshot plus usage, 100 agents | < 100 ms | 1.44 ms | pass |
| Full snapshot, 20 sessions, 100 blocks | < 1 s at 10 ms/call | about 0.44 s | pass |
| Render at 100 / 500 agents | < 16 ms | 0.47 ms / 7.8 ms typical, 11.5 ms worst | pass |
| Idle CPU, 2 idle agents | < 0.5 % | 0.01 % | pass |
| CPU, 2 agents flipping state at 1 Hz | < 3 % | 1.64 % | pass |
| RSS | < 30 MB, no growth | 16.9-18.2 MB over 2 min | pass |

Live check: scratch session `spike-agentpane-fixperf` with idle `opencode` and
`pi`, opened the pane, sampled 120 s, then added two OSC 7501 flippers (the same
windows `scripts/perf.sh live` builds) and sampled 120 s more. CPU from
cumulative `ps cputime`, RSS at 10 Hz. The session was killed and is gone from
`rex ls`.

| Scenario | CPU avg | RSS start / end / max |
|---|---|---|
| 2 idle agents, 120 s | 0.01 % | 16.9 / 16.9 / 16.9 MB |
| plus 2 agents flipping each second, 120 s | 1.64 % | 17.1 / 18.2 / 18.2 MB |

Caveat for P5: the tick now skips the frame when no drawn card carries a
working spinner. The header counts line still draws the same animated glyph, so
while every working agent sits outside the card window that glyph holds its
last frame; the pane catches up on the next event or scroll. The card spinners
on screen always animate.

`make check` exit 0 in 14 s, against 16 s at 0a87123.

