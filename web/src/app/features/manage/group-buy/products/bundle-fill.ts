import { formatPrice } from '../../../../core/groupbuy/money-format';
import { parsePrice } from '../../../../shared/utils/amount';
import { toAsciiNumber } from '../../../../shared/utils/whole-number';

/**
 * The three quick fills of a bundle's piece prices and the check that they add
 * up to the price of one bundle. Every sum is in hundredths as a `bigint`
 * (a price has at most two decimals), never in floating point. They fill the
 * form; saving is the editor's.
 */

/** "12.5" as 1250n; null when it is not a price. */
function hundredths(typed: string): bigint | null {
  const parsed = parsePrice(typed);
  if (parsed === null) return null;
  const [int, frac = ''] = parsed.split('.');
  return BigInt(int + frac.padEnd(2, '0'));
}

/** 1250n as "12.5". */
function priceText(cents: bigint): string {
  const int = cents / 100n;
  const frac = (cents % 100n).toString().padStart(2, '0').replace(/0+$/, '');
  return frac ? `${int}.${frac}` : `${int}`;
}

/** The decimals the source currency is written with, two at most. */
function currencyDecimals(currency: string): number {
  try {
    const format = new Intl.NumberFormat('en', { style: 'currency', currency });
    return Math.min(format.resolvedOptions().maximumFractionDigits ?? 2, 2);
  } catch {
    return 2;
  }
}

/**
 * 全部平均: the bundle's price over the number of pieces in it, rounded down to
 * the currency's decimals. The remainder goes on the first piece that comes
 * once, else on the first whose count divides it, else nowhere (the total line
 * then says what is missing). `counts` is each piece's number per bundle.
 */
export function averageFill(
  total: string,
  currency: string,
  counts: readonly number[],
): string[] | null {
  const all = hundredths(total);
  if (all === null || counts.length === 0) return null;
  if (!counts.every((n) => Number.isInteger(n) && n > 0)) return null;
  const step = 10n ** BigInt(2 - currencyDecimals(currency));
  const pieces = counts.reduce((sum, n) => sum + BigInt(n), 0n);
  const each = (all / pieces / step) * step;
  const rest = all - each * pieces;
  let holder = counts.indexOf(1);
  if (holder < 0) holder = counts.findIndex((n) => rest % (BigInt(n) * step) === 0n);
  return counts.map((n, i) => priceText(i === holder ? each + rest / BigInt(n) : each));
}

export type Pasted = { prices: string[] } | { error: string };

/** A number that could be one with thousands separators: 1,200 or 100,200,300. */
const ONE_GROUPED = /^\d{1,3}(,\d{3})+(\.\d+)?$/;

/**
 * 貼上一串數字. Full-width digits become ASCII first. With a space, tab or new
 * line in the text those split it and a comma is a thousands separator;
 * without one a comma splits it, unless the whole text reads as one grouped
 * number too, which fills nothing. Each number is read like a price field
 * (decision 126).
 */
export function pasteFill(text: string, pieces: number): Pasted {
  const ascii = toAsciiNumber(text);
  if (ascii === '') return { error: '請先貼上數字' };
  let tokens: string[];
  if (/\s/.test(ascii)) {
    tokens = ascii.split(/\s+/);
  } else if (ascii.includes(',')) {
    if (ONE_GROUPED.test(ascii)) {
      return { error: '看不出逗號是分隔還是千分位，請用空白或換行分開' };
    }
    tokens = ascii.split(',');
  } else {
    tokens = [ascii];
  }
  const prices: string[] = [];
  for (const [i, token] of tokens.entries()) {
    const price = parsePrice(token);
    if (price === null) return { error: `第 ${i + 1} 個不是數字` };
    prices.push(price);
  }
  if (prices.length !== pieces) {
    return { error: `貼了 ${prices.length} 個數字，子項目有 ${pieces} 個` };
  }
  return { prices };
}

export interface SumPiece {
  price: string;
  quantity: number;
}

export interface SumCheck {
  /** The pieces' prices times their counts are exactly the bundle's price. */
  equal: boolean;
  text: string;
}

/** The line under the sub-items: 子項目合計 against the price of one bundle. */
export function sumCheck(total: string, currency: string, pieces: readonly SumPiece[]): SumCheck {
  const money = (cents: bigint) => formatPrice(currency, priceText(cents));
  let sum = 0n;
  let complete = true;
  for (const p of pieces) {
    const price = hundredths(p.price);
    if (price === null || !Number.isInteger(p.quantity) || p.quantity < 1) complete = false;
    else sum += price * BigInt(p.quantity);
  }
  const all = hundredths(total);
  if (all === null) return { equal: false, text: `子項目合計 ${money(sum)}` };
  if (complete && sum === all) {
    return { equal: true, text: `子項目合計 ${money(sum)} ＝ 一套 ${money(all)}` };
  }
  const gap =
    sum < all ? `，還差 ${money(all - sum)}` : sum > all ? `，多了 ${money(sum - all)}` : '';
  return { equal: false, text: `子項目合計 ${money(sum)}${gap}` };
}
