# rex-agent-status

<p>
  <a href="https://github.com/nchandar/rex-agent-status/actions/workflows/ci.yml"><img alt="CI" src="https://img.shields.io/github/actions/workflow/status/nchandar/rex-agent-status/ci.yml?branch=main&style=flat-square&label=ci"></a>
  <a href="https://www.npmjs.com/package/@nchandar/agent-status"><img alt="npm" src="https://img.shields.io/badge/npm-%40nchandar%2Fagent--status-cb3837?style=flat-square&logo=npm"></a>
  <img alt="Platform" src="https://img.shields.io/badge/platform-macOS%20%7C%20Linux-blue?style=flat-square">
  <img alt="License" src="https://img.shields.io/badge/license-MIT-green?style=flat-square">
  <a href="https://x.com/nniranc"><img alt="X" src="https://img.shields.io/badge/X-%40nniranc-black?style=flat-square&logo=x"></a>
</p>

See every coding agent in your Rex session, what it is doing, and jump to it with a double click.

Works with Claude Code, Codex, OpenCode, Pi, and any agent that reports status to Rex.

![Board of agents grouped by state, with detail and activity below](docs/assets/hero.png)

## What it is

A Rex pane that lists the coding agents in your Rex session: Claude Code, Codex, OpenCode, Pi, and any agent that reports its status to Rex over OSC 7501. Each card shows the agent's state, model, usage and working folder. Double click a card to jump to that agent's tab.

## Why

You have several agents in several panes or tabs, and no way to tell which one is blocked and waiting for you, which one is working, which one is done, or how much context it has used, without opening each. This puts it in one place, urgent first. A double click takes you to that agent, and it works in a narrow pane next to your work. Nothing to set up inside the agents.

## What you see for each agent

One card per agent, sorted urgent first: blocked, error, done, working, idle.

| Field | Shows | Comes from |
|---|---|---|
| State | blocked, error, done, working, idle, or unknown when the agent never reports. | Rex status (OSC 7501), else the process name |
| Name | The session, then the pane title or the window label you set. | Rex |
| Doing | The agent's own activity line, when it reports one. | Rex status |
| Harness | The agent tool, as a colored chip. | Rex, else the process name |
| Model and effort | The model, and the effort level when the session records one. | The agent's own session files |
| Context | A bar and a percentage of the context window used. | The agent's own session files |
| Tokens | Tokens in and out. | The agent's own session files |
| Cache | Cached tokens, read and written. | The agent's own session files |
| Turns | Turns the session has taken. | The agent's own session files |
| Working folder | The cwd, with `~` for your home. | Rex, from the pane's process |
| Branch | The git branch of that folder. | git, read-only |
| Age | Time since the agent last reported. | Rex status |
| History | This agent's last state changes. | The pane |
| Activity | Recent changes across all agents. | The pane |

The dot and the state word are red for blocked and error, green for done, blue for working, grey for idle. The context bar is green under 60%, yellow under 85%, red at 85% and up. The harness chip is Claude orange, Codex green, OpenCode blue, Pi purple. The selected card has a heavy border. A title that is empty or only repeats the folder name is dropped. A `-` means the source had no value.

A `~` after the context percentage means the transcript scan is still running or has hit its size cap, so the numbers can still grow.

A double click jumps to that agent's tab. The wheel scrolls without jumping. A tap on a phone selects and expands a card; jumping from a phone is not supported yet.

## Requirements

- Rex installed, with the pane running inside Rex.
- macOS or Linux, arm64 or x64; prebuilt binaries cover all four pairings.
- Go 1.27 or newer only to build from source. The packaged installs do not need Go.

Usage comes from the agent's own session files. All four agents give it when they run directly in a Rex pane. Claude also gives it under a multiplexer or as a background session, matched by session name; Codex, OpenCode and Pi keep their state there but show no usage. OpenCode needs `sqlite3` on the Rex server's `PATH`; see [Notes](#notes).

## Install

1. **Homebrew**

   ```sh
   brew install nchandar/tap/agent-status
   ```

2. **curl script**

   ```sh
   curl -fsSL https://raw.githubusercontent.com/nchandar/rex-agent-status/main/install.sh | sh
   ```

3. **npm**

   Installs a small launcher plus the native binary for your platform. No install scripts run.

   ```sh
   npm i -g @nchandar/agent-status
   bun add -g @nchandar/agent-status
   pnpm add -g @nchandar/agent-status
   ```

4. **GitHub Releases**

   Set the version and platform, then download, verify and install.

   ```sh
   VERSION=v0.1.0 OS=darwin ARCH=arm64
   base=https://github.com/nchandar/rex-agent-status/releases/download/$VERSION
   file=agent-status_${VERSION}_${OS}_${ARCH}.tar.gz
   curl -fsSLO "$base/$file"
   curl -fsSLO "$base/checksums.txt"
   shasum -a 256 -c checksums.txt --ignore-missing
   tar -xzf "$file"
   sudo install -m 0755 agent-status /usr/local/bin/agent-status
   ```

5. **From source**

   Go 1.27 or newer, with setup and tests in [CONTRIBUTING.md](CONTRIBUTING.md).

   ```sh
   git clone https://github.com/nchandar/rex-agent-status
   cd rex-agent-status
   make build
   make check
   ```

Go developers can also run `go install github.com/nchandar/rex-agent-status/cmd/agent-status@latest`.

Open the pane with `agent-status open --pane`. Bind a key with [docs/rex-lua.md](docs/rex-lua.md) using the binary's absolute path.

## Usage

| Do | How |
|---|---|
| Open, close, toggle | start, stop or toggle the pane |
| Pane or tab | open in a Rex pane (default) or a tab |
| Select | click or tap a card, or press `j` / `k` |
| Jump to the agent | double click it on desktop (blocked, working, done, any card), or press `enter`. The phone cannot jump yet |
| Scope and filter | `a` all sessions, `f` state, `/` text |
| Scroll | wheel, `PgUp` / `PgDn` |
| Quit | `q` |

```sh
agent-status open
agent-status close
agent-status toggle
agent-status open --pane
agent-status open --tab
agent-status open --all
```

Use `--all` with `agent-status`, `agent-status run`, `open`, or `toggle` to
start a new view showing all sessions, overriding the configured scope. Press
`a` to switch scopes afterwards. If `open` focuses an existing pane, its
current scope is unchanged.

## Screenshots

The layout follows the pane width and height.

![Stacked cards with detail and activity](docs/assets/tall.png)

![Cards on a narrow pane](docs/assets/phone.png)

![Dark and light themes side by side](docs/assets/themes.png)

## How it works

<img src="docs/assets/how-it-works.svg" alt="Agents report status to Rex; agent-status reads it and draws the pane" width="100%">

## Configuration

The file is `~/.config/rex-agent-status/config.toml`. Missing values use the defaults.
List themes with `agent-status themes`.

| Key | Values | Default |
|---|---|---|
| `theme` | `catppuccin-mocha`, `tokyo-night`, `catppuccin-latte`, `tokyo-night-day`, or a user theme | `catppuccin-mocha` |
| `layout` | `auto`, `side`, `stack`, `board` | `auto` |
| `outline` | `neutral`, `state` | `neutral` |
| `surface` | `transparent`, `solid` | `transparent` |
| `scope` | `session`, `all` | `session` |

## Notes

| Topic | Note |
|---|---|
| Agents inside tmux or herdr | An agent that reports status to Rex is listed. Usage (model, tokens, context) shows for Claude, matched by session name. Codex, OpenCode and Pi show usage only when they run directly in a Rex pane. See [docs/debugging.md](docs/debugging.md). |
| Needs Rex | Runs inside [Rex](https://www.superlogical.com/rex/docs) and uses its `rex` command; it does not work in other terminals. |
| OpenCode usage | Needs `sqlite3` on the Rex server's `PATH`; it runs with `-init /dev/null`, so `~/.sqliterc` is ignored. |
| Something wrong? | Run `agent-status doctor --report`, then paste the block into the [bug report](.github/ISSUE_TEMPLATE/bug_report.yml). See [docs/debugging.md](docs/debugging.md) for logs and diagnostics. |
| Phone | A tap selects and expands a card. Jumping from a phone is not supported yet, and it needs the phone's Rex connection to be up. |

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Run `make check` before a pull request.

## License

MIT. See [LICENSE](LICENSE).
