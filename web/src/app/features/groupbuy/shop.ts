import { timestampDate } from '@bufbuild/protobuf/wkt';

import { LifecycleStatus } from '../../core/api/gen/buygo/v1/common_pb';
import {
  PaymentTiming,
  type GroupBuy,
  type Order,
  type Product,
  type ProductSpec,
} from '../../core/api/gen/buygo/v1/groupbuy_pb';
import type { SpecBounds } from '../../core/groupbuy/cart';
import { formatPrice, formatTwd } from '../../core/groupbuy/money-format';
import type { UiStripState } from '../../shared/ui/status-strip/status-strip';
import { formatTaipeiDeadline } from '../../shared/utils/taipei-time';

/**
 * The longest spec name (in characters) that still lays a product's specs out
 * in columns (two on a phone, three on a computer); one longer name puts every
 * spec of that product on its own row (frontend.md 團購頁的規則).
 */
export const SPEC_NAME_COLUMN_MAX = 6;

/** The last stretch before the deadline that the strip shows in amber. */
export const CLOSING_WINDOW_MS = 24 * 60 * 60 * 1000;

const DAY_MS = 24 * 60 * 60 * 1000;

/** A product without variants: its only spec is the default one (A-1e). */
export function isPlainProduct(product: Product): boolean {
  return product.specs.length === 1 && product.specs[0].isDefault;
}

/** Whether every spec name is short enough for columns. */
export function specsInColumns(product: Product): boolean {
  return product.specs.every((s) => [...s.name].length <= SPEC_NAME_COLUMN_MAX);
}

/** NT$280, or NT$280 起 when the specs cost different amounts. */
export function priceLabel(product: Product): string {
  const prices = product.specs.map((s) => s.priceFinal);
  if (prices.length === 0) return formatTwd(product.priceFinal);
  let min = prices[0];
  let max = prices[0];
  for (const p of prices) {
    if (p < min) min = p;
    if (p > max) max = p;
  }
  return min === max ? formatTwd(min) : `${formatTwd(min)} 起`;
}

/** 剩 3, 已售完, or 不限量 (the spec's cap over everyone). */
export function availabilityText(spec: ProductSpec): string {
  if (spec.remaining === undefined) return '不限量';
  return spec.remaining > 0 ? `剩 ${spec.remaining}` : '已售完';
}

/** 剩 3 · 每人限購 2: availability, plus the per-person limit when one is set. */
export function specNote(spec: ProductSpec): string {
  const limit = spec.perPersonLimit === undefined ? '' : ` · 每人限購 ${spec.perPersonLimit}`;
  return availabilityText(spec) + limit;
}

/**
 * Why plus stopped (UiStepper maxReason): 每人限購 2 or 只剩 3. Nothing when
 * none at all may be added: the spec's note already says 已售完.
 */
export function maxReasonText(bounds: SpecBounds): string {
  if (bounds.max === undefined || bounds.max === 0) return '';
  if (bounds.maxReason === 'PER_PERSON_LIMIT') return `每人限購 ${bounds.max}`;
  return `只剩 ${bounds.max}`;
}

export function paymentTimingLabel(timing: PaymentTiming | undefined): string {
  if (timing === PaymentTiming.AT_ORDER) return '訂時先收';
  if (timing === PaymentTiming.AT_DELIVERY) return '出貨時收';
  return '';
}

/** 小安 主辦 · ¥1 = NT$0.215 · 訂時先收 */
export function groupBuyMeta(gb: GroupBuy): string {
  const s = gb.settings;
  const parts: string[] = [];
  if (gb.creator?.displayName) parts.push(`${gb.creator.displayName} 主辦`);
  if (s && s.sourceCurrency && s.sourceCurrency !== 'TWD' && s.exchangeRate) {
    parts.push(`${formatPrice(s.sourceCurrency, '1')} = NT$${s.exchangeRate}`);
  }
  const timing = paymentTimingLabel(s?.paymentTiming);
  if (timing) parts.push(timing);
  return parts.join(' · ');
}

export interface StripView {
  state: UiStripState;
  /** The strip's small label: 草稿 or 已封存 when not merely closed, else the state's. */
  label: string;
  headline: string;
  deadline: string;
}

const STRIP_LABELS: Record<UiStripState, string> = {
  open: '開放中',
  closing: '最後 24 小時',
  closed: '已截止',
};

/** Whether members can still change quantities, as of `now`. */
export function isOpen(gb: GroupBuy, now: Date): boolean {
  if (gb.effectiveStatus !== LifecycleStatus.OPEN) return false;
  const deadline = gb.settings?.deadline;
  return !deadline || now.getTime() < timestampDate(deadline).getTime();
}

/** The status strip at the top of the page (StatusStrips). */
export function stripView(gb: GroupBuy, now: Date): StripView {
  const ts = gb.settings?.deadline;
  const deadline = ts ? timestampDate(ts) : undefined;
  const deadlineText = deadline ? formatTaipeiDeadline(deadline, now) : '沒有設定';
  if (!isOpen(gb, now)) {
    const draft = gb.effectiveStatus === LifecycleStatus.DRAFT;
    const archived = gb.effectiveStatus === LifecycleStatus.ARCHIVED;
    return {
      state: 'closed',
      label: draft ? '草稿' : archived ? '已封存' : STRIP_LABELS.closed,
      headline: draft ? '還沒開放' : '無法再下單',
      deadline: deadlineText,
    };
  }
  if (!deadline) {
    return {
      state: 'open',
      label: STRIP_LABELS.open,
      headline: '不限時間',
      deadline: deadlineText,
    };
  }
  const left = timeLeft(deadline, now);
  return left.closing
    ? {
        state: 'closing',
        label: STRIP_LABELS.closing,
        headline: left.text,
        deadline: closingDeadline(deadline, now),
      }
    : { state: 'open', label: STRIP_LABELS.open, headline: left.text, deadline: deadlineText };
}

/**
 * Time to a deadline still ahead: 還有 15 天, or within the last 24 hours
 * (closing, shown amber) 剩 5 小時 12 分 / 不到 1 分鐘.
 */
export function timeLeft(deadline: Date, now: Date): { closing: boolean; text: string } {
  const left = deadline.getTime() - now.getTime();
  if (left <= CLOSING_WINDOW_MS) {
    const minutes = Math.floor(left / 60000);
    const text =
      minutes < 1 ? '不到 1 分鐘' : `剩 ${Math.floor(minutes / 60)} 小時 ${minutes % 60} 分`;
    return { closing: true, text };
  }
  return { closing: false, text: `還有 ${Math.floor(left / DAY_MS)} 天` };
}

/** 今天 23:59 or 明天 01:00 (Taipei days). */
export function closingDeadline(deadline: Date, now: Date): string {
  const hm = formatTaipeiDeadline(deadline, now).slice(-5);
  const day = (d: Date) => Math.floor((d.getTime() + 8 * 60 * 60 * 1000) / DAY_MS);
  return `${day(deadline) === day(now) ? '今天' : '明天'} ${hm}`;
}

/**
 * Where 下一步 goes: the notice while the group buy has one that this
 * member's order has not agreed to, otherwise pickup and contact (3-10).
 */
export function nextStepPath(gb: GroupBuy, order: Order | undefined): string {
  const needsNotice = !!gb.settings?.noticeText.trim() && !order?.noticeAgreedAt;
  return `/g/${gb.id}/${needsNotice ? 'notice' : 'checkout'}`;
}

/** The button to that step, named after the page it opens. */
export function nextStepLabel(gb: GroupBuy, order: Order | undefined): string {
  return nextStepPath(gb, order).endsWith('/notice') ? '下一步：注意事項' : '下一步：取貨與聯絡';
}

/**
 * An outside link that is safe to open: http(s) only, with the domain to
 * show beside it (frontend.md 外部內容). Undefined for anything else.
 */
export function externalLink(url: string): { href: string; domain: string } | undefined {
  if (!url) return undefined;
  try {
    const u = new URL(url);
    if (u.protocol !== 'https:' && u.protocol !== 'http:') return undefined;
    return { href: u.href, domain: u.hostname.replace(/^www\./, '') };
  } catch {
    return undefined;
  }
}

/** HEATTECH 圓領長袖・黑 M, or the product name alone for a plain product. */
export function lineName(product: Product, spec: ProductSpec): string {
  return spec.isDefault || !spec.name ? product.name : `${product.name}・${spec.name}`;
}

export interface SummaryLine {
  specId: string;
  name: string;
  quantity: number;
  /** price_final × quantity, an estimate like the total. */
  amount: bigint;
}

/** The chosen specs in product order, for the summary (ShopDesktop). */
export function summaryLines(
  products: readonly Product[],
  quantities: ReadonlyMap<string, number>,
): SummaryLine[] {
  const out: SummaryLine[] = [];
  for (const p of products) {
    for (const s of p.specs) {
      const quantity = quantities.get(s.id) ?? 0;
      if (quantity > 0) {
        out.push({
          specId: s.id,
          name: lineName(p, s),
          quantity,
          amount: s.priceFinal * BigInt(quantity),
        });
      }
    }
  }
  return out;
}

/** How many of a product's units are chosen. */
export function productCount(product: Product, quantities: ReadonlyMap<string, number>): number {
  let n = 0;
  for (const s of product.specs) n += quantities.get(s.id) ?? 0;
  return n;
}
