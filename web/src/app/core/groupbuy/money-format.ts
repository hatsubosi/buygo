const SYMBOLS: Record<string, string> = { JPY: '¥', KRW: '₩', USD: 'US$', TWD: 'NT$' };

/** 1,490 from "1490" (string arithmetic: prices never go through floating point). */
export function groupDigits(digits: string): string {
  return digits.replace(/\B(?=(\d{3})+(?!\d))/g, ',');
}

/** ¥1,490 or JPY 1,490.5 for a decimal string in the source currency. */
export function formatPrice(currency: string, price: string): string {
  if (!price) return '';
  const [int, frac] = price.split('.');
  const amount = groupDigits(int) + (frac ? `.${frac}` : '');
  const symbol = SYMBOLS[currency];
  return symbol ? `${symbol}${amount}` : `${currency} ${amount}`;
}

export function formatTwd(amount: bigint): string {
  return `NT$${groupDigits(amount.toString())}`;
}
