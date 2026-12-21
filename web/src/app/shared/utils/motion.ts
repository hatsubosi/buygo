/**
 * A duration token of tokens.css (`--t-fast`, `--t-mid`, `--t-slow`) in
 * milliseconds, as it stands for `el`; 0 when it is not set, or when the
 * device asks for less motion (the tokens are 0 then). Code that waits for a
 * motion to end reads it here, so the wait and the styles cannot drift apart.
 */
export function tokenMs(el: Element, name: string): number {
  const value = getComputedStyle(el).getPropertyValue(name).trim();
  const n = Number.parseFloat(value);
  if (!Number.isFinite(n)) return 0;
  return value.endsWith('ms') ? n : n * 1000;
}
