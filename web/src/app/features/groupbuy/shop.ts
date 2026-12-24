import { timestampDate } from '@bufbuild/protobuf/wkt';

import { LifecycleStatus } from '../../core/api/gen/buygo/v1/common_pb';
import {
  PaymentTiming,
  type GroupBuy,
  type Order,
  type Product,
  type ProductSpec,
} from '../../core/api/gen/buygo/v1/groupbuy_pb';
import {
  isVipPrice,
  memberPrice,
  specGoods,
  type Priced,
  type SpecBounds,
} from '../../core/groupbuy/cart';
import { formatPrice, formatTwd, groupDigits } from '../../core/groupbuy/money-format';
import type { UiTagTone } from '../../shared/ui/tag/tag';
import { formatDeadline, formatTime, isSameDay } from '../../shared/utils/local-time';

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

/** 「VIP 價 」 before a price that is this member's VIP price (VP-08), else nothing. */
export function vipLead(item: Priced, vip: boolean): string {
  return isVipPrice(item, vip) ? 'VIP 價 ' : '';
}

/**
 * NT$280, or NT$280 起 when the specs cost different amounts; a VIP's own
 * prices, said to be VIP 價.
 */
export function priceParts(product: Product, vip = false): { lead: string; amount: string } {
  const prices = product.specs.map((s) => memberPrice(s, vip));
  if (prices.length === 0) {
    return {
      lead: vipLead(product, vip).trim(),
      amount: formatTwd(memberPrice(product, vip)),
    };
  }
  const lead = product.specs.some((s) => isVipPrice(s, vip)) ? 'VIP 價' : '';
  let min = prices[0];
  let max = prices[0];
  for (const p of prices) {
    if (p < min) min = p;
    if (p > max) max = p;
  }
  return { lead, amount: min === max ? formatTwd(min) : `${formatTwd(min)} 起` };
}

/**
 * 一套 NT$2,640 · ¥12,000: what one bundle costs (the VIP's own price, said to
 * be VIP 價), then the original price when it is not in NT$ already.
 */
export function bundlePrice(
  product: Product,
  vip = false,
  sourceCurrency = '',
): { lead: string; amount: string } {
  const item = {
    priceFinal: product.bundle?.priceTotal ?? 0n,
    vipPriceFinal: product.bundle?.vipPriceTotal,
  };
  const original =
    sourceCurrency && sourceCurrency !== 'TWD'
      ? ` · ${formatPrice(sourceCurrency, product.priceOriginal)}`
      : '';
  return {
    lead: vipLead(item, vip).trim(),
    amount: `一套 ${formatTwd(memberPrice(item, vip))}${original}`,
  };
}

/** How many bundles of the product are open: a failed one no longer counts (BD-38). */
export function openBundleCount(product: Product): number {
  return product.bundle?.bundles.filter((b) => !b.failed).length ?? 0;
}

/** How many pieces of the open bundles are still nobody's. */
export function claimablePieces(product: Product): number {
  let n = 0;
  for (const b of product.bundle?.bundles ?? []) {
    if (b.settled || b.failed) continue;
    for (const s of product.specs) {
      const taken = b.pieces.find((p) => p.specId === s.id)?.claimed ?? 0;
      n += Math.max((s.bundleQuantity ?? 0) - taken, 0);
    }
  }
  return n;
}

/** What stands where a claim's amount would under whole-order pricing: it has none of its own. */
export const WHOLE_ORDER_AMOUNT = '整單結算';

/** The amount beside a summary line: a bundle claim has none of its own under whole-order pricing. */
export function lineAmount(line: SummaryLine, wholeOrder: boolean): string {
  return line.bundleId && wholeOrder ? WHOLE_ORDER_AMOUNT : groupDigits(line.amount.toString());
}

/** Why the estimate differs from the price shown: held pieces keep theirs (VP-03). */
export function heldNote(pieces: number): string {
  return pieces > 0 ? `已訂的 ${pieces} 件照下單時的單價` : '';
}

/** 剩 3, 已售完, or 不限量 (the spec's cap over everyone). */
export function availabilityText(spec: ProductSpec): string {
  if (spec.remaining === undefined) return '不限量';
  return spec.remaining > 0 ? `剩 ${spec.remaining}` : '已售完';
}

/** With this many left or fewer, 剩 N is said in yellow (decisions.md 113). */
export const LOW_STOCK = 5;

/** Few are left: 1 to 5. Sold out and no cap are not "few". */
export function isLowStock(spec: ProductSpec): boolean {
  return spec.remaining !== undefined && spec.remaining > 0 && spec.remaining <= LOW_STOCK;
}

/** ' · 每人限購 2' after the availability, or nothing when no limit is set. */
export function limitNote(spec: ProductSpec): string {
  return spec.perPersonLimit === undefined ? '' : ` · 每人限購 ${spec.perPersonLimit}`;
}

/**
 * Why plus stopped (UiStepper maxReason): 每人限購 2, 只剩 3 or 最多 100,000.
 * Nothing when none at all may be added: the spec's note already says 已售完.
 */
export function maxReasonText(bounds: SpecBounds): string {
  if (bounds.max === undefined || bounds.max === 0) return '';
  if (bounds.maxReason === 'PER_PERSON_LIMIT') return `每人限購 ${bounds.max}`;
  if (bounds.maxReason === 'LINE_LIMIT') return `最多 ${groupDigits(String(bounds.max))}`;
  return `只剩 ${bounds.max}`;
}

export function paymentTimingLabel(timing: PaymentTiming | undefined): string {
  if (timing === PaymentTiming.AT_ORDER) return '訂時先收';
  if (timing === PaymentTiming.AT_DELIVERY) return '出貨時收';
  return '';
}

/** One cell under the page's name: 截止 over 1/18（一）13:00. */
export interface Fact {
  label: string;
  value: string;
}

/**
 * What the page says about the group buy under its name: 截止 (沒有設定 without
 * a deadline), 匯率 ¥1 = NT$0.215 (only when the prices are not in NT$; a VIP
 * reads VIP 匯率 and their own), 收款
 * 訂時先收 (when set) and 主辦 小安.
 */
export function groupBuyFacts(gb: GroupBuy, now: Date): Fact[] {
  const s = gb.settings;
  const facts: Fact[] = [{ label: '截止', value: stripView(gb, now).deadline }];
  if (s && s.sourceCurrency && s.sourceCurrency !== 'TWD' && s.exchangeRate) {
    const own = gb.viewerIsVip && !!gb.vipExchangeRate;
    const rate = own ? gb.vipExchangeRate : s.exchangeRate;
    facts.push({
      label: own ? 'VIP 匯率' : '匯率',
      value: `${formatPrice(s.sourceCurrency, '1')} = NT$${rate}`,
    });
  }
  const timing = paymentTimingLabel(s?.paymentTiming);
  if (timing) facts.push({ label: '收款', value: timing });
  if (gb.creator?.displayName) facts.push({ label: '主辦', value: gb.creator.displayName });
  return facts;
}

/** Where the group buy stands: open, in its last 24 hours, or taking no orders. */
export type StripState = 'open' | 'closing' | 'closed';

export interface StripView {
  state: StripState;
  /** The tag: 草稿 or 已封存 when not merely closed, else the state's. */
  label: string;
  /** 還有 15 天, 剩 5 小時 12 分, 不限時間, 無法再下單, 還沒開放 */
  headline: string;
  deadline: string;
}

const STRIP_LABELS: Record<StripState, string> = {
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

/** The state line under the page's name, and the deadline as the page writes it. */
export function stripView(gb: GroupBuy, now: Date): StripView {
  const ts = gb.settings?.deadline;
  const deadline = ts ? timestampDate(ts) : undefined;
  const deadlineText = deadline ? formatDeadline(deadline, now) : '沒有設定';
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

const STATE_TONES: Record<StripState, UiTagTone> = {
  open: 'selected',
  closing: 'warn',
  closed: 'closed',
};

/**
 * The look of the state's tag. 已截止 is the stamp of a result; a draft and an
 * archived one are not a result, so theirs is the plain grey tag.
 */
export function stateTone(view: StripView): UiTagTone {
  const stamp = view.state !== 'closed' || view.label === STRIP_LABELS.closed;
  return stamp ? STATE_TONES[view.state] : 'neutral';
}

/** The words beside the tag: 還有 15 天截止 while a deadline is ahead, else the headline. */
export function stateWords(view: StripView): string {
  const counting = view.state !== 'closed' && view.headline !== '不限時間';
  return counting ? `${view.headline}截止` : view.headline;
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

/** 今天 23:59 or 明天 01:00 (the device's days and time). */
export function closingDeadline(deadline: Date, now: Date): string {
  return `${isSameDay(deadline, now) ? '今天' : '明天'} ${formatTime(deadline)}`;
}

/**
 * Where 下一步 goes: the notice while the group buy has one that this
 * member's order has not agreed to, otherwise pickup and contact.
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
 * An outside link that is safe to open: https only, with the domain to
 * show beside it (frontend.md 外部內容). Undefined for anything else.
 */
export function externalLink(url: string): { href: string; domain: string } | undefined {
  if (!url) return undefined;
  try {
    const u = new URL(url);
    if (u.protocol !== 'https:') return undefined;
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
  /** Set on a bundle claim (ProposedLine.bundleId), never on a chosen spec. */
  bundleId?: string;
  name: string;
  quantity: number;
  /** What this many costs the member (specGoods), an estimate like the total. */
  amount: bigint;
}

/** The chosen specs in product order, for the summary. */
export function summaryLines(
  products: readonly Product[],
  quantities: ReadonlyMap<string, number>,
  vip = false,
  order?: Order,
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
          amount: specGoods(s, quantity, order, vip),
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
