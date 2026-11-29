'use strict';

const { createHash } = require('node:crypto');
const { mkdirSync, writeFileSync } = require('node:fs');
const { join } = require('node:path');
const { gzipSync } = require('node:zlib');

const PLATFORMS = [
  { key: 'darwin-arm64', os: 'darwin', arch: 'arm64', goArch: 'arm64' },
  { key: 'darwin-x64', os: 'darwin', arch: 'x64', goArch: 'amd64' },
  { key: 'linux-x64', os: 'linux', arch: 'x64', goArch: 'amd64' },
  { key: 'linux-arm64', os: 'linux', arch: 'arm64', goArch: 'arm64' },
];

function tarHeader(name, size, mode) {
  const header = Buffer.alloc(512);
  header.write(name, 0, 100, 'utf8');
  header.write(`${mode.toString(8).padStart(7, '0')}\0`, 100, 'utf8');
  header.write('0000000\0', 108, 'utf8');
  header.write('0000000\0', 116, 'utf8');
  header.write(`${size.toString(8).padStart(11, '0')}\0`, 124, 'utf8');
  header.write('00000000000\0', 136, 'utf8');
  header.fill(' ', 148, 156);
  header.write('0', 156, 'utf8');
  header.write('ustar\0', 257, 'utf8');
  header.write('00', 263, 'utf8');
  let sum = 0;
  for (const byte of header) sum += byte;
  header.write(`${sum.toString(8).padStart(6, '0')}\0 `, 148, 'utf8');
  return header;
}

function makeTarGz(files) {
  const parts = [];
  for (const file of files) {
    const data = Buffer.from(file.data);
    parts.push(
      tarHeader(file.name, data.length, file.mode === undefined ? 0o644 : file.mode),
      data,
      Buffer.alloc((512 - (data.length % 512)) % 512),
    );
  }
  parts.push(Buffer.alloc(1024));
  return gzipSync(Buffer.concat(parts));
}

function sha256(buffer) {
  return createHash('sha256').update(buffer).digest('hex');
}

// writeArchiveSet lays out what GoReleaser publishes: one tar.gz per platform
// plus checksums.txt, so the generator tests exercise the real input shape.
function writeArchiveSet(dir, version, options = {}) {
  mkdirSync(dir, { recursive: true });
  const platforms = options.platforms || PLATFORMS;
  const binary = options.binary || Buffer.from('#!/bin/sh\necho fake agent-status\n');
  const lines = [];
  for (const platform of platforms) {
    const name = `agent-status_${version}_${platform.os}_${platform.goArch}.tar.gz`;
    const archive = makeTarGz([
      { name: 'agent-status', data: binary, mode: 0o755 },
      { name: 'LICENSE', data: 'MIT License\n' },
      { name: 'README.md', data: '# agent-status\n' },
    ]);
    writeFileSync(join(dir, name), archive);
    lines.push(`${sha256(archive)}  ${name}`);
  }
  if (options.checksums !== false) {
    writeFileSync(join(dir, 'checksums.txt'), `${lines.join('\n')}\n`);
  }
  return { platforms, lines };
}

module.exports = { PLATFORMS, makeTarGz, sha256, writeArchiveSet };
