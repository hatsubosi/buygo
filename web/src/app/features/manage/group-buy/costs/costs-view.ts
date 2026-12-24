import {
  type Cost,
  type CostShare,
  CostKind,
  type GetProfitSummaryResponse,
  PickupType,
  type PickupOption,
  type RepriceRow,
  SplitMethod,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { formatPrice, groupDigits } from '../../../../core/groupbuy/money-format';
import type { UiTagTone } from '../../../../shared/ui/tag/tag';
import { isAboveZero, parseAmount, parseRate } from '../../../../shared/utils/amount';
import { PICKUP_LABELS } from '../../../groupbuy/checkout';

/**
 * Pure helpers of 費用與獲利. Every amount shown comes from
 * the server (ListCosts, PreviewCostShare, RepriceOrders, GetProfitSummary);
 * nothing is added up here except head counts.
 */

export const KIND_LABELS: Record<number, string> = {
  [CostKind.OVERSEAS_SHIPPING]: '海外運送',
  [CostKind.INTERNATIONAL_SHIPPING]: '國際運費',
  [CostKind.CUSTOMS]: '關稅',
  [CostKind.OTHER]: '其他',
};

export const KINDS = [
  CostKind.OVERSEAS_SHIPPING,
  CostKind.INTERNATIONAL_SHIPPING,
  CostKind.CUSTOMS,
  CostKind.OTHER,
];

export const SPLIT_LABELS: Record<number, string> = {
  [SplitMethod.BY_AMOUNT]: '按商品金額比例',
  [SplitMethod.PER_HEAD]: '按人頭平分',
  [SplitMethod.BY_QUANTITY]: '按件數',
};

export const SPLITS = [SplitMethod.BY_AMOUNT, SplitMethod.PER_HEAD, SplitMethod.BY_QUANTITY];

/** The choice 「不分攤」 of how a cost is shared; the others are the split methods' numbers. */
export const NOT_SHARED = 'none';

/** How a cost is shared, as the four-way switch offers it: not at all, or one of the three ways. */
export const HOWS: { value: string; label: string }[] = [
  { value: NOT_SHARED, label: '不分攤' },
  ...SPLITS.map((s) => ({ value: String(s), label: SPLIT_LABELS[s] })),
];

/** A signed whole-dollar amount without the currency: 1,950 or -40. */
export function plain(amount: bigint): string {
  return amount < 0n ? `-${groupDigits((-amount).toString())}` : groupDigits(amount.toString());
}

/** A signed TWD amount: NT$1,950 or -NT$40. */
export function twd(amount: bigint): string {
  return amount < 0n ? `-NT$${groupDigits((-amount).toString())}` : `NT$${plain(amount)}`;
}

/** The cost as entered: ¥1,800 or NT$3,200. */
export function costAmount(c: Cost): string {
  return formatPrice(c.currency, c.amount);
}

/**
 * A cost's name in the profit list. A foreign-currency cost shows how its TWD
 * amount came about: 「海外運送 ¥1,800 × 0.200」; an estimated share adds （預估中）.
 */
export function costLabel(c: Cost, rate: string): string {
  const formula = c.currency && c.currency !== 'TWD' && rate ? ` ${costAmount(c)} × ${rate}` : '';
  return c.name + formula + (costState(c) === 'preview' ? '（預估中）' : '');
}

export type CostState = 'absorbed' | 'preview' | 'confirmed';

export function costState(c: Cost): CostState {
  if (c.shareConfirmedAt) return 'confirmed';
  return c.shared ? 'preview' : 'absorbed';
}

export const STATE_VIEW: Record<CostState, { label: string; tone: UiTagTone | '' }> = {
  absorbed: { label: '主辦人吸收', tone: '' },
  preview: { label: '預估中', tone: 'warn' },
  confirmed: { label: '已確定分攤', tone: 'done' },
};

export interface ShareRow {
  name: string;
  amount: string;
}

/** Rows of a share table, as the server ordered them (member name, then order). */
export function shareRows(shares: readonly CostShare[], approx = false): ShareRow[] {
  return shares.map((s) => ({
    name: s.user?.displayName ?? '',
    amount: (approx ? '約 ' : '') + plain(s.amount),
  }));
}

/** 「自取 0、店到店 60、宅配 120」 for the note under the cost table. */
export function shippingNote(options: readonly PickupOption[]): string {
  return [PickupType.SELF, PickupType.STORE, PickupType.HOME]
    .map((t) => options.find((o) => o.type === t))
    .filter((o): o is PickupOption => !!o)
    .map((o) => `${PICKUP_LABELS[o.type] ?? ''} ${plain(o.fee)}`)
    .join('、');
}

/** Up to 10 integer digits and 2 decimals, greater than 0 (money.ParsePrice). */
const AMOUNT_INTEGER_DIGITS = 10;
const AMOUNT_DECIMALS = 2;
/** The longest cost name (the table's CHECK). */
export const MAX_COST_NAME = 100;

export interface CostDraft {
  kind: CostKind;
  name: string;
  amount: string;
  currency: string;
  shared: boolean;
  split: SplitMethod;
}

export type CostField = 'kind' | 'name' | 'amount';

/** What is wrong with each cost field; empty when it can be sent (CO-06). */
export function costErrors(d: CostDraft): Partial<Record<CostField, string>> {
  const out: Partial<Record<CostField, string>> = {};
  if (!KINDS.includes(d.kind)) out.kind = '請選擇費用類別';
  const name = d.name.trim();
  if (!name) out.name = '請填寫費用名稱';
  else if ([...name].length > MAX_COST_NAME) out.name = `名稱最多 ${MAX_COST_NAME} 個字`;
  // A sign is read so that a negative amount is told to be above 0, not to have too many decimals.
  const amount = parseAmount(d.amount, { maxDecimals: AMOUNT_DECIMALS, allowNegative: true });
  if (!d.amount.trim()) out.amount = '請填寫金額';
  else if (amount === null) {
    out.amount =
      parseAmount(d.amount, { maxDecimals: 99, allowNegative: true }) === null
        ? '金額要是數字'
        : '金額最多兩位小數';
  } else if (amount.startsWith('-') || !/[1-9]/.test(amount)) out.amount = '金額要大於 0';
  else if (amount.split('.')[0].length > AMOUNT_INTEGER_DIGITS) out.amount = '金額的整數最多十位';
  return out;
}

function invalidAmount(): never {
  throw new Error('costInput: the amount is not valid');
}

/** The CostInput to send; call only when costErrors is empty. */
export function costInput(d: CostDraft) {
  return {
    kind: d.kind,
    name: d.name.trim(),
    amount: parseAmount(d.amount, { maxDecimals: AMOUNT_DECIMALS }) ?? invalidAmount(),
    currency: d.currency,
    shared: d.shared,
    splitMethod: d.split,
  };
}

/** The draft of an existing cost, for 編輯 and the table's switches. */
export function costDraft(c: Cost): CostDraft {
  return {
    kind: c.kind,
    name: c.name,
    amount: c.amount,
    currency: c.currency,
    shared: c.shared,
    split: c.splitMethod === SplitMethod.UNSPECIFIED ? SplitMethod.BY_AMOUNT : c.splitMethod,
  };
}

/** A quote rate (required) or an actual rate (optional): '' when fine. */
export function rateError(value: string, required: boolean): string {
  const v = value.trim();
  if (!v) return required ? '請填寫報價匯率' : '';
  const parsed = parseRate(v);
  return parsed !== null && isAboveZero(parsed) ? '' : '匯率最多六位小數，要大於 0';
}

export interface RepriceSummary {
  people: number;
  oldTotal: string;
  newTotal: string;
  /** New difference below 0: the organizer owes them. */
  refunds: number;
  /** New difference above 0: they still owe. */
  due: number;
  /** 代購費合計 before and after; undefined when there is none either way. */
  fee?: { before: string; after: string };
}

export function repriceSummary(res: {
  rows: readonly RepriceRow[];
  oldGoodsTotal: bigint;
  newGoodsTotal: bigint;
  oldProxyFeeTotal?: bigint;
  newProxyFeeTotal?: bigint;
}): RepriceSummary {
  const before = res.oldProxyFeeTotal ?? 0n;
  const after = res.newProxyFeeTotal ?? 0n;
  return {
    people: res.rows.length,
    oldTotal: plain(res.oldGoodsTotal),
    newTotal: plain(res.newGoodsTotal),
    refunds: res.rows.filter((r) => r.newDifference < 0n).length,
    due: res.rows.filter((r) => r.newDifference > 0n).length,
    fee: before || after ? { before: plain(before), after: plain(after) } : undefined,
  };
}

export interface RepriceLine {
  orderId: string;
  name: string;
  oldPayable: string;
  change: string;
  newPayable: string;
  confirmed: string;
  /** 另有 860 待確認; empty when nothing waits. */
  pending: string;
  difference: { label: string; tone: 'warn' | 'info' | 'plain' };
}

export function repriceLines(rows: readonly RepriceRow[]): RepriceLine[] {
  return rows.map((r) => ({
    orderId: r.orderId,
    name: r.user?.displayName ?? '',
    oldPayable: plain(r.oldPayable),
    change: r.payableChange > 0n ? `+${plain(r.payableChange)}` : plain(r.payableChange),
    newPayable: plain(r.newPayable),
    confirmed: plain(r.confirmedAmount),
    pending: r.pendingAmount > 0n ? `另有 ${plain(r.pendingAmount)} 待確認` : '',
    difference:
      r.newDifference > 0n
        ? { label: `應補 ${plain(r.newDifference)}`, tone: 'warn' }
        : r.newDifference < 0n
          ? { label: `應退 ${plain(-r.newDifference)}`, tone: 'info' }
          : { label: '已付清', tone: 'plain' },
  }));
}

export interface ProfitLine {
  label: string;
  value: string;
  muted?: boolean;
  strong?: boolean;
}

export interface ProfitView {
  revenue: ProfitLine[];
  cost: ProfitLine[];
  profit: string;
  negative: boolean;
  /** 還沒填實際結匯匯率，暫用報價匯率; empty when the actual rate was used. */
  rateNote: string;
}

/** The profit estimate as GetProfitSummary gives it (CO-08); no original-currency totals. */
export function profitView(p: GetProfitSummaryResponse): ProfitView {
  const revenue: ProfitLine[] = [{ label: '商品', value: plain(p.goodsRevenue) }];
  if (p.proxyFeeRevenue !== 0n) {
    revenue.push({ label: '代購費', value: plain(p.proxyFeeRevenue) });
  }
  revenue.push({ label: '已確定的分攤', value: plain(p.shareRevenue) });
  if (p.adjustments !== 0n) revenue.push({ label: '加減項', value: plain(p.adjustments) });
  revenue.push(
    { label: '收入合計', value: plain(p.revenue), strong: true },
    { label: '其中已確認收款', value: plain(p.confirmedPayments), muted: true },
    { label: '另代收國內運費（不計入獲利）', value: plain(p.shippingCollected), muted: true },
  );
  const cost: ProfitLine[] = [
    { label: `商品（依 ${p.rateUsed}）`, value: plain(p.goodsCost) },
    ...p.costs.map((c) => ({
      label: costLabel(c, p.rateUsed),
      value: plain(c.amountTwd),
    })),
    { label: '成本合計', value: plain(p.cost), strong: true },
  ];
  return {
    revenue,
    cost,
    profit: twd(p.profit),
    negative: p.profit < 0n,
    rateNote: p.usedQuoteRate ? '還沒填實際結匯匯率，暫用報價匯率' : '',
  };
}
