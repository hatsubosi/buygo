import { create } from '@bufbuild/protobuf';
import { timestampDate } from '@bufbuild/protobuf/wkt';
import {
  ContactPlatform,
  type Payment,
  PaymentRecordStatus,
  PaymentStatus,
} from '../../../../core/api/gen/buygo/v1/common_pb';
import {
  type GroupBuy,
  type Order,
  type OrderItem,
  OrderFilter,
  OrderItemStatus,
  PickupType,
  type Product,
  DesiredQuantitySchema,
  type DesiredQuantity,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { isVipPrice, memberPrice } from '../../../../core/groupbuy/cart';
import { formatTwd } from '../../../../core/groupbuy/money-format';
import type { ContactDraft } from '../../../../core/groupbuy/order-draft';
import type { UiTagTone } from '../../../../shared/ui/tag/tag';
import {
  accountDigits,
  isExternalStore,
  optionOf,
  PICKUP_LABELS,
} from '../../../groupbuy/checkout';
import { MAX_AMOUNT, parseAmount } from '../../../../shared/utils/amount';
import { formatDateTime } from '../../../../shared/utils/local-time';
import {
  amountRows,
  ITEM_STATUS,
  PAYMENT_METHOD_LABELS,
  PAYMENT_STATUS,
} from '../../../groupbuy/my-order';
import type { UiStation } from '../../../../shared/ui/stations/stations';
import { stationsOf } from '../progress/progress.store';

/**
 * Pure helpers of 訂單 and 調整訂單. Every amount comes from
 * the server's Order; only piece counts are added up here.
 */

/** The filter chips, in order; 「全部」 is key 0 of filter_counts. */
export const FILTERS: { filter: OrderFilter; label: string }[] = [
  { filter: OrderFilter.UNSPECIFIED, label: '全部' },
  { filter: OrderFilter.DELIVERABLE, label: '有貨可出' },
  { filter: OrderFilter.NOT_FULLY_PAID, label: '未付清' },
  { filter: OrderFilter.NO_PICKUP_CHOSEN, label: '還沒選取貨方式' },
  { filter: OrderFilter.STORE_SYSTEM_PENDING, label: '待填超商資料' },
];

/** The pieces of an order in one status. */
function piecesIn(items: readonly OrderItem[], status: OrderItemStatus): number {
  return items.filter((i) => i.status === status).reduce((t, i) => t + i.quantity, 0);
}

/** Where an order's pieces are: the five stops on the way (ui-stations). */
export function orderStations(items: readonly OrderItem[]): UiStation[] {
  return stationsOf((status) => piecesIn(items, status));
}

/** The pieces in the two statuses that are no stop: 「未下單 4」「失敗 1」, only those above 0. */
export function offRoute(items: readonly OrderItem[]): { text: string; bad: boolean }[] {
  return [OrderItemStatus.UNORDERED, OrderItemStatus.FAILED]
    .map((status) => ({ status, n: piecesIn(items, status) }))
    .filter((x) => x.n > 0)
    .map((x) => ({
      text: `${ITEM_STATUS[x.status].label} ${x.n}`,
      bad: x.status === OrderItemStatus.FAILED,
    }));
}

/** 出貨 needs an item that arrived in Taiwan. */
export function canDeliver(order: Order): boolean {
  return order.items.some((i) => i.status === OrderItemStatus.ARRIVED_DOMESTIC);
}

export interface PaymentCell {
  label: string;
  tone: UiTagTone;
  /** 應補 NT$85 / 溢付 NT$60; empty when settled or nothing paid. */
  amount: string;
  /** 有 1 筆 NT$860 待確認; empty when nothing waits. */
  pending: string;
}

export function paymentCell(order: Order): PaymentCell {
  const s = order.summary;
  const status = s?.status ?? PaymentStatus.UNPAID;
  const view = PAYMENT_STATUS[status] ?? PAYMENT_STATUS[PaymentStatus.UNPAID];
  const diff = s?.difference ?? 0n;
  let amount = '';
  if (status === PaymentStatus.PARTIAL && diff > 0n) amount = `應補 ${formatTwd(diff)}`;
  if (status === PaymentStatus.OVERPAID && diff < 0n) amount = formatTwd(-diff);
  const waiting = order.payments.filter((p) => p.status === PaymentRecordStatus.PENDING).length;
  const pending = waiting > 0 && s ? `有 ${waiting} 筆 ${formatTwd(s.pendingAmount)} 待確認` : '';
  return { label: view.label, tone: view.tone, amount, pending };
}

export interface PickupCell {
  text: string;
  /** The chosen option's note (pickup_note), shown smaller. */
  note: string;
  warn: boolean;
}

export function pickupCell(gb: GroupBuy | null, order: Order): PickupCell {
  const type = order.pickup?.type ?? PickupType.UNSPECIFIED;
  if (type === PickupType.UNSPECIFIED) return { text: '還沒選取貨方式', note: '', warn: true };
  const label = PICKUP_LABELS[type] ?? '';
  if (
    type === PickupType.STORE &&
    gb &&
    isExternalStore(optionOf(gb, type)) &&
    !order.pickupExternalDoneAt
  ) {
    return { text: `${label}・待填超商資料`, note: order.pickupNote, warn: true };
  }
  return { text: label, note: order.pickupNote, warn: false };
}

/**
 * The pickup in the page header: 「店到店・7-ELEVEN 松江門市」 once a store is
 * chosen, otherwise the same words as the list (pickupCell).
 */
export function pickupHeadline(gb: GroupBuy | null, order: Order): string {
  const cell = pickupCell(gb, order);
  const p = order.pickup;
  const store = p?.type === PickupType.STORE ? `${p.storeBrand} ${p.storeName}`.trim() : '';
  return store ? `${PICKUP_LABELS[PickupType.STORE]}・${store}` : cell.text;
}

/** Items past unordered (failed and delivered included), shown with 標為失敗. */
export function orderedItems(order: Order | null): OrderItem[] {
  return (order?.items ?? []).filter((i) => i.status !== OrderItemStatus.UNORDERED);
}

/**
 * Whether 標為失敗 applies: not delivered and not failed already, and not a
 * piece of a bundle, which only fails with its whole bundle (BD-37).
 */
export function canFail(item: OrderItem): boolean {
  if (item.bundleId) return false;
  return item.status !== OrderItemStatus.DELIVERED && item.status !== OrderItemStatus.FAILED;
}

/**
 * The unordered bundle lines on the order. They are no part of the quantities
 * per spec below: a claim is named with its bundle (`desiredClaims`).
 */
export function unorderedClaims(order: Order | null): OrderItem[] {
  return (order?.items ?? []).filter((i) => i.bundleId && i.status === OrderItemStatus.UNORDERED);
}

export interface BundleGroup {
  bundleId: string;
  number: number;
  productId: string;
  productName: string;
  /** Claims and fallen lines, one per order line. */
  lines: OrderItem[];
}

/** The order's bundle lines, one group per opened bundle, in the order's order. */
export function bundleGroups(order: Order | null): BundleGroup[] {
  const groups = new Map<string, BundleGroup>();
  for (const i of order?.items ?? []) {
    if (!i.bundleId) continue;
    let group = groups.get(i.bundleId);
    if (!group) {
      group = {
        bundleId: i.bundleId,
        number: i.bundleNumber,
        productId: i.productId,
        productName: i.productName,
        lines: [],
      };
      groups.set(i.bundleId, group);
    }
    group.lines.push(i);
  }
  return [...groups.values()];
}

/** A claim is one sub-item in one bundle. */
export const claimKey = (i: { bundleId: string; specId: string }): string =>
  `${i.bundleId}:${i.specId}`;

/** Unordered pieces the member claimed themselves, per claim. */
export function claimsOf(order: Order | null): Map<string, number> {
  const out = new Map<string, number>();
  for (const i of unorderedClaims(order)) {
    if (!i.bundleFallback) out.set(claimKey(i), (out.get(claimKey(i)) ?? 0) + i.quantity);
  }
  return out;
}

/** The AdjustOrder items of the claims that changed; the rest are left out and kept. */
export function desiredClaims(
  order: Order | null,
  draft: ReadonlyMap<string, number>,
): DesiredQuantity[] {
  const before = claimsOf(order);
  return [...draft]
    .filter(([key, quantity]) => quantity !== (before.get(key) ?? 0))
    .map(([key, quantity]) => {
      const [bundleId, specId] = key.split(':');
      const locked = (order?.items ?? [])
        .filter((i) => claimKey(i) === key && !i.bundleFallback)
        .filter(
          (i) => i.status !== OrderItemStatus.UNORDERED && i.status !== OrderItemStatus.FAILED,
        )
        .reduce((n, i) => n + i.quantity, 0);
      return create(DesiredQuantitySchema, { specId, bundleId, quantity: locked + quantity });
    });
}

/** Unordered pieces per spec: what the manager may still change. */
export function unorderedBySpec(order: Order | null): Map<string, number> {
  const out = new Map<string, number>();
  for (const i of order?.items ?? []) {
    if (i.status === OrderItemStatus.UNORDERED && !i.bundleId)
      out.set(i.specId, (out.get(i.specId) ?? 0) + i.quantity);
  }
  return out;
}

/** Non-failed pieces per spec that are past unordered (they stay as they are). */
export function lockedBySpec(order: Order | null): Map<string, number> {
  const out = new Map<string, number>();
  for (const i of order?.items ?? []) {
    if (i.status === OrderItemStatus.UNORDERED || i.status === OrderItemStatus.FAILED) continue;
    if (i.bundleId) continue;
    out.set(i.specId, (out.get(i.specId) ?? 0) + i.quantity);
  }
  return out;
}

/**
 * The AdjustOrder items: for each spec whose unordered quantity changed, the
 * desired non-failed total (locked + unordered, A-3). Unchanged specs are left
 * out, which the server reads as "keep".
 */
export function desiredItems(
  order: Order | null,
  draft: ReadonlyMap<string, number>,
): DesiredQuantity[] {
  const before = unorderedBySpec(order);
  const locked = lockedBySpec(order);
  const specs = new Set([...before.keys(), ...draft.keys()]);
  return [...specs]
    .filter((id) => (draft.get(id) ?? 0) !== (before.get(id) ?? 0))
    .sort()
    .map((specId) =>
      create(DesiredQuantitySchema, {
        specId,
        quantity: (locked.get(specId) ?? 0) + (draft.get(specId) ?? 0),
      }),
    );
}

export interface SpecInfo {
  productName: string;
  specName: string;
  /** Unset under whole-order pricing. */
  price?: bigint;
  /** `price` is the member's VIP price (VP-03). */
  vipPrice?: boolean;
  perPersonLimit?: number;
}

/**
 * Spec ID → names, price and limit, from GetGroupBuy's products. The price is
 * the one the order's member pays: `vip` when they are on the VIP list.
 */
export function specIndex(products: readonly Product[], vip = false): Map<string, SpecInfo> {
  const out = new Map<string, SpecInfo>();
  for (const p of products) {
    for (const s of p.specs) {
      out.set(s.id, {
        productName: p.name,
        specName: s.isDefault ? '' : s.name,
        price: memberPrice(s, vip),
        vipPrice: isVipPrice(s, vip),
        perPersonLimit: s.perPersonLimit,
      });
    }
  }
  return out;
}

/** 「每人限購 2，這次會超過」 when locked + unordered passes the limit; allowed for managers (A-3). */
export function overLimitText(info: SpecInfo | undefined, total: number): string {
  const limit = info?.perPersonLimit;
  return limit !== undefined && total > limit ? `每人限購 ${limit}，這次會超過（仍可儲存）` : '';
}

/** 「HEATTECH・黑 M」, or the product alone. */
export function specLabel(info: SpecInfo | undefined, fallback = ''): string {
  if (!info) return fallback;
  return info.specName ? `${info.productName}・${info.specName}` : info.productName;
}

/** Whether the contact differs from the order's (only then is `contact` sent, A-3 point 6). */
export function contactChanged(order: Order | null, c: ContactDraft): boolean {
  const cur = order?.contact;
  if (!cur) return true;
  return (
    cur.platform !== c.platform || cur.handle !== c.handle.trim() || cur.note !== c.note.trim()
  );
}

/** The order's contact as a draft, or empty for a new order. */
export function contactDraft(order: Order | null): ContactDraft {
  const c = order?.contact;
  return c
    ? { platform: c.platform, handle: c.handle, note: c.note }
    : { platform: ContactPlatform.UNSPECIFIED, handle: '', note: '' };
}

export interface PaymentRow {
  payment: Payment;
  /** 「轉帳 NT$980」, a refund as 「退款 NT$100」. */
  title: string;
  /** 「2026/11/05 21:14・後五碼 48213・成員回報」 */
  detail: string;
  status: { label: string; tone: UiTagTone };
  canConfirm: boolean;
  canReject: boolean;
}

const RECORD_STATUS: Record<number, { label: string; tone: UiTagTone }> = {
  [PaymentRecordStatus.PENDING]: { label: '待確認', tone: 'warn' },
  [PaymentRecordStatus.CONFIRMED]: { label: '已確認', tone: 'done' },
  [PaymentRecordStatus.REJECTED]: { label: '已退回', tone: 'danger' },
};

/** Payment records, newest first, with what each may still become (PY-07). */
export function paymentRows(order: { payments: readonly Payment[] } | null): PaymentRow[] {
  return [...(order?.payments ?? [])]
    .sort((a, b) => Number((b.paidAt?.seconds ?? 0n) - (a.paidAt?.seconds ?? 0n)))
    .map((p) => {
      const method = PAYMENT_METHOD_LABELS[p.method] ?? '';
      const digits = accountDigits(p);
      const title =
        p.amount < 0n
          ? `退款 ${formatTwd(-p.amount)}（${method}）`
          : `${method} ${formatTwd(p.amount)}`;
      const detail = [
        p.paidAt ? formatDateTime(timestampDate(p.paidAt)) : '',
        digits ? `後五碼 ${digits}` : '',
        p.recordedByManager ? '主辦人記錄' : '成員回報',
      ]
        .filter(Boolean)
        .join('・');
      return {
        payment: p,
        title,
        detail,
        status: RECORD_STATUS[p.status] ?? RECORD_STATUS[PaymentRecordStatus.PENDING],
        canConfirm: p.status !== PaymentRecordStatus.CONFIRMED,
        canReject: p.status !== PaymentRecordStatus.REJECTED,
      };
    });
}

export interface AmountLine {
  label: string;
  sub?: string;
  /** Always with NT$: 「NT$640」, a discount 「-NT$50」. */
  value: string;
}

/** The amount card's lines (my-order's amountRows) with NT$ on every amount. */
export function amountLines(order: Order): AmountLine[] {
  return amountRows(order).map((r) => ({
    ...r,
    value: r.value.startsWith('-') ? `-NT$${r.value.slice(1)}` : `NT$${r.value}`,
  }));
}

export interface PaymentBar {
  /** 部分付款 / 尚未付款 / 溢付 */
  label: string;
  /** 應補 NT$85 / 應退 NT$60; empty when nothing is owed either way. */
  amount: string;
  tone: 'warn' | 'info';
}

/**
 * The bar under the amount card: the payment state and
 * what is owed. Null when the order is settled (已付清), where 差額 already says so.
 */
export function paymentBar(order: Order): PaymentBar | null {
  const s = order.summary;
  const status = s?.status ?? PaymentStatus.UNPAID;
  if (status === PaymentStatus.PAID) return null;
  const view = PAYMENT_STATUS[status] ?? PAYMENT_STATUS[PaymentStatus.UNPAID];
  const diff = s?.difference ?? 0n;
  return {
    label: view.label,
    amount: diff > 0n ? `應補 ${formatTwd(diff)}` : diff < 0n ? `應退 ${formatTwd(-diff)}` : '',
    tone: diff < 0n ? 'info' : 'warn',
  };
}

/** Whether the person owes money (應補 > 0): 「記一筆收款」 then leads the page. */
export function owesMoney(order: Order | null): boolean {
  return (order?.summary?.difference ?? 0n) > 0n;
}

/** 「NT$320 × 2」 and the subtotal 「NT$640」 of a placed row; empty without a unit price. */
export function itemPriceLines(item: OrderItem): { unit: string; subtotal: string } {
  if (item.unitPrice === undefined) return { unit: '', subtotal: '' };
  return {
    unit: `${formatTwd(item.unitPrice)} × ${item.quantity}`,
    subtotal: formatTwd(item.unitPrice * BigInt(item.quantity)),
  };
}

/** The longest adjustment label (schema: 1–100). */
export const MAX_LABEL = 100;

/** What is wrong with an adjustment; empty when it can be sent. Negative amounts are discounts. */
export function adjustmentErrors(
  label: string,
  amount: string,
): { label?: string; amount?: string } {
  const out: { label?: string; amount?: string } = {};
  const l = label.trim();
  if (!l) out.label = '請填寫說明';
  else if ([...l].length > MAX_LABEL) out.label = `說明最多 ${MAX_LABEL} 個字`;
  const a = parseAmount(amount, { allowNegative: true });
  if (!amount.trim()) out.amount = '請填寫金額';
  else if (a === null) out.amount = '金額要是整數，折讓填負數';
  else if (a === 0n) out.amount = '金額不能是 0';
  else if ((a < 0n ? -a : a) > MAX_AMOUNT) out.amount = '金額太大了';
  return out;
}
