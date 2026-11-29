#!/usr/bin/env node
'use strict';

// The main package carries no binary: it resolves the matching per-platform
// package and hands stdio straight to it, so the pane sees a real TTY.
const PACKAGES = Object.freeze({
  'darwin-arm64': '@nchandar/agent-status-darwin-arm64',
  'darwin-x64': '@nchandar/agent-status-darwin-x64',
  'linux-x64': '@nchandar/agent-status-linux-x64',
  'linux-arm64': '@nchandar/agent-status-linux-arm64',
});

const SUPPORTED = Object.keys(PACKAGES).join(', ');

function packageFor(platform, arch) {
  return PACKAGES[`${platform}-${arch}`] || null;
}

function missingMessage(platform, arch, pkg) {
  return [
    `agent-status: no native binary for ${platform}-${arch} (${pkg} is not installed).`,
    '',
    'The install likely used --omit=optional or disabled optional dependencies.',
    'Reinstall with optional dependencies enabled:',
    '  npm i -g @nchandar/agent-status',
    '  bun add -g @nchandar/agent-status',
    '  pnpm add -g @nchandar/agent-status',
    '',
    'Or install the native binary directly:',
    '  brew install nchandar/tap/agent-status',
    '  curl -fsSL https://raw.githubusercontent.com/nchandar/rex-agent-status/main/install.sh | sh',
    '  https://github.com/nchandar/rex-agent-status/releases',
  ].join('\n');
}

// launch keeps every side effect injectable so tests can prove the mapping,
// the spawn contract and the signal forwarding without a real platform package.
function launch(options) {
  const {
    argv,
    platform,
    arch,
    resolve,
    spawn,
    stdout = (line) => process.stdout.write(`${line}\n`),
    stderr = (line) => process.stderr.write(`${line}\n`),
    onSignal = () => {},
    onExit,
  } = options;

  const pkg = packageFor(platform, arch);
  if (pkg === null) {
    stderr(`agent-status: no prebuilt binary for ${platform}-${arch}. Supported platforms: ${SUPPORTED}.`);
    return onExit(1);
  }

  let binary;
  try {
    binary = resolve(`${pkg}/bin/agent-status`);
  } catch (err) {
    if (err && err.code === 'MODULE_NOT_FOUND') {
      stderr(missingMessage(platform, arch, pkg));
      return onExit(1);
    }
    throw err;
  }

  if (argv[0] === '--print-path') {
    stdout(binary);
    return onExit(0);
  }

  const child = spawn(binary, argv, { stdio: 'inherit' });
  // Forward the terminal signals so Ctrl-C reaches the Go process, not just the wrapper.
  for (const signal of ['SIGINT', 'SIGTERM']) {
    onSignal(signal, () => child.kill(signal));
  }
  child.on('error', (err) => {
    stderr(`agent-status: failed to start ${binary}: ${err.message}`);
    onExit(1);
  });
  child.on('exit', (code, signal) => {
    if (signal) {
      onExit(null, signal);
      return;
    }
    onExit(code === null ? 1 : code, null);
  });
  return child;
}

if (require.main === module) {
  launch({
    argv: process.argv.slice(2),
    platform: process.platform,
    arch: process.arch,
    resolve: require.resolve,
    spawn: require('node:child_process').spawn,
    onSignal: (signal, handler) => process.on(signal, handler),
    onExit: (code, signal) => {
      if (signal) {
        process.removeAllListeners(signal);
        process.kill(process.pid, signal);
        return;
      }
      process.exitCode = code;
    },
  });
}

module.exports = { PACKAGES, SUPPORTED, packageFor, launch };
