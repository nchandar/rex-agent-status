#!/bin/sh
# Exercise install.sh against local snapshot artifacts: the happy path, a
# tampered checksum, an unsupported OS and arch, and a second run.
# Nothing here touches GitHub or a real release.
set -eu

ROOT=$(cd "$(dirname "$0")/../.." && pwd)
DIST="$ROOT/dist"
INSTALLER="$ROOT/install.sh"
TMP=$(mktemp -d "${TMPDIR:-/tmp}/agent-status-test.XXXXXX")
server_pid=""
failures=0

cleanup() {
	if [ -n "$server_pid" ]; then
		kill "$server_pid" 2>/dev/null || true
		wait "$server_pid" 2>/dev/null || true
	fi
	rm -rf "$TMP"
}
trap cleanup EXIT

pass() { printf 'PASS  %-32s %s\n' "$1" "$2"; }
fail() {
	printf 'FAIL  %-32s %s\n' "$1" "$2" >&2
	failures=$((failures + 1))
}

case "$(uname -s)" in
Darwin) os="darwin" ;;
Linux) os="linux" ;;
*) echo "test-install: unsupported test host $(uname -s)" >&2; exit 1 ;;
esac
case "$(uname -m)" in
x86_64 | amd64) arch="amd64" ;;
arm64 | aarch64) arch="arm64" ;;
*) echo "test-install: unsupported test host $(uname -m)" >&2; exit 1 ;;
esac

[ -f "$DIST/checksums.txt" ] || {
	echo "test-install: $DIST/checksums.txt is missing; run make release-snapshot" >&2
	exit 1
}

suffix="_${os}_${arch}.tar.gz"
archive=$(awk -v suffix="$suffix" 'substr($2, length($2) - length(suffix) + 1) == suffix { print $2; exit }' "$DIST/checksums.txt")
[ -n "$archive" ] || {
	echo "test-install: no ${os}/${arch} archive in $DIST/checksums.txt" >&2
	exit 1
}
version=$(printf '%s' "$archive" | sed "s/^agent-status_//; s/${suffix}\$//")

# Serve dist/ over loopback so the download path matches a real release.
python3 - "$DIST" "$TMP/port" <<'PY' &
import http.server
import os
import socketserver
import sys

class Quiet(http.server.SimpleHTTPRequestHandler):
    def log_message(self, *args):
        pass


os.chdir(sys.argv[1])
with socketserver.TCPServer(("127.0.0.1", 0), Quiet) as httpd:
    with open(sys.argv[2], "w", encoding="utf-8") as port:
        port.write(str(httpd.server_address[1]))
    httpd.serve_forever()
PY
server_pid=$!
tries=0
while [ ! -s "$TMP/port" ]; do
	tries=$((tries + 1))
	if [ "$tries" -gt 100 ]; then
		echo "test-install: local http server did not start" >&2
		exit 1
	fi
	sleep 0.05
done
base="http://127.0.0.1:$(cat "$TMP/port")"

# 1. Install into a temp dir and run the result.
dir="$TMP/good"
if out=$(VERSION="$version" INSTALL_DIR="$dir" AGENT_STATUS_BASE_URL="$base" sh "$INSTALLER" 2>&1); then
	pass "install" "$(printf '%s' "$out" | grep 'installed ')"
else
	fail "install" "$out"
fi

if got=$("$dir/agent-status" version 2>&1) && [ "$got" = "agent-status $version" ]; then
	pass "installed version" "$got"
else
	fail "installed version" "$got (want agent-status $version)"
fi

if got=$("$dir/agent-status" themes 2>&1) && printf '%s' "$got" | grep -q '^catppuccin-mocha'; then
	pass "installed themes" "catppuccin-mocha present"
else
	fail "installed themes" "$got"
fi

# 2. A tampered checksum must abort before installing anything.
bad="$TMP/bad"
mkdir -p "$bad"
cp "$DIST/$archive" "$DIST/checksums.txt" "$bad/"
awk -v name="$archive" '$2 == name { $1 = "0000000000000000000000000000000000000000000000000000000000000000" } { print }' \
	"$DIST/checksums.txt" >"$bad/checksums.txt"
bad_dir="$TMP/tampered"
if out=$(VERSION="$version" INSTALL_DIR="$bad_dir" AGENT_STATUS_BASE_URL="file://$bad" sh "$INSTALLER" 2>&1); then
	fail "tampered checksum aborts" "installer exited 0: $out"
elif ! printf '%s' "$out" | grep -q "checksum mismatch"; then
	fail "tampered checksum aborts" "no mismatch message: $out"
elif [ -e "$bad_dir/agent-status" ]; then
	fail "tampered checksum aborts" "installed a binary anyway"
else
	pass "tampered checksum aborts" "non-zero exit, nothing installed"
fi

# 3. Unsupported OS and arch fail with a clear message, via a uname shim.
shim="$TMP/shim"
mkdir -p "$shim"
cat >"$shim/uname" <<'EOF'
#!/bin/sh
case "$1" in
-s) echo FreeBSD ;;
*) exec /usr/bin/uname "$@" ;;
esac
EOF
chmod +x "$shim/uname"
if out=$(PATH="$shim:$PATH" VERSION="$version" INSTALL_DIR="$TMP/none" AGENT_STATUS_BASE_URL="$base" sh "$INSTALLER" 2>&1); then
	fail "unsupported OS refuses" "installer exited 0: $out"
elif ! printf '%s' "$out" | grep -q "unsupported operating system"; then
	fail "unsupported OS refuses" "no message: $out"
else
	pass "unsupported OS refuses" "$(printf '%s' "$out" | head -n 1)"
fi

cat >"$shim/uname" <<'EOF'
#!/bin/sh
case "$1" in
-m) echo riscv64 ;;
*) exec /usr/bin/uname "$@" ;;
esac
EOF
chmod +x "$shim/uname"
if out=$(PATH="$shim:$PATH" VERSION="$version" INSTALL_DIR="$TMP/none" AGENT_STATUS_BASE_URL="$base" sh "$INSTALLER" 2>&1); then
	fail "unsupported arch refuses" "installer exited 0: $out"
elif ! printf '%s' "$out" | grep -q "unsupported architecture"; then
	fail "unsupported arch refuses" "no message: $out"
else
	pass "unsupported arch refuses" "$(printf '%s' "$out" | head -n 1)"
fi

# 4. A second run over an existing install succeeds.
if out=$(VERSION="$version" INSTALL_DIR="$dir" AGENT_STATUS_BASE_URL="$base" sh "$INSTALLER" 2>&1); then
	pass "idempotent rerun" "exit 0"
else
	fail "idempotent rerun" "$out"
fi

if [ "$failures" -ne 0 ]; then
	printf 'test-install: %d failed\n' "$failures" >&2
	exit 1
fi
echo "test-install: all checks passed"
