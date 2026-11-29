# Contributing

## Setup

Go 1.27 or newer (see `go.mod`). The first `make` run installs the pinned
gofumpt, goimports and staticcheck into `bin/tools` (gitignored); `go.mod` and
`go.sum` stay untouched. Run `make fmt` to rewrite files.

## Working agreement

Run `make check` before you commit: format check, vet, staticcheck, tidy check
and tests with `-race -shuffle=on`, in parallel, one timed line per stage.

While you work, `make check-fast` is the inner loop: same checks, no race
detector, cached test results (under a second when nothing changed).

Test first: failing test, then make it pass. Tests use the fake `rex` in
`internal/fakerex`; never call the real rex or touch real user data. Synthetic
fixtures live under `testdata/`.

Small, atomic commits with conventional messages (`feat:`, `fix:`, `docs:`,
`chore:`). Never push to `main`; open a pull request. No AI attribution lines.

## Debugging

Every runtime path logs through `internal/obs` (standard library `log/slog`).
Run with `AGENT_STATUS_LOG=debug` or `--log-level debug` and read
`agent-status logs`; `agent-status doctor --report` dumps a redacted
environment check. The pane's `D` panel and its footer hint exist only in dev
mode: run with `AGENT_STATUS_DEV=1` or `--dev` to see them, and keep anything
diagnostic behind `ui.Options.Dev` so production stays clean. Add a log line,
counter or histogram with a test that asserts it, and never log agent text,
prompts, transcript content, tokens or environment values: outside strings go
through `model.Sanitize` and are clipped. A new goroutine wraps itself in
`defer obs.Recover("name")`, and the pane shows a one-line banner when that
fires. See [docs/debugging.md](docs/debugging.md).

## Dependencies

Runtime dependencies are Bubble Tea v2, Lip Gloss v2 and BurntSushi/toml. Do not
add another without opening an issue first.

## Where things live

| Path | Job |
|---|---|
| `cmd/agent-status` | commands and wiring only |
| `internal/rex` | talks to Rex: sessions, status, events |
| `internal/harness/*` | usage readers per agent (claude, codex, opencode, pi) |
| `internal/ui` | layouts, cards, board, themes applied |
| `internal/place`, `internal/jump` | open, close, toggle the pane; jump to an agent |
| `internal/theme`, `internal/config` | themes and `config.toml` |

## Pull requests

Describe what changed and why, how you checked it, and any risk. A change that
draws text must keep every line exactly the pane width (the frame matrix test
covers it). Security issues: use GitHub's private vulnerability reporting, not
a public issue. See `SECURITY.md`.
