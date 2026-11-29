# npm packages

`@nchandar/agent-status` is a thin Node launcher (no install script). The native
binary ships in one package per platform as exact-version optional
dependencies: `-darwin-arm64`, `-darwin-x64`, `-linux-x64`, `-linux-arm64`.
The pattern matches @biomejs/biome and @openai/codex, and works under npm,
pnpm 10 and Bun defaults because nothing runs at install time.

## 1. One-time setup (you, not the workflow)

1. Make sure the npm account or org `@nchandar` exists and you can publish to it.
2. Enable 2FA on that account; npm requires it for publishing.
3. Create an automation token with publish rights for `@nchandar`.
4. Add it to the repo as secret `NPM_TOKEN` (Settings, Secrets and variables,
   Actions). The workflow reads only that secret.
5. Keep the repo public: `npm publish --provenance` links the sigstore
   attestation to the public source repo.

Nothing else is manual. The workflow publishes both the platform packages and
the main package.

## 2. Test locally (never publishes)

```sh
make test-npm                           # launcher, generator and metadata tests
./scripts/npm/integration.sh            # real npm, bun and pnpm installs
make check                               # Go gate, unchanged
```

The integration script builds the host binary, makes GoReleaser-shaped archives
for all four platforms, generates `dist/npm`, packs five tarballs and installs
them into temp prefixes. It checks that only the matching platform package is
installed, that `--omit=optional` gives the friendly error, that `--print-path`
points inside the install, and that `render --width 40 --height 12` draws a
frame under a real pty via `script`.

Generate and inspect a package set by hand:

```sh
node scripts/npm/build.mjs --version 0.1.0 --archives dist/release --out dist/npm
npm pack --dry-run dist/npm/agent-status
npm publish --dry-run --access public dist/npm/agent-status
```

`npm publish --dry-run` is the only publish allowed outside CI. Use raw
per-platform binaries with `--binaries DIR` instead of `--archives DIR` when
testing without GoReleaser output.

## 3. README and description

The main package README is generated at build time from the repo root
`README.md`; there is no hand-kept stub in `npm/main/` to drift. Relative
images become `raw.githubusercontent.com` URLs and other relative links become
`github.com/.../blob/main/` URLs, because npm does not resolve repository paths
the way GitHub does. Anchors, absolute URLs and fenced code blocks stay as they
are. Platform packages keep their short README.

The description is one sentence, repeated in one field per file:

| File | Field |
|---|---|
| `npm/main/package.json` | `description` |
| `.goreleaser.yaml` | `brews[].description` |
| GitHub repository About | description |

Change all three together, and keep the keyword list in
`npm/main/package.json` in step with what the tool does.

npm freezes the README and the metadata of a published version: neither the
description nor the README on the npm page can change without publishing a new
version.

## 4. Release flow

1. Push tag `vX.Y.Z`. GoReleaser publishes the GitHub release with
   `agent-status_<version>_<os>_<arch>.tar.gz` and `checksums.txt`.
2. `.github/workflows/npm-publish.yml` runs on `release: published`: it downloads
   the archives, verifies `sha256sum -c checksums.txt`, builds the packages and
   publishes the four platform packages first, then the main package, both with
   `--provenance --access public`.
3. Manual dry run: Actions, npm, Run workflow, enter the tag and keep
   `dry-run` on. It runs `npm publish --dry-run` only.
4. A prerelease version (`X.Y.Z-...`) is published under the `next` dist-tag,
   because npm rejects a prerelease version without an explicit tag.
5. Re-running the workflow for the same tag is safe: packages whose exact
   version already exists are skipped (`npm view` check), so a partial publish
   can be completed without bumping. A published version can never be
   overwritten; fix the contents under a new version.

## 5. Install (users)

```sh
npm i -g @nchandar/agent-status
bun add -g @nchandar/agent-status
pnpm add -g @nchandar/agent-status
```

## 6. Caveats

1. `--omit=optional`, or optional dependencies disabled by policy, installs the
   launcher without a binary. It exits 1 and points at reinstalling, Homebrew,
   the curl script or a GitHub release.
2. A lockfile built on another OS can omit your platform package. Install on
   the target machine, or delete the lockfile entry and reinstall.
3. Node 18 or newer is required for the launcher, on top of the native binary.
4. The launcher adds Node startup time. Measured here: 70 to 80 ms per call on
   an M-series Mac mini with Node 26.
5. A Rex key binding should bypass the launcher and point at the native binary:
   `agent-status --print-path` prints the exact path and exits 0.

## 7. Verified locally (2026-11-29)

- npm 11.20: installs `agent-status` plus only the host platform package, runs,
  `--print-path` inside the prefix, TTY render under `script`.
- Bun 1.4.5: same install shape, only the host platform package; Bun filters the
  optional dependencies by `os` and `cpu`.
- pnpm: not installed on the build machine, so not verified.
- Version stamping of the binary comes from the release slice; the integration
  script reports `version stamped: no` until that lands.
