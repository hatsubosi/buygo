export type RoundMode = 'floor' | 'ceil' | 'round';

const PRICE = /^[0-9]{1,10}(\.[0-9]{1,2})?$/;
const RATE = /^[0-9]{1,6}(\.[0-9]{1,6})?$/;

/** "12.5" as 1250n when scale is 2: exact, never through floating point. */
function scaled(value: string, decimals: number): bigint {
  const [int, frac = ''] = value.split('.');
  return BigInt(int + frac.padEnd(decimals, '0'));
}

/**
 * Algorithm A-2 (docs/wayfinder/impl/algorithms.md): price x rate rounded to
 * 10^digits, in whole NT$. Null when the price or the rate is not a valid
 * decimal string or the rate is 0. Only for the 試算 preview; the server's
 * answer is the one that counts.
 */
export function convertPrice(
  price: string,
  rate: string,
  mode: RoundMode,
  digits: number,
): bigint | null {
  if (!PRICE.test(price) || !RATE.test(rate) || !Number.isInteger(digits) || digits < 0) {
    return null;
  }
  const r = scaled(rate, 6);
  if (r === 0n) return null;
  // raw = p / 100 * r / 1e6, and unit = 10^digits, so q = p * r / (1e8 * unit).
  const den = 10n ** BigInt(8 + digits);
  const num = scaled(price, 2) * r;
  let n: bigint;
  switch (mode) {
    case 'floor':
      n = num / den;
      break;
    case 'ceil':
      n = (num + den - 1n) / den;
      break;
    case 'round':
      n = (2n * num + den) / (2n * den);
      break;
  }
  return n * 10n ** BigInt(digits);
}
