'use strict';

const { test } = require('node:test');
const assert = require('node:assert/strict');
const { spawnSync } = require('node:child_process');
const { chmodSync, existsSync, mkdtempSync, readFileSync, statSync, writeFileSync } = require('node:fs');
const { tmpdir } = require('node:os');
const path = require('node:path');

const { PLATFORMS, writeArchiveSet } = require('./helpers');

const repoRoot = path.join(__dirname, '..', '..', '..');
const generatorPath = path.join(__dirname, '..', 'build.mjs');

async function loadGenerator() {
  return import(generatorPath);
}

function tempDir(prefix) {
  return mkdtempSync(path.join(tmpdir(), prefix));
}

function readJSON(file) {
  return JSON.parse(readFileSync(file, 'utf8'));
}

function generated(outDir, name) {
  return readJSON(path.join(outDir, name, 'package.json'));
}

test('rejects hostile version strings before writing anything', async () => {
  const { buildPackages } = await loadGenerator();
  const hostile = [
    '../1.0.0',
    '1.0.0/../../escape',
    'v1.0.0',
    '1.0.0 ',
    '1.0.0\n2.0.0',
    '1.0.0; rm -rf /',
    'latest',
    '',
    '1.0',
    '01.0.0',
    '-1.0.0',
  ];
  for (const version of hostile) {
    assert.throws(
      () => buildPackages({ version, binariesDir: tempDir('agent-status-bin-'), repoRoot }),
      /version/i,
      `expected ${JSON.stringify(version)} to be rejected`,
    );
  }
});

test('builds main and four platform packages from release archives', async () => {
  const { buildPackages } = await loadGenerator();
  const version = '0.0.0-test';
  const archivesDir = tempDir('agent-status-archives-');
  writeArchiveSet(archivesDir, version);
  const outDir = path.join(tempDir('agent-status-out-'), 'npm');

  const manifest = buildPackages({ version, archivesDir, outDir, repoRoot });

  assert.equal(manifest.version, version);
  assert.deepEqual(
    manifest.packages.map((pkg) => pkg.name).sort(),
    [
      '@nchandar/agent-status',
      '@nchandar/agent-status-darwin-arm64',
      '@nchandar/agent-status-darwin-x64',
      '@nchandar/agent-status-linux-arm64',
      '@nchandar/agent-status-linux-x64',
    ].sort(),
  );

  const main = generated(outDir, 'agent-status');
  assert.equal(main.name, '@nchandar/agent-status');
  assert.equal(main.version, version);
  assert.equal(main.license, 'MIT');
  assert.deepEqual(main.bin, { 'agent-status': 'bin/agent-status.js' });
  assert.equal(main.engines.node, '>=18');
  assert.deepEqual(main.publishConfig, { access: 'public' });
  assert.equal(main.repository.url, 'git+https://github.com/nchandar/rex-agent-status.git');
  assert.equal('scripts' in main, false);
  for (const platform of PLATFORMS) {
    assert.equal(main.optionalDependencies[`@nchandar/agent-status-${platform.key}`], version);
  }
  assert.deepEqual(Object.keys(main.optionalDependencies).sort(), PLATFORMS.map((p) => `@nchandar/agent-status-${p.key}`).sort());

  for (const platform of PLATFORMS) {
    const dir = `agent-status-${platform.key}`;
    const pkg = generated(outDir, dir);
    assert.equal(pkg.name, `@nchandar/agent-status-${platform.key}`);
    assert.equal(pkg.version, version);
    assert.deepEqual(pkg.os, [platform.os]);
    assert.deepEqual(pkg.cpu, [platform.arch]);
    assert.equal(pkg.license, 'MIT');
    assert.equal('scripts' in pkg, false, 'platform package must not run install scripts');
    assert.equal('bin' in pkg, false, 'platform package must not claim the global bin');

    const binary = path.join(outDir, dir, 'bin', 'agent-status');
    assert.ok(existsSync(binary), `${binary} exists`);
    assert.equal(statSync(binary).mode & 0o777, 0o755);
    assert.ok(existsSync(path.join(outDir, dir, 'README.md')));
    assert.ok(existsSync(path.join(outDir, dir, 'LICENSE')));
  }
  assert.equal(statSync(path.join(outDir, 'agent-status', 'bin', 'agent-status.js')).mode & 0o777, 0o755);
});

test('fails loudly when a release archive is missing', async () => {
  const { buildPackages } = await loadGenerator();
  const version = '1.2.3';
  const archivesDir = tempDir('agent-status-archives-');
  writeArchiveSet(archivesDir, version, { platforms: PLATFORMS.slice(0, 3) });
  assert.throws(
    () => buildPackages({ version, archivesDir, outDir: path.join(tempDir('agent-status-out-'), 'npm'), repoRoot }),
    /agent-status_1\.2\.3_linux_arm64\.tar\.gz/,
  );
  assert.equal(existsSync(path.join(archivesDir, 'agent-status_1.2.3_linux_arm64.tar.gz')), false);
});

test('fails loudly on a checksum mismatch', async () => {
  const { buildPackages } = await loadGenerator();
  const version = '1.2.3';
  const archivesDir = tempDir('agent-status-archives-');
  writeArchiveSet(archivesDir, version);
  const checksums = readFileSync(path.join(archivesDir, 'checksums.txt'), 'utf8');
  writeFileSync(
    path.join(archivesDir, 'checksums.txt'),
    checksums.replace(/^[0-9a-f]{64}/m, '0'.repeat(64)),
  );
  assert.throws(
    () => buildPackages({ version, archivesDir, outDir: path.join(tempDir('agent-status-out-'), 'npm'), repoRoot }),
    /checksum/i,
  );
});

test('builds from raw per-platform binaries', async () => {
  const { buildPackages } = await loadGenerator();
  const version = '0.0.0-test';
  const binariesDir = tempDir('agent-status-binaries-');
  for (const platform of PLATFORMS) {
    const file = path.join(binariesDir, `agent-status_${platform.os}_${platform.arch}`);
    writeFileSync(file, '#!/bin/sh\necho raw\n');
    chmodSync(file, 0o755);
  }
  const outDir = path.join(tempDir('agent-status-out-'), 'npm');
  buildPackages({ version, binariesDir, outDir, repoRoot });
  assert.equal(readFileSync(path.join(outDir, 'agent-status-linux-x64', 'bin', 'agent-status'), 'utf8'), '#!/bin/sh\necho raw\n');
});

test('npm pack --dry-run includes exactly the intended files', async () => {
  const { buildPackages } = await loadGenerator();
  const version = '0.0.0-test';
  const archivesDir = tempDir('agent-status-archives-');
  writeArchiveSet(archivesDir, version);
  const outDir = path.join(tempDir('agent-status-out-'), 'npm');
  buildPackages({ version, archivesDir, outDir, repoRoot });

  const packs = {
    'agent-status': ['LICENSE', 'README.md', 'bin/agent-status.js', 'package.json'],
    'agent-status-darwin-arm64': ['LICENSE', 'README.md', 'bin/agent-status', 'package.json'],
  };
  for (const [dir, want] of Object.entries(packs)) {
    const result = spawnSync('npm', ['pack', '--dry-run', '--json'], { cwd: path.join(outDir, dir), encoding: 'utf8' });
    assert.equal(result.status, 0, result.stderr);
    const files = JSON.parse(result.stdout)[0].files.map((file) => file.path).sort();
    assert.deepEqual(files, [...want].sort(), `${dir} packed files`);
  }
});

test('rejects a version whose pins cannot all match', async () => {
  const { buildPackages } = await loadGenerator();
  const archivesDir = tempDir('agent-status-archives-');
  writeArchiveSet(archivesDir, '1.2.3');
  // The request asks for another version, so no archive can satisfy the pins.
  assert.throws(
    () => buildPackages({ version: '1.2.4', archivesDir, outDir: path.join(tempDir('agent-status-out-'), 'npm'), repoRoot }),
    /agent-status_1\.2\.4_darwin_arm64\.tar\.gz/,
  );
});

test('refuses to clean the filesystem root as its output', async () => {
  const { buildPackages } = await loadGenerator();
  assert.throws(
    () => buildPackages({ version: '1.2.3', binariesDir: tempDir('agent-status-binaries-'), outDir: '/', repoRoot }),
    /refusing to clean/,
  );
});
