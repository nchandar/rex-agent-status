#!/usr/bin/env node
// Builds the npm packages from GoReleaser archives (or raw per-platform
// binaries) into dist/npm: one launcher package plus one package per platform.
import { createHash } from 'node:crypto';
import {
  chmodSync,
  copyFileSync,
  existsSync,
  mkdirSync,
  readFileSync,
  rmSync,
  writeFileSync,
} from 'node:fs';
import { basename, dirname, join, resolve as resolvePath } from 'node:path';
import { fileURLToPath } from 'node:url';
import { gunzipSync } from 'node:zlib';

export const PLATFORMS = Object.freeze([
  { key: 'darwin-arm64', os: 'darwin', arch: 'arm64', goArch: 'arm64' },
  { key: 'darwin-x64', os: 'darwin', arch: 'x64', goArch: 'amd64' },
  { key: 'linux-x64', os: 'linux', arch: 'x64', goArch: 'amd64' },
  { key: 'linux-arm64', os: 'linux', arch: 'arm64', goArch: 'arm64' },
]);

// GoReleaser names archives by GOARCH (amd64), while npm's cpu field says x64.
const archiveFile = (version, p) => `agent-status_${version}_${p.os}_${p.goArch}.tar.gz`;

const REPO_ROOT = join(dirname(fileURLToPath(import.meta.url)), '..', '..');
const TEMPLATES = join(REPO_ROOT, 'npm');
const RAW_BASE = 'https://raw.githubusercontent.com/nchandar/rex-agent-status/main/';
const BLOB_BASE = 'https://github.com/nchandar/rex-agent-status/blob/main/';
const VERSION_RE =
  /^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(?:-[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?(?:\+[0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*)?$/;

// The version lands in package.json, npm pins and file names, so reject
// anything that is not a plain semver before it reaches a path or a shell.
export function assertVersion(version) {
  if (typeof version !== 'string' || version.length > 128 || !VERSION_RE.test(version)) {
    throw new Error(
      `invalid npm version ${JSON.stringify(version)}: want MAJOR.MINOR.PATCH with an optional prerelease or build suffix`,
    );
  }
  return version;
}

function fail(message) {
  throw new Error(message);
}

function sha256(file) {
  return createHash('sha256').update(readFileSync(file)).digest('hex');
}

function parseChecksums(text) {
  const sums = new Map();
  for (const line of text.split('\n')) {
    const match = /^([0-9a-fA-F]{64})\s+\*?(.+)$/.exec(line.trim());
    if (match) {
      sums.set(basename(match[2]), match[1].toLowerCase());
    }
  }
  return sums;
}

function verifyArchive(file, checksums) {
  if (checksums === null) {
    return;
  }
  const want = checksums.get(basename(file));
  if (want === undefined) {
    fail(`checksums.txt has no entry for ${basename(file)}`);
  }
  const got = sha256(file);
  if (got !== want) {
    fail(`checksum mismatch for ${basename(file)}: want ${want}, got ${got}`);
  }
}

function tarString(header, offset, length) {
  const value = header.subarray(offset, offset + length);
  const end = value.indexOf(0);
  return value.subarray(0, end === -1 ? value.length : end).toString('utf8');
}

// GoReleaser writes plain ustar archives with short names, so a 40-line reader
// beats shelling out to tar on every platform.
export function readArchiveBinary(file) {
  const tar = gunzipSync(readFileSync(file));
  let offset = 0;
  while (offset + 512 <= tar.length) {
    const header = tar.subarray(offset, offset + 512);
    if (header.every((byte) => byte === 0)) {
      break;
    }
    const name = tarString(header, 0, 100);
    const prefix = tarString(header, 345, 155);
    const sizeField = tarString(header, 124, 12).trim();
    const size = sizeField === '' ? 0 : parseInt(sizeField, 8);
    if (!Number.isFinite(size) || size < 0) {
      fail(`bad tar entry size in ${basename(file)}`);
    }
    const type = String.fromCharCode(header[156]);
    const entry = prefix === '' ? name : `${prefix}/${name}`;
    const dataStart = offset + 512;
    if ((type === '0' || type === '\0') && basename(entry) === 'agent-status') {
      return tar.subarray(dataStart, dataStart + size);
    }
    offset = dataStart + Math.ceil(size / 512) * 512;
  }
  return fail(`no agent-status binary inside ${basename(file)}`);
}

function platformBinary({ version, platform, archivesDir, binariesDir, checksums }) {
  const archiveName = archiveFile(version, platform);
  if (archivesDir !== undefined) {
    const archive = join(archivesDir, archiveName);
    if (!existsSync(archive)) {
      fail(`missing release archive ${archiveName} in ${archivesDir}`);
    }
    verifyArchive(archive, checksums);
    return readArchiveBinary(archive);
  }
  const raw = rawBinaryPath({ platform, binariesDir });
  return readFileSync(raw);
}

function rawBinaryPath({ platform, binariesDir }) {
  const candidates = [
    join(binariesDir, `agent-status_${platform.os}_${platform.arch}`),
    join(binariesDir, `agent-status-${platform.os}-${platform.arch}`),
  ];
  const raw = candidates.find((candidate) => existsSync(candidate));
  if (raw === undefined) {
    fail(`missing raw binary ${basename(candidates[0])} in ${binariesDir}`);
  }
  return raw;
}

// Check every input before the output directory is cleaned, so a bad archive
// set leaves the previous dist untouched.
function preflight({ version, archivesDir, binariesDir, checksums }) {
  for (const platform of PLATFORMS) {
    if (archivesDir !== undefined) {
      const archive = join(archivesDir, archiveFile(version, platform));
      if (!existsSync(archive)) {
        fail(`missing release archive ${basename(archive)} in ${archivesDir}`);
      }
      verifyArchive(archive, checksums);
    } else {
      rawBinaryPath({ platform, binariesDir });
    }
  }
}

function fillTemplate(text, values) {
  let out = text;
  for (const [token, value] of Object.entries(values)) {
    out = out.split(token).join(value);
  }
  return out;
}

function writeJSON(file, value) {
  writeFileSync(file, `${JSON.stringify(value, null, 2)}\n`);
}

function isRelative(target) {
  return !/^[a-z][a-z0-9+.-]*:/i.test(target) && !target.startsWith('//') && !target.startsWith('#');
}

// GitHub renders relative links and images in a README, npm does not, so the
// published copy points at raw files and blob pages on main instead.
export function rewriteReadme(markdown) {
  let fence = null;
  return markdown
    .split('\n')
    .map((line) => {
      const delimiter = /^\s{0,3}(`{3,}|~{3,})/.exec(line);
      if (fence !== null) {
        if (delimiter !== null && delimiter[1][0] === fence[0] && delimiter[1].length >= fence.length) {
          fence = null;
        }
        return line;
      }
      if (delimiter !== null) {
        fence = delimiter[1];
        return line;
      }
      const withImages = line.replace(/<img\b[^>]*>/gi, (tag) =>
        tag.replace(/(\bsrc\s*=\s*)(?:"([^"]*)"|'([^']*)')/i, (attr, prefix, double, single) => {
          const target = double === undefined ? single : double;
          return isRelative(target) ? `${prefix}"${RAW_BASE}${target.replace(/^\.?\//, '')}"` : attr;
        }),
      );
      return withImages.replace(/(!?)\[([^\]]*)\]\(([^)\s]+)(\s+"[^"]*")?\)/g, (match, mark, text, target, title) => {
        if (!isRelative(target)) {
          return match;
        }
        const base = mark === '!' ? RAW_BASE : BLOB_BASE;
        return `${mark}[${text}](${base}${target.replace(/^\.?\//, '')}${title || ''})`;
      });
    })
    .join('\n');
}

export function buildPackages({ version, archivesDir, binariesDir, outDir, repoRoot = REPO_ROOT }) {
  assertVersion(version);
  if ((archivesDir === undefined) === (binariesDir === undefined)) {
    fail('pass exactly one of archivesDir or binariesDir');
  }
  const output = resolvePath(outDir === undefined ? join(repoRoot, 'dist', 'npm') : outDir);
  if (output === resolvePath(repoRoot) || dirname(output) === output) {
    fail(`refusing to clean ${output} as the npm output directory`);
  }

  const license = join(repoRoot, 'LICENSE');
  if (!existsSync(license)) {
    fail(`missing LICENSE at ${license}`);
  }
  const readmeSource = join(repoRoot, 'README.md');
  if (!existsSync(readmeSource)) {
    fail(`missing README at ${readmeSource}`);
  }
  const readme = rewriteReadme(readFileSync(readmeSource, 'utf8'));

  let checksums = null;
  if (archivesDir !== undefined) {
    const checksumsFile = join(archivesDir, 'checksums.txt');
    if (existsSync(checksumsFile)) {
      checksums = parseChecksums(readFileSync(checksumsFile, 'utf8'));
    }
  }
  preflight({ version, archivesDir, binariesDir, checksums });

  rmSync(output, { recursive: true, force: true });
  mkdirSync(output, { recursive: true });

  const packages = [];

  for (const platform of PLATFORMS) {
    const dir = `agent-status-${platform.key}`;
    const pkgDir = join(output, dir);
    mkdirSync(join(pkgDir, 'bin'), { recursive: true });

    const manifest = JSON.parse(
      fillTemplate(readFileSync(join(TEMPLATES, 'platform', 'package.json'), 'utf8'), {
        __PLATFORM__: platform.key,
        __OS__: platform.os,
        __CPU__: platform.arch,
        __VERSION__: version,
      }),
    );
    writeJSON(join(pkgDir, 'package.json'), manifest);

    const readme = fillTemplate(readFileSync(join(TEMPLATES, 'platform', 'README.md'), 'utf8'), {
      __PLATFORM__: platform.key,
      __OS__: platform.os,
      __CPU__: platform.arch,
    });
    writeFileSync(join(pkgDir, 'README.md'), readme);
    copyFileSync(license, join(pkgDir, 'LICENSE'));

    const binary = join(pkgDir, 'bin', 'agent-status');
    writeFileSync(binary, platformBinary({ version, platform, archivesDir, binariesDir, checksums }));
    chmodSync(binary, 0o755);

    packages.push({ name: manifest.name, version: manifest.version, dir: pkgDir });
  }

  const mainDir = join(output, 'agent-status');
  mkdirSync(join(mainDir, 'bin'), { recursive: true });
  const main = JSON.parse(
    fillTemplate(readFileSync(join(TEMPLATES, 'main', 'package.json'), 'utf8'), { __VERSION__: version }),
  );
  // Every pin must equal the main version or npm would install a mixed set.
  for (const [name, pin] of Object.entries(main.optionalDependencies)) {
    if (pin !== version) {
      fail(`optional dependency ${name} pinned to ${pin}, want ${version}`);
    }
  }
  writeJSON(join(mainDir, 'package.json'), main);
  writeFileSync(join(mainDir, 'README.md'), readme);
  copyFileSync(license, join(mainDir, 'LICENSE'));
  copyFileSync(join(TEMPLATES, 'main', 'bin', 'agent-status.js'), join(mainDir, 'bin', 'agent-status.js'));
  chmodSync(join(mainDir, 'bin', 'agent-status.js'), 0o755);
  packages.push({ name: main.name, version: main.version, dir: mainDir });

  return { version, outDir: output, packages };
}

function usage() {
  return [
    'usage: node scripts/npm/build.mjs --version VERSION (--archives DIR | --binaries DIR) [--out DIR]',
    '',
    '  --version   semver for the main package and every platform pin',
    '  --archives  directory of agent-status_<version>_<os>_<arch>.tar.gz and checksums.txt',
    '  --binaries  directory of raw agent-status_<os>_<arch> binaries',
    '  --out       output directory (default dist/npm)',
  ].join('\n');
}

function parseArgs(argv) {
  const options = {};
  for (let i = 0; i < argv.length; i += 1) {
    const arg = argv[i];
    const take = () => {
      if (i + 1 >= argv.length) {
        fail(`${arg} needs a value`);
      }
      i += 1;
      return argv[i];
    };
    switch (arg) {
      case '--version':
        options.version = take();
        break;
      case '--archives':
        options.archivesDir = take();
        break;
      case '--binaries':
        options.binariesDir = take();
        break;
      case '--out':
        options.outDir = take();
        break;
      case '-h':
      case '--help':
        process.stdout.write(`${usage()}\n`);
        process.exit(0);
        break;
      default:
        fail(`unknown argument ${arg}\n${usage()}`);
    }
  }
  if (options.version === undefined) {
    fail(`--version is required\n${usage()}`);
  }
  return options;
}

if (process.argv[1] !== undefined && resolvePath(process.argv[1]) === fileURLToPath(import.meta.url)) {
  try {
    const result = buildPackages(parseArgs(process.argv.slice(2)));
    process.stdout.write(`built ${result.packages.length} packages for ${result.version} in ${result.outDir}\n`);
    for (const pkg of result.packages) {
      process.stdout.write(`  ${pkg.name}@${pkg.version}  ${pkg.dir}\n`);
    }
  } catch (err) {
    process.stderr.write(`build.mjs: ${err.message}\n`);
    process.exit(1);
  }
}
