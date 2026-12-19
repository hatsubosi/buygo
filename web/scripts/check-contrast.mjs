// Checks the colour pairs of src/styles/tokens.css against WCAG AA in both
// colour sets: 4.5:1 for text on its background, 3:1 for the lines that
// outline a control. Exit 1 when a pair is under its minimum.
// Run from web/: node scripts/check-contrast.mjs
import fs from 'node:fs';
import path from 'node:path';

const css = fs.readFileSync(path.join(process.cwd(), 'src', 'styles', 'tokens.css'), 'utf8');

function block(pattern) {
  const found = css.match(pattern);
  if (!found) throw new Error(`tokens.css has no block matching ${pattern}`);
  return Object.fromEntries(
    [...found[1].matchAll(/--([\w-]+):\s*(#[0-9a-f]{6})\s*;/gi)].map((m) => [m[1], m[2]]),
  );
}

const light = block(/:root \{([\s\S]*?)\n\}/);
const dark = { ...light, ...block(/:root\[data-theme='dark'\] \{([\s\S]*?)\n\}/) };

function luminance(hex) {
  const [r, g, b] = [1, 3, 5]
    .map((i) => parseInt(hex.slice(i, i + 2), 16) / 255)
    .map((v) => (v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4));
  return 0.2126 * r + 0.7152 * g + 0.0722 * b;
}

function ratio(a, b) {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
}

const TEXT = 4.5;
const LINE = 3;

// [foreground, background, minimum]: every pairing the design uses.
const pairs = [
  ['text', 'bg', TEXT],
  ['text', 'surface', TEXT],
  ['text', 'surface-sunken', TEXT],
  ['text', 'selected', TEXT],
  ['text', 'warn-bg', TEXT],
  ['text', 'danger-bg', TEXT],
  ['text-muted', 'bg', TEXT],
  ['text-muted', 'surface', TEXT],
  ['text-muted', 'surface-sunken', TEXT],
  ['text-muted', 'line', TEXT],
  ['text-muted', 'selected', TEXT],
  ['text-muted', 'warn-bg', TEXT],
  ['accent', 'bg', TEXT],
  ['accent', 'surface', TEXT],
  ['accent', 'selected', TEXT],
  ['accent-hover', 'surface', TEXT],
  ['accent-hover', 'selected', TEXT],
  ['on-accent', 'accent', TEXT],
  ['on-accent', 'accent-hover', TEXT],
  ['ok', 'bg', TEXT],
  ['ok', 'surface', TEXT],
  ['ok', 'ok-bg', TEXT],
  ['warn', 'bg', TEXT],
  ['warn', 'surface', TEXT],
  ['warn', 'warn-bg', TEXT],
  ['danger', 'bg', TEXT],
  ['danger', 'surface', TEXT],
  ['danger', 'danger-bg', TEXT],
  ['on-discord', 'discord', TEXT],
  ['on-line-brand', 'line-brand', TEXT],
  ...[1, 2, 3, 4, 5, 6].map((n) => ['on-cover', `cover-solid-${n}`, TEXT]),
  ['edge', 'bg', LINE],
  ['edge', 'surface', LINE],
  ['accent', 'surface', LINE],
  ['line-brand-edge', 'bg', LINE],
];

let failures = 0;
for (const [name, set] of [
  ['light', light],
  ['dark', dark],
]) {
  const measured = pairs.map(([fg, bg, min]) => {
    if (!set[fg] || !set[bg]) throw new Error(`tokens.css (${name}) lacks --${fg} or --${bg}`);
    return { pair: `${fg} on ${bg}`, value: ratio(set[fg], set[bg]), min };
  });
  for (const { pair, value, min } of measured) {
    if (value < min) {
      failures++;
      console.error(`FAIL ${name}: ${pair} is ${value.toFixed(2)}:1, needs ${min}:1`);
    }
  }
  const lowest = [...measured].sort((a, b) => a.value / a.min - b.value / b.min)[0];
  console.log(
    `${name}: ${measured.length} pairs checked; closest to its minimum: ${lowest.pair} ${lowest.value.toFixed(2)}:1`,
  );
}

if (failures) {
  console.error(`${failures} colour pair(s) under the minimum`);
  process.exit(1);
}
console.log('all colour pairs pass');
