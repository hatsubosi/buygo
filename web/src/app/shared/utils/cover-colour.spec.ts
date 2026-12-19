import { coverColour, coverColourIndex } from './cover-colour';

/** A fixed pseudo-random sequence, so the spread test never flakes. */
function uuids(count: number): string[] {
  let seed = 20261219;
  const next = () => {
    seed = (seed + 0x6d2b79f5) | 0;
    let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return (t ^ (t >>> 14)) >>> 0;
  };
  const hex = (n: number) => next().toString(16).padStart(8, '0').slice(0, n);
  return Array.from(
    { length: count },
    () => `${hex(8)}-${hex(4)}-4${hex(3)}-a${hex(3)}-${hex(8)}${hex(4)}`,
  );
}

describe('coverColourIndex', () => {
  it('gives the same index for the same ID, every time', () => {
    const id = '0b9f2c1e-7a54-4d0e-9a3b-1c2d3e4f5a6b';
    expect(coverColourIndex(id)).toBe(coverColourIndex(id));
    expect(coverColourIndex(id)).toBe(coverColourIndex(`${id}`));
  });

  it('always picks one of the six colours for an ID', () => {
    for (const id of uuids(200)) {
      const i = coverColourIndex(id);
      expect(Number.isInteger(i)).toBe(true);
      expect(i).toBeGreaterThanOrEqual(1);
      expect(i).toBeLessThanOrEqual(6);
    }
  });

  it('spreads 600 uuids about evenly over the six colours', () => {
    const buckets = new Array<number>(7).fill(0);
    for (const id of uuids(600)) buckets[coverColourIndex(id)]++;
    expect(buckets[0]).toBe(0);
    for (let i = 1; i <= 6; i++) {
      expect(buckets[i]).toBeGreaterThanOrEqual(60);
      expect(buckets[i]).toBeLessThanOrEqual(140);
    }
  });

  it('uses the neutral index 0 when there is no ID', () => {
    expect(coverColourIndex('')).toBe(0);
    expect(coverColourIndex(undefined)).toBe(0);
    expect(coverColourIndex(null)).toBe(0);
  });
});

describe('coverColour', () => {
  it("names the token of the ID's colour", () => {
    const id = 'abc';
    expect(coverColour(id)).toBe(`var(--cover-solid-${coverColourIndex(id)})`);
  });

  it('falls back to the sunken surface when there is no ID', () => {
    expect(coverColour('')).toBe('var(--surface-sunken)');
    expect(coverColour(undefined)).toBe('var(--surface-sunken)');
  });
});
