import type { Product, ProductSpec } from '../../../../core/api/gen/buygo/v1/groupbuy_pb';

const SYMBOLS: Record<string, string> = { JPY: '¥', KRW: '₩', USD: 'US$', TWD: 'NT$' };

/** One line of the products table (canvas `Products`). */
export interface ProductRow {
  kind: 'product' | 'spec';
  productId: string;
  /** Unique for @for tracking. */
  key: string;
  name: string;
  price: string;
  priceFinal: string;
  max: string;
  limit: string;
  ordered: string;
  soldOut: boolean;
  source: { text: string; href: string };
}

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

/** The site of a link (shown beside it, frontend.md「外部內容」). */
export function hostOf(href: string): string {
  try {
    return new URL(href).hostname.replace(/^www\./, '');
  } catch {
    return href;
  }
}

function limitText(v: number | undefined): string {
  return v === undefined ? '不限' : String(v);
}

function orderedText(spec: ProductSpec): { ordered: string; soldOut: boolean } {
  const soldOut = spec.remaining === 0;
  return {
    ordered: soldOut ? `${spec.orderedQuantity}（已售完）` : String(spec.orderedQuantity),
    soldOut,
  };
}

function source(href: string, fallback: string): { text: string; href: string } {
  return href ? { text: hostOf(href), href } : { text: fallback, href: '' };
}

/**
 * The table: a product without variants is one line with its default spec's
 * limits; a product with named specs is a product line, then a line per spec.
 */
export function productRows(products: readonly Product[], currency: string): ProductRow[] {
  const rows: ProductRow[] = [];
  for (const p of products) {
    const named = p.specs.filter((s) => !s.isDefault);
    const base = {
      productId: p.id,
      price: formatPrice(currency, p.priceOriginal),
      priceFinal: formatTwd(p.priceFinal),
      source: source(p.sourceUrl, ''),
    };
    if (named.length === 0) {
      const def = p.specs.find((s) => s.isDefault);
      rows.push({
        ...base,
        kind: 'product',
        key: p.id,
        name: p.name,
        max: limitText(def?.maxQuantity),
        limit: limitText(def?.perPersonLimit),
        ...(def ? orderedText(def) : { ordered: '0', soldOut: false }),
      });
      continue;
    }
    const total = named.reduce((sum, s) => sum + s.orderedQuantity, 0);
    rows.push({
      ...base,
      kind: 'product',
      key: p.id,
      name: `${p.name}（${named.length} 種規格）`,
      max: '',
      limit: '',
      ordered: String(total),
      soldOut: false,
    });
    for (const s of named) {
      rows.push({
        kind: 'spec',
        productId: p.id,
        key: `${p.id}/${s.id}`,
        name: s.name,
        price: '',
        priceFinal: '',
        max: limitText(s.maxQuantity),
        limit: limitText(s.perPersonLimit),
        ...orderedText(s),
        source: source(s.sourceUrl, '同商品'),
      });
    }
  }
  return rows;
}
