# Rex Lua action

`agent-status` is idempotent, so one key binding can open, focus or close the
pane. A session never gets a second pane: when a block labelled `agent-status`
already exists, `open` and `toggle` focus it.

## Before it works

- `agent-status` must be installed on the machine that runs the Rex server. The
  server does not inherit your shell's `PATH`, so set `BIN` below to the
  binary's absolute path (`command -v agent-status` prints it).
- Rex needs the custom action below in `~/.config/rex/init.lua`. Actions do not
  run from a `rex.on` handler, and a key binding only works after the action is
  defined.
- Run `rex config reload` after editing the file.

## The action

```lua
-- ~/.config/rex/init.lua

-- The Rex server starts programs without your shell's PATH; use the absolute path.
local AGENT_STATUS = "/opt/homebrew/bin/agent-status"

-- rex.exec runs in the server, which has no REX_BLOCK, so pass the focused
-- pane explicitly. Rex sets REX_BLOCK in a pane terminal, and the CLI uses it
-- to pick the session and the split anchor.
local function agent_status(ctx, verb, flag)
	if not ctx.block_id then
		rex.log("warn", "agent-status: no focused pane")
		return nil
	end
	local r, err = rex.exec({ AGENT_STATUS, verb, flag }, {
		env = { REX_BLOCK = ctx.block_id },
		timeout = 10,
	})
	if not r then
		error(err, 0)
	end
	if not r.ok then
		error(r.stderr ~= "" and r.stderr or ("agent-status exited " .. r.code), 0)
	end
end

rex.action({
	name = "agent_status_toggle",
	title = "Toggle Agent Status",
	description = "Open, focus or close the agent-status pane for this session",
	category = "Agent Status",
	keywords = "agents status pane split",
	run = function(ctx)
		return agent_status(ctx, "toggle", "--pane")
	end,
})

rex.bind("ctrl+alt+a", "agent_status_toggle")
```

`ctrl+alt+a` is free if nothing else in your file binds it; check with
`rex keymap`. Changing the key is safe, the action name is what matters.

## Variants

Bind more actions by copying the block and changing the verb or the placement
flag. `--pane` splits beside the current pane; `--tab` opens a new tab.

```lua
rex.action({
	name = "agent_status_open_tab",
	title = "Open Agent Status Tab",
	category = "Agent Status",
	run = function(ctx)
		return agent_status(ctx, "open", "--tab")
	end,
})
rex.bind("ctrl+alt+shift+a", "agent_status_open_tab")
```

The verbs are `open`, `close` and `toggle`. `close` takes no placement flag.
Calling `open` twice focuses the pane; `close` on a missing pane exits 0.

## From the command line

The same commands work in a pane's shell, where Rex already sets `REX_BLOCK`:

```sh
agent-status              # open --pane, focuses an existing pane
agent-status open --pane
agent-status open --tab
agent-status toggle --pane
agent-status close
```

From a dev-kit worker tab (a window labelled `<task-id> · <cli>` or a process
with `DEVKIT_DEPTH` set), opening refuses with exit status 3 so the UI pane is
never created inside another agent's tab. Closing and toggling an existing pane
still work.
