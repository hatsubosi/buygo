/**
 * What a person typed with a Chinese input method, in ASCII: trimmed, full-width digits (０-９)
 * and comma (，) turned into `0-9` and `,`, and the full-width minus (－) and full stop (．)
 * into `-` and `.`. Nothing else is touched, so the caller's pattern still decides what is a
 * number. Shared by every field that reads a typed number (`amount.ts`).
 */
export function toAsciiNumber(typed: string): string {
  return typed
    .trim()
    .replace(/[０-９]/g, (digit) => String(digit.charCodeAt(0) - 0xff10))
    .replace(/，/g, ',')
    .replace(/－/g, '-')
    .replace(/．/g, '.');
}

/**
 * Reads text a person typed into a quantity field as a whole number, or null when it is not one.
 * Accepted: digits only, after trimming, with full-width digits and commas turned into ASCII;
 * a comma is allowed only between digits (`1,000`, not `1,,000`, `,1` or `1,`).
 * A fraction, an exponent, a sign, letters and an empty field are not numbers. A number too
 * long to be exact stops at the largest safe integer, so the caller's maximum still clamps it.
 */
export function parseWholeNumber(typed: string): number | null {
  const ascii = toAsciiNumber(typed);
  if (!/^\d+(,\d+)*$/.test(ascii)) return null;
  const value = Number(ascii.replace(/,/g, ''));
  return Math.min(value, Number.MAX_SAFE_INTEGER);
}
