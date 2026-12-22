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

/** money.ParsePrice: at most this many whole digits and decimals. */
const PRICE_WHOLE_DIGITS = 10;
const PRICE_DECIMALS = 2;
/** money.ParseRate. */
const RATE_WHOLE_DIGITS = 6;
const RATE_DECIMALS = 6;

function parseLimited(typed: string, wholeDigits: number, decimals: number): string | null {
  const parsed = parseAmount(typed, { maxDecimals: decimals });
  return parsed !== null && parsed.split('.')[0].length <= wholeDigits ? parsed : null;
}

/**
 * Reads a typed price (at most 10 whole digits and 2 decimals, no sign) like every amount field:
 * the string to send, in ASCII digits without commas, or null. Zero is a price; blank is null.
 */
export function parsePrice(typed: string): string | null {
  return parseLimited(typed, PRICE_WHOLE_DIGITS, PRICE_DECIMALS);
}

/**
 * Reads a typed exchange rate (at most 6 whole digits and 6 decimals, no sign) the same way:
 * the string to send, or null. Zero is read as it is; `isAboveZero` is the field's other rule.
 * Unlike a price, any comma (`,` or `，`) is refused, because in a rate it is nearly always a slip
 * for the decimal point and `0,215` would otherwise be sent as 215, repricing everything.
 */
export function parseRate(typed: string): string | null {
  if (/[,，]/.test(typed)) return null;
  return parseLimited(typed, RATE_WHOLE_DIGITS, RATE_DECIMALS);
}

/** True when a parsed amount string has a non-zero digit (no float involved). */
export function isAboveZero(parsed: string): boolean {
  return /[1-9]/.test(parsed);
}
