#!/bin/sh
# Install agent-status from a GitHub release, verifying its sha256 checksum.
#
#   curl -fsSL https://raw.githubusercontent.com/nchandar/rex-agent-status/main/install.sh | sh
#
# Environment:
#   VERSION      release to install, without the v (default: latest)
#   INSTALL_DIR  where to put the binary (default: $HOME/.local/bin)
#   AGENT_STATUS_BASE_URL  download base instead of GitHub (for testing)
#
# The script only downloads the archive and checksums; it never runs remote code
# and never uses sudo.
set -eu

REPO="nchandar/rex-agent-status"
VERSION="${VERSION:-latest}"
INSTALL_DIR="${INSTALL_DIR:-$HOME/.local/bin}"
BASE_URL="${AGENT_STATUS_BASE_URL:-}"

say() { printf '%s\n' "install: $*"; }
die() {
	printf '%s\n' "install: $*" >&2
	exit 1
}

case "$(uname -s)" in
Darwin) os="darwin" ;;
Linux) os="linux" ;;
*) die "unsupported operating system: $(uname -s) (need Darwin or Linux)" ;;
esac

case "$(uname -m)" in
x86_64 | amd64) arch="amd64" ;;
arm64 | aarch64) arch="arm64" ;;
*) die "unsupported architecture: $(uname -m) (need x86_64 or arm64)" ;;
esac

command -v curl >/dev/null 2>&1 || die "curl is required"

if [ "$VERSION" = "latest" ]; then
	[ -z "$BASE_URL" ] || die "set VERSION when AGENT_STATUS_BASE_URL is set"
	api="https://api.github.com/repos/$REPO/releases/latest"
	VERSION="$(curl -fsSL "$api" | sed -n 's/^[[:space:]]*"tag_name":[[:space:]]*"v\{0,1\}\([^"]*\)".*/\1/p' | head -n 1)"
	[ -n "$VERSION" ] || die "could not resolve the latest release; set VERSION"
fi
VERSION="${VERSION#v}"

if [ -z "$BASE_URL" ]; then
	BASE_URL="https://github.com/$REPO/releases/download/v$VERSION"
fi

archive="agent-status_${VERSION}_${os}_${arch}.tar.gz"
url="$BASE_URL/$archive"

tmp="$(mktemp -d "${TMPDIR:-/tmp}/agent-status.XXXXXX")" || die "could not create a temp directory"
trap 'rm -rf "$tmp"' EXIT

say "downloading $url"
curl -fsSL -o "$tmp/$archive" "$url" || die "download failed: $url"
curl -fsSL -o "$tmp/checksums.txt" "$BASE_URL/checksums.txt" || die "download failed: $BASE_URL/checksums.txt"

expected="$(awk -v name="$archive" '$2 == name { print $1; exit }' "$tmp/checksums.txt")"
[ -n "$expected" ] || die "checksums.txt has no entry for $archive"

if command -v shasum >/dev/null 2>&1; then
	actual="$(shasum -a 256 "$tmp/$archive" | awk '{ print $1 }')"
elif command -v sha256sum >/dev/null 2>&1; then
	actual="$(sha256sum "$tmp/$archive" | awk '{ print $1 }')"
else
	die "need shasum or sha256sum to verify the download"
fi
[ "$actual" = "$expected" ] || die "checksum mismatch for $archive (got $actual, want $expected); nothing installed"

mkdir "$tmp/extract"
tar -xzf "$tmp/$archive" -C "$tmp/extract" || die "could not extract $archive"
[ -f "$tmp/extract/agent-status" ] || die "$archive does not contain agent-status"

mkdir -p "$INSTALL_DIR"
install -m 0755 "$tmp/extract/agent-status" "$INSTALL_DIR/agent-status"

say "installed $INSTALL_DIR/agent-status ($("$INSTALL_DIR/agent-status" version))"
case ":${PATH:-}:" in
*":$INSTALL_DIR:"*) ;;
*) say "add $INSTALL_DIR to PATH, for example: export PATH=\"$INSTALL_DIR:\$PATH\"" ;;
esac
