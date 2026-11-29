# Release

The pipeline is local-only until the user does the one-time setup and pushes a
tag. Nothing here creates repos, secrets or releases by itself.

## What the user does once

1. Create the GitHub repository `nchandar/homebrew-tap` with an empty `Formula/` directory.
2. Create a fine-grained token for that repository with Contents read and write, and add it as the Actions secret `HOMEBREW_TAP_GITHUB_TOKEN` in `nchandar/rex-agent-status`.
3. Add the Actions secret `NPM_TOKEN` with publish rights for the `@nchandar` scope; the npm workflow uses it.
4. Push `main`.
5. Tag and push the first release:

   ```sh
   git tag -a v0.1.0 -m "v0.1.0"
   git push origin main v0.1.0
   ```

## What the workflow does

`.github/workflows/release.yml` runs on any `v*` tag:

1. Checks out the tag with full history and runs `make check`.
2. Builds with the pinned GoReleaser and uploads the four `agent-status_<version>_<os>_<arch>.tar.gz` archives and `checksums.txt` to the GitHub release.
3. Commits `Formula/agent-status.rb` to `nchandar/homebrew-tap` using `HOMEBREW_TAP_GITHUB_TOKEN`.
4. Attests `dist/*.tar.gz` and `dist/checksums.txt` with `actions/attest-build-provenance`.

The npm workflow publishes the `@nchandar/agent-status` packages from the same tag.

## One description, one README

The main npm README is generated at build time from the repo root `README.md`,
so the npm page shows the same content as GitHub, with relative images and links
rewritten to absolute GitHub URLs. Platform packages keep their short README.

The description is one sentence with one field per file:

| File | Field |
|---|---|
| `.goreleaser.yaml` | `brews[].description` and the release header |
| `npm/main/package.json` | `description` |
| GitHub repository About | description |

Change all three together.

The release body comes from `release.header` and `release.footer` in
`.goreleaser.yaml`: what the tool is, the four install commands, how to verify
the checksums. The changelog stays grouped by conventional type (features,
fixes, others), with merge, docs, test and chore commits filtered out.

npm freezes the README and the metadata of a published version, so a README or
description fix only reaches the npm page with the next version.

## Verify a release

```sh
shasum -a 256 -c checksums.txt
gh attestation verify agent-status_0.1.0_darwin_arm64.tar.gz --repo nchandar/rex-agent-status
brew install nchandar/tap/agent-status && agent-status version
VERSION=0.1.0 sh install.sh
```

## Roll back

1. Delete the GitHub release: `gh release delete v0.1.0 --yes` (or delete the draft before publishing).
2. Delete the tag locally and on the remote: `git tag -d v0.1.0` and `git push origin :refs/tags/v0.1.0`.
3. Revert the formula commit in `nchandar/homebrew-tap` if it was pushed.

Never reuse a published tag; ship the fix as a new version.

## Notes

- GoReleaser v2.20 marks the `brews` section as deprecated. The formula stays because Homebrew casks are not supported on Linux. Migrate to `homebrew_casks` before GoReleaser v3.
- `make release-snapshot` builds the same artifacts under `dist/` without publishing; `scripts/release/test-install.sh` exercises `install.sh` against them.
