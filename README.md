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

## Overview

| Part | Meaning |
|---|---|
| Dot and state word | Red blocked, red error, green done, blue working, grey idle. The selected card has a heavy accent border. |
| Name | The session, then the pane title or the window label you set. A title that is empty or only repeats the folder name is dropped. |
| Chip | The harness: Claude orange, Codex green, OpenCode blue, Pi purple. |
| Bar | Context use: green under 60%, yellow under 85%, red at 85% and up. |
| Double click | Jump to that agent's tab on desktop. The phone cannot jump yet. The wheel scrolls without jumping. |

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

   A thin launcher around the same native binary.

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
```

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
| Agents inside tmux or herdr | Only agents running directly in a Rex pane are listed. One started inside another multiplexer reports to that multiplexer, not to Rex. |
| Needs Rex | Runs inside [Rex](https://www.superlogical.com/rex/docs) and uses its `rex` command; it does not work in other terminals. |
| OpenCode usage | Needs `sqlite3` on the Rex server's `PATH`; it runs with `-init /dev/null`, so `~/.sqliterc` is ignored. |
| Something wrong? | Run `agent-status doctor --report`, then paste the block into the [bug report](.github/ISSUE_TEMPLATE/bug_report.yml). See [docs/debugging.md](docs/debugging.md) for logs and diagnostics. |
| Tap on a phone | Not yet: a tap selects and expands the card, but the phone cannot jump. The phone needs its Rex connection to be up; otherwise it is view-only. |

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Run `make check` before a pull request.

## License

MIT. See [LICENSE](LICENSE).
