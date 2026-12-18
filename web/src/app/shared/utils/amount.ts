import { toAsciiNumber } from './whole-number';

/** money.MaxAmount: no amount is beyond this, either sign. */
export const MAX_AMOUNT = 1_000_000_000n;

/** What a typed amount may look like. Whole amounts when `maxDecimals` is 0 or left out. */
export interface AmountOptions {
  /** A leading `-` (or full-width `－`) is read; default: it is not a number. */
  allowNegative?: boolean;
  /** At most this many decimals after a `.` (or full-width `．`); default 0: no point at all. */
  maxDecimals?: number;
}

/**
 * Reads text a person typed into an amount field, or null when it is not an amount.
 * Same text rules as `parseWholeNumber` (full-width digits and comma become ASCII; a comma only
 * between digits, group size not checked), plus the sign and decimals the field allows. Nothing
 * goes through floating point: a whole amount is a `bigint`; a decimal one is the string to send,
 * as typed without commas (`1,234.50` gives `1234.50`, leading zeros kept), which is what the API
 * takes. A fraction needs a digit on each side of the point; an exponent, a plus sign, letters
 * and an empty field are not amounts. Range, zero and required rules belong to the field.
 */
export function parseAmount(
  typed: string,
  options?: AmountOptions & { maxDecimals?: 0 },
): bigint | null;
export function parseAmount(
  typed: string,
  options: AmountOptions & { maxDecimals: number },
): string | null;
export function parseAmount(typed: string, options: AmountOptions = {}): bigint | string | null {
  const { allowNegative = false, maxDecimals = 0 } = options;
  const match = new RegExp(
    `^(-?)(\\d+(?:,\\d+)*)${maxDecimals > 0 ? `(?:\\.(\\d{1,${maxDecimals}}))?` : ''}$`,
  ).exec(toAsciiNumber(typed));
  if (!match || (match[1] && !allowNegative)) return null;
  const whole = match[2].replace(/,/g, '');
  const sign = match[1];
  if (maxDecimals === 0) return BigInt(sign + whole);
  return sign + whole + (match[3] === undefined ? '' : `.${match[3]}`);
}
