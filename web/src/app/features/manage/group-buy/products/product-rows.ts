import type { Product, ProductSpec } from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { formatPrice, formatTwd } from '../../../../core/groupbuy/money-format';

/** One line of the products table. */
export interface ProductRow {
  kind: 'product' | 'spec';
  /** A bundle product's own line: it carries the 套組 tag. */
  bundle?: boolean;
  productId: string;
  /** A spec line's spec; unset on product lines. */
  specId?: string;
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
  /** A product line's picture; '' when it has none, and on spec lines. */
  image: string;
  /**
   * The limits in words, for the narrow list: 「不限量」, 「上限 20，每人限購 5」;
   * '' on a product line whose specs carry them.
   */
  limits: string;
}

/** 「上限 20，每人限購 5」; no limit at all is 「不限量」. */
function limitsText(spec: ProductSpec | undefined): string {
  const max = spec?.maxQuantity === undefined ? '不限量' : `上限 ${spec.maxQuantity}`;
  return spec?.perPersonLimit === undefined ? max : `${max}，每人限購 ${spec.perPersonLimit}`;
}

/** A sub-item's one limit in words; '' without it. */
function pieceLimitText(spec: ProductSpec): string {
  return spec.perPersonLimit === undefined ? '' : `每人限購 ${spec.perPersonLimit}`;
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
 * A bundle product's line shows the price of one bundle, and each sub-item
 * line its own price; a sub-item has no cap over everyone.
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
      image: p.imageUrl,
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
        limits: limitsText(def),
        ...(def ? orderedText(def) : { ordered: '0', soldOut: false }),
      });
      continue;
    }
    const total = named.reduce((sum, s) => sum + s.orderedQuantity, 0);
    // PR-13: buyers pay a spec's price; when they differ, the product line
    // shows the lowest with 起 and each spec line its own.
    const varied = new Set(named.map((s) => s.priceFinal)).size > 1;
    const lowest = named.reduce((lo, s) => (s.priceFinal < lo.priceFinal ? s : lo));
    const ownPrice = (s: ProductSpec) => s.priceOriginal || p.priceOriginal;
    const bundle = p.bundle;
    rows.push({
      ...base,
      ...(bundle
        ? { bundle: true, priceFinal: `一套 ${formatTwd(bundle.priceTotal)}` }
        : {
            price: formatPrice(currency, ownPrice(lowest)) + (varied ? ' 起' : ''),
            priceFinal: formatTwd(lowest.priceFinal) + (varied ? ' 起' : ''),
          }),
      kind: 'product',
      key: p.id,
      name: bundle
        ? `${p.name}（${named.length} 款子項目）`
        : `${p.name}（${named.length} 種規格）`,
      max: '',
      limit: '',
      limits: '',
      ordered: String(total),
      soldOut: false,
    });
    for (const s of named) {
      rows.push({
        kind: 'spec',
        productId: p.id,
        specId: s.id,
        key: `${p.id}/${s.id}`,
        name: s.name,
        price: varied || bundle ? formatPrice(currency, ownPrice(s)) : '',
        priceFinal: varied || bundle ? formatTwd(s.priceFinal) : '',
        max: bundle ? '' : limitText(s.maxQuantity),
        limit: limitText(s.perPersonLimit),
        limits: bundle ? pieceLimitText(s) : limitsText(s),
        ...orderedText(s),
        source: source(s.sourceUrl, '同商品'),
        image: '',
      });
    }
  }
  return rows;
}
