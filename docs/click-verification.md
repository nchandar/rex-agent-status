# Click and tap verification (R17)

A double click on an agent card on desktop jumps to that agent's pane; a single
click selects and expands the card. The user chose this gesture over the
original R17 single click. This document records what the baseline did in a
real Rex session and describes `scripts/live-click.sh`, the repeatable check.

## Run it

```sh
scripts/live-click.sh
```

Requirements: a running Rex server, `rex` on `PATH` (or `REX_BIN` pointing at
it), and `opencode` (or `pi` with `CLICK_AGENT=pi`). The script:

1. Builds `./bin/agent-status` with `make build`.
2. Kills any stale `spike-agentpane-click` session, then creates a new one with
   three windows running an idle agent: `click-a`, `click-b`, `click-c`.
3. Opens the pane from `click-a` with `agent-status open --pane`, after setting
   `REX_BLOCK` to that window's block.
4. Reads the pane with `rex block capture`, finds each card's row and the tab
   label's column, and injects SGR mouse bytes with `rex block send`.
5. Prints a PASS/FAIL table and kills the scratch session on exit.

Exit status: 0 when every scenario passes, 1 when a scenario fails R17, 2 when
setup fails. The check only touches its own session. It never injects a
cross-session jump, because selecting another session on the Rex app client
switches the user's visible app.

## Injected bytes

These are the sequences that worked (`rex block send` passes the raw ESC
through as one argument; `rex block send-key` cannot express SGR coordinates):

| Gesture | Bytes | Notes |
| --- | --- | --- |
| Left press | `\x1b[<0;x;yM` | 1-based cell column and row, `b=0` |
| Left release | `\x1b[<0;x;ym` | lowercase `m` |
| Click | press then release | selects and expands; does not jump |
| Drag | press, `\x1b[<32;x;yM`, release | motion with the left button held |
| Wheel up | `\x1b[<64;x;yM` | `b=64` |
| Wheel down | `\x1b[<65;x;yM` | `b=65` |
| Double click | two full clicks | within 400 ms; jumps on the second release |

For example, a left press on `click-b` in the latest run was:

```sh
rex block send -s SESSION -b PANE $'\x1b[<0;28;5M'
```

Bubble Tea turns on SGR cell motion for the pane (`internal/ui/model.go:320`),
so the terminal reports mouse events as these bytes. A real click and a phone
tap should produce the same events, but whether the Rex GUI or a phone forwards
them is outside this injection check. That link needs one real double click by
the user.

## After the jump fix

A jump now moves the app's view, not only the server's focus. The pane calls
`rex -C CLIENT do session.select session_id=SESSION window_id=WINDOW` for every
card, choosing each app client attached to the pane's session or the target
session newest first until one has a window to act in, then runs
`rex focus -s SESSION BLOCK`. With no app client at all it only focuses; when
app clients exist but none can move, the pane shows `no Rex window found`.
Other failures stay short too: `jump failed: rex unreachable` or
`jump failed: rex returned an error`, clipped with an ellipsis at the pane edge.
The command and exit detail is not drawn.

The script captures `rex events --all --json` for every click scenario. A row
passes when the event stream shows a performed `session.select`, or when the
fallback notice appears. The event carries the action but not the window id, so
the exact window target is proven by the unit tests in `internal/jump`
(`window_id=` appears in the recorded rex call). The final screen move needs one
real double click by the user.

A click is a press plus release. The first click on an unfocused pane has its
press consumed by Rex, so the script's release-only row sends the SGR release
and then a normal click within 400 ms, and expects a jump on the second
release; a drag (press, motion, release) expects none.

## Baseline findings

Recorded before the gesture change. The table keeps the original R17
expectation; under the chosen gesture a single click selects and a double click
jumps, and the live script asserts the new rows.

Run on 2026-11-29 against Rex 0.1.0-preview.25 with opencode 2.4.2. The pane was
79 columns and used the medium table layout. The script discovered the cards at
row 4 (`click-a`), row 5 (`click-b`) and row 6 (`click-c`).

| Scenario | Expected per R17 | Actual today | PASS/FAIL |
| --- | --- | --- | --- |
| Mouse reporting while running | SGR cell motion on | modes 1002 and 1006 set | PASS |
| Single click on `click-b` | focus `click-b` | selection moved, active window stayed `click-a` | FAIL |
| Enter on the selected card | focus that agent's pane | active `click-b` and its block focused | PASS |
| Single click on `click-c` | focus `click-c` | selection moved, active window stayed `click-a` | FAIL |
| Single click on `click-a` | focus `click-a` | selection moved, active window stayed `click-b` | FAIL |
| Double click on a card | focus that agent's pane (R17 wants one click) | active `click-c` and its block focused | PASS |
| Release without a press | nothing | nothing changed | PASS |
| Wheel up and down | never jumps | active window unchanged | PASS |
| Wheel scrolls the body | body scrolls | no change; no wheel handling | FAIL |
| Click on the heading | nothing | nothing changed | PASS |
| Click on the rule | nothing | nothing changed | PASS |
| Click on the footer | nothing | nothing changed | PASS |
| Click on empty space | nothing | nothing changed | PASS |
| Click on the left card edge (x=1) | nothing (border gap) | selection moved to the card | FAIL |
| Click on the right card edge (x=width) | nothing (border gap) | selection moved to the card | FAIL |
| Mouse reporting released after q | SGR mouse off | modes 1002 and 1006 clear | PASS |

Keyboard control matters: after the single click selected `click-b`, Enter
focused `click-b` and its block. The jump call works; the baseline maps the
gesture to jump only on a double click. That separates the defect from the
focus path.

`q` on a pane opened with `agent-status open` closes the block, so its terminal
and its mouse flags disappear with it. To read the flags after quit, the script
runs a second pane as `/bin/sh -c "$BIN; sleep 120"`, sends `q`, and reads the
modes while the shell keeps the terminal alive.

## Defects

1. Resolved: the user chose a double click. A single click only selects and
   expands; a second click on the same card within 400 ms jumps. The model
   pairs `(agent id, time)` and clears the pair after a jump, so a third quick
   click does not jump. Enter still jumps.
2. Hit-testing ignores the column. `internal/ui/render.go:34-38` gives each
   frame line one `Agent` index and no x range; `internal/ui/model.go:236-247`
   checks only `msg.Y` and that index. Every column on an agent row therefore
   belongs to the agent, including the padding at the card edges. Live
   evidence: presses at x=1 and x=width on card rows selected the card. This
   also covers the wide layout by inspection: `internal/ui/layout_wide.go:45-58`
   attaches the table row's agent index to the combined table-plus-detail line,
   so a click anywhere in the detail panel targets the row on its left.
3. The wheel is not handled. `internal/ui/model.go:191-267` has cases for keys,
   resize, clicks and the spinner, but no `tea.MouseWheelMsg`. Live evidence:
   wheel up and wheel down left the view and the active window unchanged. It
   never jumps, which is correct, but it does not scroll, and the baseline has
   no scroll viewport at this size.
4. Touch is not proven end to end. The injected SGR events are the same events
   Bubble Tea receives from a terminal touch, but Rex's GUI forwarding and the
   phone's touch handling are not exercised. The user should do one real click
   and one real tap on a phone.
5. Passing today and worth keeping: heading, rule and empty rows do nothing.
   Those lines carry `Agent -1` or are outside the frame (`internal/ui/model.go:236-241`).
   A release alone now counts as a click, because Rex swallows the press that
   first focuses the pane.

## Limits

- The pane size picks the layout. This run was 79 columns, so it exercised the
  medium table. The script reads card rows from the capture and adapts to the
  narrow stacked cards; a phone-width check should be run after R15 lands.
- The script uses three idle agents. Scrolling and the Activity feed need a
  larger data set once R14 and R15 land.
- The check does not test cross-session jumps because they switch the user's
  visible Rex app. Same-session focus is the R17 path verified here.

At the baseline the script exited 1 with six failures: a single click on each
of the three cards, wheel scroll, and the left and right card edges. Under the
chosen gesture those click rows now send two clicks and pass; the wheel row
passes when the body overflows and reports a fitting list otherwise.
