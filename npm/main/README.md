# @nchandar/agent-status

Thin launcher for the native `agent-status` binary. The matching binary ships as
an optional dependency for darwin-arm64, darwin-x64, linux-x64 and linux-arm64.

```sh
npm i -g @nchandar/agent-status
bun add -g @nchandar/agent-status
pnpm add -g @nchandar/agent-status
```

`agent-status --print-path` prints the resolved native binary, which is useful
for a Rex key binding. Docs: https://github.com/nchandar/rex-agent-status
