import {
  PricingMode,
  ProxyFeeKind,
  RoundingMethod,
  type GroupBuy,
} from '../api/gen/buygo/v1/groupbuy_pb';
import { convertPrice, type RoundMode } from './price-convert';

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
export function percentOf(twd: bigint, p: Pricer): bigint | null {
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
