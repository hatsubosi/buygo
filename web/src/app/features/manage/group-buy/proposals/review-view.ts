import {
  PricingMode,
  ProxyFeeKind,
  RoundingMethod,
  type GroupBuy,
  type Order,
  type Product,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { ITEM_FAILED } from '../../../../core/groupbuy/enum-values';
import { formatPrice, formatTwd } from '../../../../core/groupbuy/money-format';
import { convertPrice, type RoundMode } from '../../../../core/groupbuy/price-convert';
import { parsePrice } from '../../../../shared/utils/amount';

/** How a group buy turns a proposed product's original price into NT$. */
export interface Pricer {
  wholeOrder: boolean;
  currency: string;
  /** The quote rate, and the VIP rate when the group buy has one. */
  rate: string;
  vipRate: string;
  mode: RoundMode;
  digits: number;
  feeKind: ProxyFeeKind;
  feeAmount: bigint;
  feePercent: string;
}

export function pricerOf(gb: GroupBuy): Pricer {
  const s = gb.settings;
  const method = s?.rounding?.method;
  return {
    wholeOrder: s?.pricingMode === PricingMode.WHOLE_ORDER,
    currency: s?.sourceCurrency || 'TWD',
    rate: s?.exchangeRate ?? '',
    vipRate: gb.vipExchangeRate ?? '',
    // Without a rounding set, the server rounds down to whole NT$.
    mode:
      method === RoundingMethod.CEIL ? 'ceil' : method === RoundingMethod.ROUND ? 'round' : 'floor',
    digits: method ? (s?.rounding?.digit ?? 0) : 0,
    feeKind: s?.proxy?.feeKind ?? ProxyFeeKind.NONE,
    feeAmount: s?.proxy?.feeAmount ?? 0n,
    feePercent: s?.proxy?.feePercent ?? '',
  };
}

/** "2.5" as the rate "0.0250": the percent moved two places, never through a float. */
function asFraction(percent: string): string {
  const [whole, fraction = ''] = percent.split('.');
  const hundredths = (BigInt(whole || 0) * 100n + BigInt(fraction.padEnd(2, '0').slice(0, 2)))
    .toString()
    .padStart(5, '0');
  return `${hundredths.slice(0, -4)}.${hundredths.slice(-4)}`;
}

/** The percent fee on a whole-NT$ amount, rounded as the group buy rounds (PX-24, PX-27). */
function percentOf(twd: bigint, p: Pricer): bigint | null {
  return twd === 0n ? 0n : convertPrice(twd.toString(), asFraction(p.feePercent), p.mode, p.digits);
}

/** One piece under per-item pricing: what it costs and its proxy fee. */
export function unitOf(
  p: Pricer,
  price: string,
  vip: boolean,
): { unit: bigint; fee: bigint } | null {
  const unit = convertPrice(price, vip && p.vipRate ? p.vipRate : p.rate, p.mode, p.digits);
  if (unit === null) return null;
  if (p.feeKind === ProxyFeeKind.FIXED) return { unit, fee: p.feeAmount };
  if (p.feeKind !== ProxyFeeKind.PERCENT) return { unit, fee: 0n };
  const fee = percentOf(unit, p);
  return fee === null ? null : { unit, fee };
}

/** price × quantity as a decimal string, exactly. */
function times(price: string, quantity: number): string {
  const [whole, fraction = ''] = price.split('.');
  const cents = BigInt(whole + fraction.padEnd(2, '0').slice(0, 2)) * BigInt(quantity);
  const rest = (cents % 100n).toString().padStart(2, '0');
  return rest === '00' ? `${cents / 100n}` : `${cents / 100n}.${rest}`;
}

/**
 * The line under the accept dialog's fields: 「單價 NT$2,720、代購費 NT$82，共
 * NT$5,604」, or under whole-order pricing the subtotal in the source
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
  const fee = one.fee > 0n ? `、代購費 ${formatTwd(one.fee)}` : '';
  return `單價 ${formatTwd(one.unit)}${fee}，共 ${formatTwd(total)}`;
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
