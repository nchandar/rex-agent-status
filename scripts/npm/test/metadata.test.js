'use strict';

const { test } = require('node:test');
const assert = require('node:assert/strict');
const { mkdtempSync, readFileSync } = require('node:fs');
const { tmpdir } = require('node:os');
const path = require('node:path');

const { PLATFORMS, writeArchiveSet } = require('./helpers');

const repoRoot = path.join(__dirname, '..', '..', '..');
const generatorPath = path.join(__dirname, '..', 'build.mjs');

// One sentence, the same on npm, GitHub About and the Homebrew formula.
const DESCRIPTION =
  'A Rex pane that lists your coding agents (Claude Code, Codex, OpenCode, Pi) with state, usage and context, and jumps to any of them.';
const KEYWORDS = [
  'rex',
  'terminal',
  'tui',
  'coding-agents',
  'claude-code',
  'codex',
  'opencode',
  'ai-agents',
  'cli',
  'agent-status',
];

async function loadGenerator() {
  return import(generatorPath);
}

test('the main package carries the one description, keywords and project links', async () => {
  const { buildPackages } = await loadGenerator();
  const version = '0.0.0-test';
  const archivesDir = mkdtempSync(path.join(tmpdir(), 'agent-status-archives-'));
  writeArchiveSet(archivesDir, version);
  const outDir = path.join(mkdtempSync(path.join(tmpdir(), 'agent-status-out-')), 'npm');
  buildPackages({ version, archivesDir, outDir, repoRoot });

  const main = JSON.parse(readFileSync(path.join(outDir, 'agent-status', 'package.json'), 'utf8'));
  assert.equal(main.description, DESCRIPTION);
  assert.deepEqual(main.keywords, KEYWORDS);
  assert.equal(main.homepage, 'https://github.com/nchandar/rex-agent-status');
  assert.equal(main.bugs, 'https://github.com/nchandar/rex-agent-status/issues');
  assert.equal(main.repository.url, 'git+https://github.com/nchandar/rex-agent-status.git');
  assert.equal('directory' in main.repository, false);
});

test('platform packages keep their short description and claim no keywords', async () => {
  const { buildPackages } = await loadGenerator();
  const version = '0.0.0-test';
  const archivesDir = mkdtempSync(path.join(tmpdir(), 'agent-status-archives-'));
  writeArchiveSet(archivesDir, version);
  const outDir = path.join(mkdtempSync(path.join(tmpdir(), 'agent-status-out-')), 'npm');
  buildPackages({ version, archivesDir, outDir, repoRoot });

  for (const platform of PLATFORMS) {
    const pkg = JSON.parse(
      readFileSync(path.join(outDir, `agent-status-${platform.key}`, 'package.json'), 'utf8'),
    );
    assert.equal(
      pkg.description,
      `Native agent-status binary for ${platform.os} ${platform.arch}. Install @nchandar/agent-status instead.`,
    );
    assert.equal('keywords' in pkg, false);
  }
});
