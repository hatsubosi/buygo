import {
  ProxyFeeKind,
  type Order,
  type Product,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { ITEM_FAILED } from '../../../../core/groupbuy/enum-values';
import { formatPrice, formatTwd } from '../../../../core/groupbuy/money-format';
import { convertPrice } from '../../../../core/groupbuy/price-convert';
import { percentOf, unitOf, type Pricer } from '../../../../core/groupbuy/proposal-price';
import { parsePrice } from '../../../../shared/utils/amount';

/** price × quantity as a decimal string, exactly. */
function times(price: string, quantity: number): string {
  const [whole, fraction = ''] = price.split('.');
  const cents = BigInt(whole + fraction.padEnd(2, '0').slice(0, 2)) * BigInt(quantity);
  const rest = (cents % 100n).toString().padStart(2, '0');
  return rest === '00' ? `${cents / 100n}` : `${cents / 100n}.${rest}`;
}

/**
 * The line under the accept dialog's fields: 「（單價 NT$2,720＋代購費 NT$82）× 2，
 * 共 NT$5,604」, or under whole-order pricing the subtotal in the source
 * currency. Empty while the price or the quantity cannot be read.
 */
export function acceptPreview(
  p: Pricer,
  typedPrice: string,
  quantity: number | null,
  vip: boolean,
): string {
  const price = parsePrice(typedPrice);
  if (price === null || quantity === null || quantity < 1) return '';
  if (p.wholeOrder) return `外幣小計 ${formatPrice(p.currency, times(price, quantity))}`;
  const one = unitOf(p, price, vip);
  if (!one) return '';
  const total = (one.unit + one.fee) * BigInt(quantity);
  const unit = `單價 ${formatTwd(one.unit)}`;
  return one.fee > 0n
    ? `（${unit}＋代購費 ${formatTwd(one.fee)}）× ${quantity}，共 ${formatTwd(total)}`
    : `${unit} × ${quantity}，共 ${formatTwd(total)}`;
}

/**
 * The proxy fee converting `product` takes off `order` (PX-32). Per item it
 * is what the product's lines carry. Under whole-order pricing the fee is
 * one figure for the order, so it is that figure less the fee on the other
 * proposed products, worked out as the server does (PX-27). 0, so no figure
 * is named, when that fee cannot be worked out here.
 */
export function feeDropped(
  p: Pricer,
  order: Order,
  product: Product,
  proposed: readonly Product[],
  vip: boolean,
): bigint {
  const own = new Set(product.specs.map((s) => s.id));
  const live = order.items.filter((i) => i.status !== ITEM_FAILED);
  if (!p.wholeOrder) {
    return live
      .filter((i) => own.has(i.specId))
      .reduce((sum, i) => sum + (i.unitProxyFee ?? 0n) * BigInt(i.quantity), 0n);
  }
  if (!live.some((i) => own.has(i.specId))) return 0n;
  // Original prices in hundredths, as `times` adds them.
  let cents = 0n;
  let pieces = 0;
  for (const item of live) {
    if (!item.memberProposed || own.has(item.specId)) continue;
    const other = proposed.find((x) => x.specs.some((s) => s.id === item.specId));
    const spec = other?.specs.find((s) => s.id === item.specId);
    const price = spec?.priceOriginal || other?.priceOriginal || '0';
    const [whole, fraction = ''] = price.split('.');
    cents += BigInt(whole + fraction.padEnd(2, '0').slice(0, 2)) * BigInt(item.quantity);
    pieces += item.quantity;
  }
  let after = 0n;
  if (p.feeKind === ProxyFeeKind.FIXED) after = p.feeAmount * BigInt(pieces);
  else if (p.feeKind === ProxyFeeKind.PERCENT && cents > 0n) {
    const rate = vip && p.vipRate ? p.vipRate : p.rate;
    const subtotal = `${cents / 100n}.${(cents % 100n).toString().padStart(2, '0')}`;
    const twd = convertPrice(subtotal, rate, p.mode, p.digits);
    const kept = twd === null ? null : percentOf(twd, p);
    // Too large to convert: taking it for 0 would name the whole fee.
    if (kept === null) return 0n;
    after = kept;
  }
  return order.proxyFee - after;
}
