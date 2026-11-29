#!/usr/bin/env bash
# Render the README screenshots from the real binary and capture them in Chrome.
# Dev only: the app itself never runs this or ships the ANSI-to-HTML step.
set -euo pipefail

cd "$(dirname "$0")/.."

CHROME=${CHROME_DEVTOOLS_AXI:-chrome-devtools-axi}
# Isolate the browser from any other chrome-devtools-axi work.
export CHROME_DEVTOOLS_AXI_SESSION=${CHROME_DEVTOOLS_AXI_SESSION:-agent-status-shots}

for tool in "$CHROME" node; do
	command -v "$tool" >/dev/null || {
		echo "screenshots: $tool is not on PATH" >&2
		exit 1
	}
done

DARK_BG='#0b0d17'
DARK_FG='#cdd6f4'
LIGHT_BG='#fafafa'
LIGHT_FG='#4c4f69'
OUT=docs/assets

TMP=$(mktemp -d "${TMPDIR:-/tmp}/agent-status-shots.XXXXXX")
trap 'rm -rf "$TMP"' EXIT

mkdir -p "$OUT"
make build >/dev/null

render() {
	local name=$1
	shift
	./bin/agent-status render "$@" >"$TMP/$name.ansi"
	printf 'rendered %-12s %s\n' "$name" "$*"
}

# Screenshot the page's #shot element by sizing the viewport to it.
capture() {
	local name=$1
	"$CHROME" open "file://$TMP/$name.html" >/dev/null 2>&1
	local dims
	dims=$("$CHROME" eval '() => { const r = document.getElementById("shot").getBoundingClientRect(); return `${Math.ceil(r.width) + 1}x${Math.ceil(r.height) + 1}`; }' 2>/dev/null | grep -oE '[0-9]+x[0-9]+' | head -1)
	if [ -z "$dims" ]; then
		echo "screenshots: could not measure $name" >&2
		exit 1
	fi
	"$CHROME" resize "${dims%x*}" "${dims#*x}" >/dev/null 2>&1
	"$CHROME" screenshot "$OUT/$name.png" >/dev/null 2>&1
	printf 'captured %-12s %s\n' "$name" "$dims"
}

node_page() {
	node scripts/screenshots/ansi2html.mjs --out "$TMP/$1.html" "${@:2}"
}

# Hero: the board with a full session.
render hero --width 140 --height 42 --layout board --agents 12 --theme catppuccin-mocha --scope all
node_page hero --in "$TMP/hero.ansi" --bg "$DARK_BG" --fg "$DARK_FG" --title 'agent-status board'
capture hero

# Tall: auto picks the stacked column.
render tall --width 110 --height 64 --agents 6 --theme catppuccin-mocha --scope all
node_page tall --in "$TMP/tall.ansi" --bg "$DARK_BG" --fg "$DARK_FG" --title 'agent-status tall'
capture tall

# Phone: narrow cards.
render phone --width 34 --height 34 --agents 12 --theme catppuccin-mocha --scope all
node_page phone --in "$TMP/phone.ansi" --bg "$DARK_BG" --fg "$DARK_FG" --title 'agent-status phone'
capture phone

# Themes: the same session in a dark and a light theme, side by side.
render theme-dark --width 100 --height 30 --layout side --agents 3 --theme catppuccin-mocha --scope all
render theme-light --width 100 --height 30 --layout side --agents 3 --theme catppuccin-latte --scope all
node_page themes \
	--in "$TMP/theme-dark.ansi" --bg "$DARK_BG" --fg "$DARK_FG" \
	--in "$TMP/theme-light.ansi" --bg "$LIGHT_BG" --fg "$LIGHT_FG" \
	--title 'agent-status themes'
capture themes

ls -lh "$OUT"/hero.png "$OUT"/tall.png "$OUT"/phone.png "$OUT"/themes.png
