/**
 * Where a picture is missing, an item is drawn as a flat colour of its own
 * (frontend.md 設計變數): the same ID always gets the same one of the six
 * `--cover-solid-N` tokens. No ID yet (an item still being created) gets the
 * neutral `--surface-sunken`.
 */
const COLOURS = 6;

/** 1 to 6 for an ID (FNV-1a over its UTF-16 units, modulo 6); 0 when there is none. */
export function coverColourIndex(id: string | null | undefined): number {
  if (!id) return 0;
  let hash = 0x811c9dc5;
  for (let i = 0; i < id.length; i++) {
    hash ^= id.charCodeAt(i);
    hash = Math.imul(hash, 0x01000193);
  }
  return ((hash >>> 0) % COLOURS) + 1;
}

/** The CSS value of that colour, for `[style.background]`. */
export function coverColour(id: string | null | undefined): string {
  const index = coverColourIndex(id);
  return index === 0 ? 'var(--surface-sunken)' : `var(--cover-solid-${index})`;
}
