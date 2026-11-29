# Debugging agent-status

Start with the built-in checks, then raise the log level.

## Doctor

```sh
agent-status doctor            # human-readable environment check
agent-status doctor --json     # same data for a script
agent-status doctor --report   # redacted markdown block for an issue
```

Doctor prints the version, commit, build date, Go version, OS and arch, the
active mode (`production` or `dev`), `TERM` and `COLORTERM`, terminal size, the
`rex` path and version, the connection check, the resolved session and block
shape, config values and any config error, the themes found, per-harness data
directory checks, whether `sqlite3` and `lsof` are on `PATH`, one sample usage
lookup, the log path and the last 20 warnings or errors.

`--report` replaces the home directory (including a symlinked spelling), your
user name (case-insensitive, whole words only) and your host name with `~`,
`user` and `host`. It keeps only `TERM`, `COLORTERM`, `XDG_STATE_HOME`,
`XDG_CONFIG_HOME` and whether `REX_SESSION` and `REX_BLOCK` are set, and never
includes agent text, prompts, transcript content or tokens. Paste it into the
bug report form.

Redaction is best effort. It does not rewrite paths outside your home directory
(`/tmp`, another mount, a build-machine path in a panic stack from a dev build:
only release builds get `-trimpath`). A user name that is a common substring
inside a longer word is deliberately left alone, so `bob` does not mangle
`bobcat`. Read the block once before pasting.

## Logs

The log is `$XDG_STATE_HOME/rex-agent-status/agent-status.log`, falling back to
`~/.local/state/rex-agent-status/agent-status.log`. The directory is `0700` and
the file `0600`; a symlink, FIFO, hardlink or foreign-owned file is refused, and
the open never follows a link or blocks on a pipe. The file rotates at 1 MiB
and keeps 3 backups.

```sh
agent-status logs -n 50
agent-status logs --follow
```

Levels, from quietest to loudest: `off`, `error`, `warn` (default), `info`,
`debug`.

```sh
AGENT_STATUS_LOG=debug agent-status
agent-status run --log-level debug
```

`--log-level` wins over `AGENT_STATUS_LOG`. At `info` and `debug` the pane
records rex calls, snapshots, event-stream drops and reconnects, harness
lookups, frame builds over 16 ms, publish coalescing and jump or placement
results. At `warn` it records only failures.

What is logged: ids, counts, durations, byte sizes, error classes, versions,
the config path and theme name with your home rewritten to `~`. What is never
logged: agent text, prompts, transcript content, tokens or environment values.
Every outside string passes through `model.Sanitize` and is clipped, so a
hostile tab name with newlines or ANSI cannot forge a line or paint the
terminal. A failed rex call carries the CLI's first stderr line in its error;
the log still keeps only the error class. `agent-status logs`, `logs --follow`
and doctor sanitize on read too: any same-user process can append to the file,
so control bytes already in it are stripped before they reach the terminal.

## Usage under a multiplexer or a background session

Claude usage normally comes from walking down from the pane's foreground pid to
a `~/.claude/sessions/<pid>.json` file. Under a multiplexer such as herdr or
tmux, or for a session Claude runs in the background, the Claude process is not
a descendant of the pane, so the pid walk misses and the row would show no
usage. The pane then looks for the one live Claude session whose `name` equals
the pane title, checks that the pid is alive and that the recorded process start
agrees, and reads that transcript. The same name match runs when the pid's own
session exists but is an empty stub, as after a resume whose continuation file
is missing. The counters are read from that session's transcript and are exact
once the scan finishes; the title link can still pick the wrong session, which
is why a duplicate name shows nothing rather than a guess. If two live sessions
share a name, the row shows nothing rather than guessing; rename one tab or the
session in Claude.

Codex, OpenCode and Pi tie a process to a session by cwd and process start time,
not by a name the pane can see. Under a multiplexer or a background session they
keep the agent's state but show no usage.

## Usage counters and the `~` marker

The Claude, Codex and Pi adapters stream the whole transcript from byte zero and
sum every unique message, so a 33 MB session reports every turn, input token,
output token and cache byte, not a lower bound from the end of the file. A
refresh reads only the bytes appended since the last one; an unchanged file
costs one stat.

The `~` marker on the context reading means the counters are not final yet:

- the first scan of a large transcript runs in 200 ms slices on the lookup
  worker and resumes on later refreshes, so a huge file can show a partial
  count for a few refreshes;
- a transcript over 512 MiB freezes at the cap and keeps the marker.

A fully scanned file shows exact counters with no marker. Lines over 8 MiB are
skipped whole and counted as bad lines (`BadLines`); they do not make the
counters approximate. A pid-to-session guess or a title match does not add the
marker on its own.

## Dev mode

The pane has two modes. Production is the default: it draws no diagnostics, and
`D` does nothing. Dev mode turns on the `D` panel and its footer hint.

```sh
AGENT_STATUS_DEV=1 agent-status          # 1 or true; anything else is off
agent-status --dev                       # bare run
agent-status run --dev
agent-status open --dev                  # the pane it opens also runs --dev
```

The flag wins over the variable. `agent-status doctor` prints which mode this
process resolved, and `doctor --report` includes the same line.

## Debug panel

In dev mode, press `D` in the pane for an overlay with the version, size class,
layout, counters, the last 10 warnings or errors and the log path. Press `D`
again to close it; at narrow widths the footer drops the hint but the key still
works. With logging at `debug`, a recovered panic appears as a one-line banner
and in the log with its stack; the pane keeps running.

A panic in a worker goroutine can also end the event stream. The pane reopens
the watch with backoff up to three times in five minutes; after that it keeps
the banner `event stream stopped; refresh only` and relies on the refresh tick
until you restart it.

## Reading the counters

The `D` panel counts, in dev mode only:

| Counter | Meaning |
|---|---|
| `rex` | rex CLI calls; `errors` counts failures, `timeouts` the 3 s limit |
| `snapshots` | full refreshes; `reads` are event-driven single-block reads |
| `events` | streamed events; `bad lines` were over 1 MiB and skipped |
| `drops`, `reconnects` | event-stream disconnects and retries |
| `lookups` | usage lookups; `hit` counts a matched adapter |
| `frames` | frame builds; `slow` counts builds over 16 ms |
| `publish`, `coalesced` | paints, and enrichment results folded into one paint |
| `cache hit`, `miss` | rex process cache; a low hit rate means more CLI spawns |
| `panics` | recovered goroutine panics; see the log for the stack |

A healthy idle pane has a flat `rex` count near one call per second, `slow` at
zero, `panics` at zero and `drops` at zero after startup.
