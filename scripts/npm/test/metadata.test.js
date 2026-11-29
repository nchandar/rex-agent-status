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

const goreleaserConfig = readFileSync(path.join(repoRoot, '.goreleaser.yaml'), 'utf8');

test('the Homebrew formula uses the same description', () => {
  const formula = goreleaserConfig.slice(goreleaserConfig.indexOf('\nbrews:'));
  assert.match(formula, new RegExp(`^ {4}description: ${DESCRIPTION.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')}$`, 'm'));
  assert.match(formula, /^ {4}homepage: https:\/\/github\.com\/nchandar\/rex-agent-status$/m);
  assert.match(formula, /^ {4}license: MIT$/m);
});

test('the release body explains the tool, the four installs and checksum verification', () => {
  const header = /^ {2}header: \|\n([\s\S]*?)^ {2}footer: \|/m.exec(goreleaserConfig);
  assert.ok(header, 'release.header is a literal block');
  assert.match(header[1], /^ {4}```sh$/m);
  for (const command of [
    'brew install nchandar/tap/agent-status',
    'npm i -g @nchandar/agent-status',
    'curl -fsSL https://raw.githubusercontent.com/nchandar/rex-agent-status/main/install.sh | sh',
    'go install github.com/nchandar/rex-agent-status/cmd/agent-status@latest',
  ]) {
    assert.ok(header[1].includes(command), `header lists ${command}`);
  }
  assert.match(header[1], /https:\/\/github\.com\/nchandar\/rex-agent-status#readme/);

  const footer = /^ {2}footer: \|\n([\s\S]*?)^\w/m.exec(goreleaserConfig);
  assert.ok(footer, 'release.footer is a literal block');
  assert.ok(footer[1].includes('shasum -a 256 -c checksums.txt'), 'footer shows the checksum command');
});

test('the changelog groups feat, fix and the rest and keeps dropping noise', () => {
  const changelog = goreleaserConfig.slice(goreleaserConfig.indexOf('\nchangelog:'));
  assert.match(changelog, /^ {4}- title: Features\n {6}regexp: '\^feat/m);
  assert.match(changelog, /^ {4}- title: Fixes\n {6}regexp: '\^fix/m);
  assert.match(changelog, /^ {4}- title: Others\n {6}regexp: '\^\.\*'/m);
  assert.ok(changelog.includes('"^docs:"'), 'docs commits stay out');
  assert.ok(changelog.includes('"^Merge pull request"'), 'merge commits stay out');
});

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
