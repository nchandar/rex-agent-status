# agent-status

Go TUI for a Rex pane. Rules for contributors (human or agent) are in [CONTRIBUTING.md](CONTRIBUTING.md); read it first.

## Dev install (symlink)

`/opt/homebrew/bin/agent-status` is a symlink to `./bin/agent-status` in this repo, so the Rex key binding runs the working copy.

- After any code change: `make build`. That is the only step; the symlink needs no redo.
- Inner loop: `make check-fast`. Before commit: `make check`.
- Reload: close and reopen the pane (`agent-status toggle` twice). The running pane keeps the old binary.
- Debug: `AGENT_STATUS_DEV=1 agent-status open --pane`, then `agent-status logs`.

### Set up on a new machine

```sh
make build
ln -s "$PWD/bin/agent-status" /opt/homebrew/bin/agent-status
command -v agent-status   # must print /opt/homebrew/bin/agent-status
```

### Switch to a released install

The symlink blocks `brew install`. Remove it first: `rm /opt/homebrew/bin/agent-status`, then `brew install nchandar/tap/agent-status`. Before a release, test once against a clean brew or npm install; the symlink hides packaging bugs.

## Rules

- Never push to `main`; open a PR. Conventional commits. No AI attribution lines.
- Tests use `internal/fakerex`; never call the real rex.
