#!/usr/bin/env bash
# End-to-end check of the npm packages with real installs: build the host
# binary, generate the five package dirs, pack them, and install with npm, bun
# and pnpm (pnpm only when present). Everything stays under a temp directory.
set -euo pipefail

cd "$(dirname "$0")/../.."

VERSION="${VERSION:-0.0.0-test}"
WORK="$(mktemp -d "${TMPDIR:-/tmp}/agent-status-npm.XXXXXX")"
KEEP="${KEEP:-0}"
cleanup() {
  if [ "$KEEP" = "1" ]; then
    echo "kept: $WORK"
  else
    rm -rf "$WORK"
  fi
}
trap cleanup EXIT

pass() { printf 'RESULT %-28s %s\n' "$1" "$2"; }
fail() { printf 'RESULT %-28s FAIL %s\n' "$1" "$2"; exit 1; }

# listing prints the package dirs under a scope, sorted, without relying on ls.
listing() {
  local dir="$1" entry out=()
  for entry in "$dir"/*; do
    [ -e "$entry" ] && out+=("$(basename "$entry")")
  done
  if [ "${#out[@]}" -eq 0 ]; then
    return 0
  fi
  printf '%s\n' "${out[@]}" | sort | tr '\n' ' '
}

case "$(uname -s)" in
  Darwin) HOST_OS=darwin ;;
  Linux) HOST_OS=linux ;;
  *) fail host "unsupported host $(uname -s)" ;;
esac
case "$(uname -m)" in
  arm64 | aarch64) HOST_ARCH=arm64 ;;
  x86_64 | amd64) HOST_ARCH=x64 ;;
  *) fail host "unsupported arch $(uname -m)" ;;
esac
HOST="$HOST_OS-$HOST_ARCH"
echo "host: $HOST, version: $VERSION, work: $WORK"

# 1. Host binary. Version stamping is a release-slice concern; when the source
# still has a const version the build is plain and the check says so.
mkdir -p "$WORK/release-stage"
if ! go build -trimpath -ldflags "-X main.version=$VERSION" -o "$WORK/agent-status" ./cmd/agent-status 2>"$WORK/ldflags.err"; then
  go build -trimpath -o "$WORK/agent-status" ./cmd/agent-status
fi
cp "$WORK/agent-status" "$WORK/release-stage/agent-status"
cp LICENSE "$WORK/release-stage/LICENSE"
STAMPED=no
if "$WORK/agent-status" --help | head -n 1 | grep -q "agent-status $VERSION\$"; then
  STAMPED=yes
fi
pass "go-build" "ok, version stamped: $STAMPED"

# 2. Release archives shaped like GoReleaser output for all four platforms.
# Non-host packages reuse the host bytes: only the host binary is ever run.
mkdir -p "$WORK/release"
# GoReleaser names the Intel archives with Go's GOARCH, amd64, not npm's x64.
for platform in darwin_arm64 darwin_amd64 linux_amd64 linux_arm64; do
  os="${platform%_*}"
  arch="${platform#*_}"
  tar -czf "$WORK/release/agent-status_${VERSION}_${os}_${arch}.tar.gz" -C "$WORK/release-stage" agent-status LICENSE
done
(
  cd "$WORK/release"
  shasum -a 256 ./*.tar.gz >checksums.txt
)
pass "release-archives" "4 archives plus checksums.txt"

# 3. Generate the package directories.
node scripts/npm/build.mjs --version "$VERSION" --archives "$WORK/release" --out "$WORK/npm" >"$WORK/generate.log"
test -f "$WORK/npm/agent-status/package.json" || fail generate "missing main package"
pass "generate" "5 packages in $WORK/npm"

# 4. Pack every package so installs resolve local tarballs only.
mkdir -p "$WORK/tgz"
for dir in agent-status-darwin-arm64 agent-status-darwin-x64 agent-status-linux-x64 agent-status-linux-arm64 agent-status; do
  npm pack "$WORK/npm/$dir" --pack-destination "$WORK/tgz" --loglevel=error >/dev/null
done
MAIN_TGZ="$WORK/tgz/nchandar-agent-status-${VERSION}.tgz"
HOST_TGZ="$WORK/tgz/nchandar-agent-status-${HOST}-${VERSION}.tgz"
test -f "$MAIN_TGZ" || fail pack "missing $MAIN_TGZ"
test -f "$HOST_TGZ" || fail pack "missing $HOST_TGZ"
pass "npm-pack" "5 tarballs"

run_binary() {
  local bin="$1"
  local version_cmd="${2:-auto}"
  local out
  if [ "$version_cmd" = "auto" ]; then
    if out="$("$bin" version 2>/dev/null)"; then
      printf '%s\n' "$out"
      return 0
    fi
  fi
  "$bin" --help | head -n 1
}

# 5. npm global install into a temp prefix.
NPM_PREFIX="$WORK/npm-prefix"
npm install -g --prefix "$NPM_PREFIX" "$HOST_TGZ" "$MAIN_TGZ" --loglevel=error >"$WORK/npm-install.log" 2>&1
NPM_MODULES="$NPM_PREFIX/lib/node_modules/@nchandar"
NPM_LISTING="$(listing "$NPM_MODULES")"
[ "$NPM_LISTING" = "agent-status agent-status-$HOST " ] || fail npm-install "unexpected packages: $NPM_LISTING"
pass "npm-install" "only agent-status and agent-status-$HOST installed"
NPM_VERSION="$(run_binary "$NPM_PREFIX/bin/agent-status")"
echo "npm run: $NPM_VERSION"
pass "npm-run" "$NPM_VERSION"

# 6. --print-path points at the platform binary inside the install.
PRINTED="$("$NPM_PREFIX/bin/agent-status" --print-path)"
test -x "$PRINTED" || fail print-path "not executable: $PRINTED"
REAL_PREFIX="$(cd "$NPM_PREFIX" && pwd -P)"
REAL_PRINTED="$(cd "$(dirname "$PRINTED")" && pwd -P)/$(basename "$PRINTED")"
case "$REAL_PRINTED" in
  "$REAL_PREFIX"/*) ;;
  *) fail print-path "outside prefix: $REAL_PRINTED" ;;
esac
pass "print-path" "$PRINTED"

# 7. --omit=optional must fail with the friendly missing-binary message.
NOOPT_PREFIX="$WORK/npm-noopt"
npm install -g --prefix "$NOOPT_PREFIX" "$MAIN_TGZ" --omit=optional --loglevel=error >"$WORK/npm-noopt.log" 2>&1
set +e
NOOPT_OUT="$("$NOOPT_PREFIX/bin/agent-status" --help 2>&1)"
NOOPT_CODE=$?
set -e
[ "$NOOPT_CODE" -eq 1 ] || fail omit-optional "exit $NOOPT_CODE, want 1"
printf '%s\n' "$NOOPT_OUT" | grep -q -- '--omit=optional' || fail omit-optional "message lacks --omit=optional"
printf '%s\n' "$NOOPT_OUT" | grep -q 'brew' || fail omit-optional "message lacks brew fallback"
pass "omit-optional" "exit 1 with the friendly message"

# 8. A real TTY: run under script so the launcher hands the child a pty.
FRAME="$WORK/frame.txt"
if [ "$HOST_OS" = "darwin" ]; then
  script -q /dev/null "$NPM_PREFIX/bin/agent-status" render --width 40 --height 12 >"$FRAME"
else
  script -qec "$NPM_PREFIX/bin/agent-status render --width 40 --height 12" /dev/null >"$FRAME"
fi
if ! grep -q '─' "$FRAME"; then
  fail tty "no frame drawn under a pty ($(wc -c <"$FRAME") bytes)"
fi
pass "tty-render" "40x12 frame drawn under script ($(wc -c <"$FRAME") bytes)"

# 9. Bun global install into its own prefix.
if command -v bun >/dev/null 2>&1; then
  export BUN_INSTALL="$WORK/bun"
  mkdir -p "$BUN_INSTALL"
  if bun add -g "$HOST_TGZ" "$MAIN_TGZ" >"$WORK/bun-install.log" 2>&1; then
    BUN_MODULES="$BUN_INSTALL/install/global/node_modules/@nchandar"
    BUN_LISTING="$(listing "$BUN_MODULES")"
    if [ "$BUN_LISTING" != "agent-status agent-status-$HOST " ]; then
      fail bun-install "unexpected packages: ${BUN_LISTING:-<none>}"
    fi
    BUN_VERSION="$(run_binary "$BUN_INSTALL/bin/agent-status")"
    echo "bun run: $BUN_VERSION"
    pass "bun-install" "only agent-status and agent-status-$HOST installed"
    pass "bun-run" "$BUN_VERSION"
  else
    fail bun-install "$(tail -n 5 "$WORK/bun-install.log")"
  fi
else
  pass "bun" "SKIP bun not installed"
fi

# 10. pnpm global install, only when pnpm is present.
if command -v pnpm >/dev/null 2>&1; then
  export PNPM_HOME="$WORK/pnpm"
  mkdir -p "$PNPM_HOME"
  if pnpm add -g "$HOST_TGZ" "$MAIN_TGZ" >"$WORK/pnpm-install.log" 2>&1; then
    PNPM_ROOT="$(pnpm root -g 2>/dev/null || true)"
    PNPM_LISTING="$(listing "$PNPM_ROOT/@nchandar" 2>/dev/null || true)"
    echo "pnpm packages: ${PNPM_LISTING:-<layout not found>}"
    PNPM_BIN="$PNPM_HOME/agent-status"
    if [ ! -x "$PNPM_BIN" ]; then
      PNPM_BIN="$(command -v agent-status || true)"
    fi
    if [ -z "$PNPM_BIN" ]; then
      fail pnpm-run "no agent-status bin after pnpm add -g"
    fi
    PNPM_VERSION="$(run_binary "$PNPM_BIN")"
    echo "pnpm run: $PNPM_VERSION"
    pass "pnpm-install" "installed (packages: ${PNPM_LISTING:-see log})"
    pass "pnpm-run" "$PNPM_VERSION"
  else
    fail pnpm-install "$(tail -n 5 "$WORK/pnpm-install.log")"
  fi
else
  pass "pnpm" "SKIP pnpm not installed"
fi

echo "INTEGRATION OK ($WORK)"
