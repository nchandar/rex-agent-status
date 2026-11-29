'use strict';

const { test } = require('node:test');
const assert = require('node:assert/strict');
const { mkdtempSync, readFileSync } = require('node:fs');
const { tmpdir } = require('node:os');
const path = require('node:path');

const { PLATFORMS, writeArchiveSet } = require('./helpers');

const repoRoot = path.join(__dirname, '..', '..', '..');
const generatorPath = path.join(__dirname, '..', 'build.mjs');
const fixture = readFileSync(path.join(__dirname, 'fixtures', 'README.md'), 'utf8');

async function loadGenerator() {
  return import(generatorPath);
}

test('rewrites relative README targets to GitHub URLs and leaves the rest alone', async () => {
  const { rewriteReadme } = await loadGenerator();
  const out = rewriteReadme(fixture);

  assert.match(
    out,
    /!\[Hero\]\(https:\/\/raw\.githubusercontent\.com\/nchandar\/rex-agent-status\/main\/docs\/assets\/hero\.png\)/,
  );
  assert.match(
    out,
    /\[Short layout\]\(https:\/\/github\.com\/nchandar\/rex-agent-status\/blob\/main\/docs\/rex-lua\.md\)/,
  );
  assert.match(
    out,
    /\[Contributing\]\(https:\/\/github\.com\/nchandar\/rex-agent-status\/blob\/main\/CONTRIBUTING\.md\)/,
  );
  assert.match(
    out,
    /<img src="https:\/\/raw\.githubusercontent\.com\/nchandar\/rex-agent-status\/main\/docs\/assets\/how-it-works\.svg" alt="How it works" width="100%">/,
  );
  assert.match(out, /\[Install\]\(#install\)/);
  assert.match(out, /\[Rex\]\(https:\/\/www\.superlogical\.com\/rex\/docs\)/);
  assert.match(out, /!\[npm\]\(https:\/\/img\.shields\.io\/badge\/npm-cb3837\)/);
  assert.match(out, /\]\(https:\/\/www\.npmjs\.com\/package\/@nchandar\/agent-status\)/);
  assert.match(out, /```md\n!\[Not rewritten\]\(docs\/assets\/hero\.png\)\n\[Not rewritten\]\(docs\/rex-lua\.md\)\n```/);
});

test('generates the main package README from the repo README', async () => {
  const { buildPackages, rewriteReadme } = await loadGenerator();
  const version = '0.0.0-test';
  const archivesDir = mkdtempSync(path.join(tmpdir(), 'agent-status-archives-'));
  writeArchiveSet(archivesDir, version);
  const outDir = path.join(mkdtempSync(path.join(tmpdir(), 'agent-status-out-')), 'npm');
  buildPackages({ version, archivesDir, outDir, repoRoot });

  const generated = readFileSync(path.join(outDir, 'agent-status', 'README.md'), 'utf8');
  assert.equal(generated, rewriteReadme(readFileSync(path.join(repoRoot, 'README.md'), 'utf8')));
  assert.equal(generated.includes('Thin launcher for the native'), false, 'the hand-kept stub is gone');
});

test('keeps the short platform README', async () => {
  const { buildPackages } = await loadGenerator();
  const version = '0.0.0-test';
  const archivesDir = mkdtempSync(path.join(tmpdir(), 'agent-status-archives-'));
  writeArchiveSet(archivesDir, version);
  const outDir = path.join(mkdtempSync(path.join(tmpdir(), 'agent-status-out-')), 'npm');
  buildPackages({ version, archivesDir, outDir, repoRoot });
  for (const platform of PLATFORMS) {
    const readme = readFileSync(path.join(outDir, `agent-status-${platform.key}`, 'README.md'), 'utf8');
    assert.match(readme, new RegExp(`Native \`agent-status\` binary for ${platform.os} ${platform.arch}`));
  }
});
