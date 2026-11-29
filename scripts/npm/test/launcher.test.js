'use strict';

const { test } = require('node:test');
const assert = require('node:assert/strict');
const { EventEmitter } = require('node:events');
const path = require('node:path');

const launcherPath = path.join(__dirname, '..', '..', '..', 'npm', 'main', 'bin', 'agent-status.js');
const launcher = require(launcherPath);

const SUPPORTED = {
  'darwin-arm64': '@nchandar/agent-status-darwin-arm64',
  'darwin-x64': '@nchandar/agent-status-darwin-x64',
  'linux-x64': '@nchandar/agent-status-linux-x64',
  'linux-arm64': '@nchandar/agent-status-linux-arm64',
};

// launch() takes its process-facing seams as arguments so the mapping and the
// spawn contract are testable without a real platform package or child.
function harness(overrides = {}) {
  const events = { stdout: [], stderr: [], signals: [], exits: [], spawns: [] };
  const child = new EventEmitter();
  child.kill = (signal) => events.signals.push(`kill:${signal}`);
  const options = {
    argv: [],
    platform: 'darwin',
    arch: 'arm64',
    resolve: (id) => `/fake/node_modules/${id}`,
    spawn: (bin, argv, opts) => {
      events.spawns.push({ bin, argv, opts });
      return child;
    },
    stdout: (line) => events.stdout.push(line),
    stderr: (line) => events.stderr.push(line),
    onSignal: (signal, handler) => events.signals.push({ handler, signal }),
    onExit: (code, signal) => events.exits.push({ code, signal }),
    ...overrides,
  };
  return { child, events, options };
}

test('maps every supported platform-arch to its package', () => {
  assert.deepEqual(launcher.PACKAGES, SUPPORTED);
  for (const [key, name] of Object.entries(SUPPORTED)) {
    const [platform, arch] = key.split('-');
    assert.equal(launcher.packageFor(platform, arch), name);
  }
});

test('reports an unsupported platform and exits 1 without spawning', () => {
  const { events, options } = harness({ platform: 'win32', arch: 'x64' });
  launcher.launch(options);
  assert.equal(events.spawns.length, 0);
  assert.deepEqual(events.exits, [{ code: 1, signal: undefined }]);
  const text = events.stderr.join('\n');
  assert.match(text, /win32-x64/);
  assert.match(text, /not supported|unsupported|no prebuilt/i);
  assert.match(text, /darwin-arm64/);
});

test('explains a missing platform package, including --omit=optional', () => {
  const missing = new Error('Cannot find module');
  missing.code = 'MODULE_NOT_FOUND';
  const { events, options } = harness({ resolve: () => { throw missing; } });
  launcher.launch(options);
  assert.equal(events.spawns.length, 0);
  assert.deepEqual(events.exits, [{ code: 1, signal: undefined }]);
  const text = events.stderr.join('\n');
  assert.match(text, /darwin-arm64/);
  assert.match(text, /--omit=optional/);
  assert.match(text, /reinstall/i);
  assert.match(text, /brew/i);
  assert.match(text, /curl/i);
  assert.match(text, /releases/);
});

test('rethrows an unexpected resolve failure', () => {
  const { options } = harness({ resolve: () => { throw new Error('disk on fire'); } });
  assert.throws(() => launcher.launch(options), /disk on fire/);
});

test('--print-path prints the native binary path and exits 0', () => {
  const { events, options } = harness({ argv: ['--print-path'] });
  launcher.launch(options);
  assert.equal(events.spawns.length, 0);
  assert.deepEqual(events.stdout, ['/fake/node_modules/@nchandar/agent-status-darwin-arm64/bin/agent-status']);
  assert.deepEqual(events.exits, [{ code: 0, signal: undefined }]);
});

test('spawns the native binary with inherited stdio and forwards args', () => {
  const { child, events, options } = harness({ argv: ['render', '--width', '40'] });
  launcher.launch(options);
  assert.equal(events.spawns.length, 1);
  assert.deepEqual(events.spawns[0], {
    bin: '/fake/node_modules/@nchandar/agent-status-darwin-arm64/bin/agent-status',
    argv: ['render', '--width', '40'],
    opts: { stdio: 'inherit' },
  });
  child.emit('exit', 0, null);
  assert.deepEqual(events.exits, [{ code: 0, signal: null }]);
});

test('exits with the child status', () => {
  const { child, events, options } = harness();
  launcher.launch(options);
  child.emit('exit', 3, null);
  assert.deepEqual(events.exits, [{ code: 3, signal: null }]);
});

test('re-raises the child signal instead of inventing an exit code', () => {
  const { child, events, options } = harness();
  launcher.launch(options);
  child.emit('exit', null, 'SIGTERM');
  assert.deepEqual(events.exits, [{ code: null, signal: 'SIGTERM' }]);
});

test('forwards SIGINT and SIGTERM to the child', () => {
  const { events, options } = harness();
  launcher.launch(options);
  const handlers = new Map(
    events.signals.filter((entry) => typeof entry === 'object').map((entry) => [entry.signal, entry.handler]),
  );
  assert.deepEqual([...handlers.keys()].sort(), ['SIGINT', 'SIGTERM']);
  handlers.get('SIGINT')();
  handlers.get('SIGTERM')();
  assert.deepEqual(events.signals.filter((entry) => typeof entry === 'string'), ['kill:SIGINT', 'kill:SIGTERM']);
});

test('reports a spawn failure and exits 1', () => {
  const { child, events, options } = harness();
  launcher.launch(options);
  child.emit('error', new Error('spawn EACCES'));
  assert.deepEqual(events.exits, [{ code: 1, signal: undefined }]);
  assert.match(events.stderr.join('\n'), /failed to start.*EACCES/);
});
