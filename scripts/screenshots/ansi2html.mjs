#!/usr/bin/env node
// Turn one or two ANSI frames into a standalone HTML page for a screenshot.
//
// Usage:
//   node ansi2html.mjs --out page.html --in frame.ansi [--in frame2.ansi]
//     [--bg '#0b0d17'] [--bg '#fafafa'] [--fg '#cdd6f4'] [--fg '#4c4f69']
//
// The surface is transparent in the app, so each frame gets the Rex-like
// backdrop here: dark panels on #0b0d17, light panels on #fafafa.

import { readFileSync, writeFileSync } from 'node:fs';

const DEFAULT_BG = '#0b0d17';
const DEFAULT_FG = '#cdd6f4';
const FONT_STACK =
  '"SFMono-Regular", Menlo, Monaco, "DejaVu Sans Mono", "Liberation Mono", monospace';

function usage(message) {
  if (message) console.error(`ansi2html: ${message}`);
  console.error('usage: ansi2html.mjs --out page.html --in frame.ansi [--in frame2.ansi] [--bg COLOR] [--fg COLOR] [--title TEXT]');
  process.exit(2);
}

function parseArgs(argv) {
  const opts = { out: '', inputs: [], bgs: [], fgs: [], title: 'agent-status' };
  for (let i = 0; i < argv.length; i++) {
    const flag = argv[i];
    const value = argv[i + 1];
    if (flag === '--out') opts.out = value, i++;
    else if (flag === '--in') opts.inputs.push(value), i++;
    else if (flag === '--bg') opts.bgs.push(value), i++;
    else if (flag === '--fg') opts.fgs.push(value), i++;
    else if (flag === '--title') opts.title = value, i++;
    else usage(`unknown flag ${flag}`);
  }
  if (!opts.out) usage('--out is required');
  if (opts.inputs.length === 0) usage('at least one --in is required');
  if (opts.inputs.length > 2) usage('at most two --in files');
  return opts;
}

function clamp(n) {
  return Math.max(0, Math.min(255, Math.round(n)));
}

function hexToRgb(hex) {
  const m = /^#([0-9a-f]{6})$/i.exec(hex);
  if (!m) throw new Error(`bad colour ${hex}`);
  const n = parseInt(m[1], 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

function rgb(css) {
  return `rgb(${clamp(css[0])},${clamp(css[1])},${clamp(css[2])})`;
}

function blend(a, b, t) {
  return [a[0] * t + b[0] * (1 - t), a[1] * t + b[1] * (1 - t), a[2] * t + b[2] * (1 - t)];
}

// xterm's first sixteen colours; built-ins only use truecolor, this is a guard.
const BASIC = [
  '#000000', '#800000', '#008000', '#808000', '#000080', '#800080', '#008080', '#c0c0c0',
  '#808080', '#ff0000', '#00ff00', '#ffff00', '#0000ff', '#ff00ff', '#00ffff', '#ffffff',
];

function color256(n) {
  if (n < 16) return hexToRgb(BASIC[n]);
  if (n < 232) {
    const level = [0, 95, 135, 175, 215, 255];
    const i = n - 16;
    return [level[Math.floor(i / 36)], level[Math.floor((i % 36) / 6)], level[i % 6]];
  }
  const v = 8 + (n - 232) * 10;
  return [v, v, v];
}

function freshState() {
  return { fg: null, bg: null, bold: false, dim: false, italic: false, underline: false, reverse: false };
}

function applySgr(st, params) {
  const p = params === '' ? [0] : params.split(';').map(Number);
  for (let i = 0; i < p.length; i++) {
    const n = p[i];
    if (n === 0) Object.assign(st, freshState());
    else if (n === 1) st.bold = true;
    else if (n === 2) st.dim = true;
    else if (n === 3) st.italic = true;
    else if (n === 4) st.underline = true;
    else if (n === 7) st.reverse = true;
    else if (n === 22) st.bold = st.dim = false;
    else if (n === 23) st.italic = false;
    else if (n === 24) st.underline = false;
    else if (n === 27) st.reverse = false;
    else if (n >= 30 && n <= 37) st.fg = hexToRgb(BASIC[n - 30]);
    else if (n === 39) st.fg = null;
    else if (n >= 40 && n <= 47) st.bg = hexToRgb(BASIC[n - 40]);
    else if (n === 49) st.bg = null;
    else if (n >= 90 && n <= 97) st.fg = hexToRgb(BASIC[n - 90 + 8]);
    else if (n >= 100 && n <= 107) st.bg = hexToRgb(BASIC[n - 100 + 8]);
    else if (n === 38 || n === 48) {
      const kind = p[i + 1];
      let c = null;
      if (kind === 2) {
        c = [p[i + 2], p[i + 3], p[i + 4]];
        i += 4;
      } else if (kind === 5) {
        c = color256(p[i + 2]);
        i += 2;
      } else {
        i += 1;
      }
      if (c) {
        if (n === 38) st.fg = c;
        else st.bg = c;
      }
    }
  }
}

function escapeHtml(s) {
  return s.replaceAll('&', '&amp;').replaceAll('<', '&lt;').replaceAll('>', '&gt;');
}

function spanStyle(st, pageBg, pageFg) {
  const fg = st.fg ?? pageFg;
  const bg = st.bg ?? pageBg;
  const color = st.reverse ? bg : fg;
  const background = st.reverse ? fg : bg;
  let painted = color;
  if (st.dim) painted = blend(color, background, 0.55);
  const parts = [`color:${rgb(painted)}`];
  if (st.bg || st.reverse) parts.push(`background:${rgb(background)}`);
  if (st.bold) parts.push('font-weight:600');
  if (st.italic) parts.push('font-style:italic');
  if (st.underline) parts.push('text-decoration:underline');
  return parts.join(';');
}

function frameToHtml(source, pageBg, pageFg) {
  const st = freshState();
  const out = [];
  let buf = '';
  const flush = () => {
    if (!buf) return;
    out.push(`<span style="${spanStyle(st, pageBg, pageFg)}">${escapeHtml(buf)}</span>`);
    buf = '';
  };
  const sgr = /\x1b\[[0-9;]*m/g;
  let last = 0;
  for (const match of source.matchAll(sgr)) {
    buf += source.slice(last, match.index);
    flush();
    applySgr(st, match[0].slice(2, -1));
    last = match.index + match[0].length;
  }
  buf += source.slice(last);
  flush();
  return out.join('');
}

function main() {
  const opts = parseArgs(process.argv.slice(2));
  const pages = opts.inputs.map((path, i) => {
    const bg = opts.bgs[i] ?? opts.bgs[0] ?? DEFAULT_BG;
    const fg = opts.fgs[i] ?? opts.fgs[0] ?? DEFAULT_FG;
    const source = readFileSync(path, 'utf8').replace(/\n+$/, '');
    return { bg, fg, html: frameToHtml(source, hexToRgb(bg), hexToRgb(fg)) };
  });
  const terms = pages
    .map((p) => `<div class="term" style="background:${p.bg}"><pre style="color:${p.fg}">${p.html}</pre></div>`)
    .join('\n');
  const page = `<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<title>${escapeHtml(opts.title)}</title>
<style>
html, body { margin: 0; padding: 0; background: ${pages[0].bg}; overflow: hidden; }
#shot { display: flex; width: max-content; align-items: flex-start; gap: ${pages.length > 1 ? 20 : 0}px; padding: 2px; }
pre { margin: 0; font: 14px/17px ${FONT_STACK}; font-variant-ligatures: none; white-space: pre; }
</style>
</head>
<body><div id="shot">
${terms}
</div></body>
</html>
`;
  writeFileSync(opts.out, page);
}

main();
