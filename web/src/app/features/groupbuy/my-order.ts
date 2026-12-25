import {
  LifecycleStatus,
  PaymentMethod,
  PaymentRecordStatus,
  PaymentStatus,
  type Payment,
  type PaymentSummary,
} from '../../core/api/gen/buygo/v1/common_pb';
import {
  OrderItemStatus,
  PaymentTiming,
  PickupTiming,
  PickupType,
  type GroupBuy,
  type Order,
  type OrderItem,
} from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { orderLineName } from '../../core/groupbuy/cart';
import { formatTwd, groupDigits } from '../../core/groupbuy/money-format';
import type { UiAlertTone } from '../../shared/ui/alert/alert';
import type { UiRouteStop } from '../../shared/ui/route/route';
import type { UiTagTone } from '../../shared/ui/tag/tag';
import { formatShortDate, formatTime } from '../../shared/utils/local-time';
import { timestampDate } from '@bufbuild/protobuf/wkt';
import {
  PICKUP_LABELS,
  RECIPIENT_CLEARED,
  accountDigits,
  optionOf,
  pickupLine,
  recipientCleared,
  recipientLine,
} from './checkout';
import { paymentProgress } from './payment-progress';
import { WHOLE_ORDER_AMOUNT } from './shop';

// Everything shown here comes from the server's Order: amounts, the payment
// status, the difference and what may be changed (A-18). Nothing is added up.

export const ITEM_STATUS: Record<number, { label: string; tone: UiTagTone }> = {
  [OrderItemStatus.UNORDERED]: { label: '未下單', tone: 'neutral' },
  [OrderItemStatus.ORDERED]: { label: '下單完成', tone: 'selected' },
  [OrderItemStatus.ARRIVED_OVERSEAS]: { label: '海外抵達', tone: 'selected' },
  [OrderItemStatus.SHIPPED_OVERSEAS]: { label: '海外發送', tone: 'selected' },
  [OrderItemStatus.ARRIVED_DOMESTIC]: { label: '國內抵達', tone: 'warn' },
  [OrderItemStatus.DELIVERED]: { label: '發送完成', tone: 'done' },
  [OrderItemStatus.FAILED]: { label: '失敗', tone: 'danger' },
};

export const PAYMENT_STATUS: Record<number, { label: string; tone: UiTagTone }> = {
  [PaymentStatus.UNPAID]: { label: '尚未付款', tone: 'neutral' },
  [PaymentStatus.PARTIAL]: { label: '部分付款', tone: 'warn' },
  [PaymentStatus.PAID]: { label: '已付清', tone: 'done' },
  [PaymentStatus.OVERPAID]: { label: '溢付', tone: 'warn' },
};

const RECORD_STATUS: Record<number, { label: string; tone: UiTagTone }> = {
  [PaymentRecordStatus.PENDING]: { label: '待確認', tone: 'selected' },
  [PaymentRecordStatus.CONFIRMED]: { label: '已確認', tone: 'done' },
  [PaymentRecordStatus.REJECTED]: { label: '已退回', tone: 'danger' },
};

const GROUP_BUY_STATUS: Record<number, { label: string; tone: UiTagTone }> = {
  [LifecycleStatus.DRAFT]: { label: '草稿', tone: 'neutral' },
  [LifecycleStatus.OPEN]: { label: '開放中', tone: 'selected' },
  [LifecycleStatus.CLOSED]: { label: '已截止', tone: 'closed' },
  [LifecycleStatus.ARCHIVED]: { label: '已封存', tone: 'neutral' },
};

export const PAYMENT_METHOD_LABELS: Record<number, string> = {
  [PaymentMethod.CASH]: '現金',
  [PaymentMethod.TRANSFER]: '轉帳',
};

export interface Tag {
  label: string;
  tone: UiTagTone;
}

/** The tags under the title: the group buy's status and the order's payment status. */
export function headerTags(gb: GroupBuy, order: Order): Tag[] {
  const tags: Tag[] = [];
  const g = GROUP_BUY_STATUS[gb.effectiveStatus];
  if (g) tags.push(g);
  const p = memberPaymentTag(order.summary);
  if (p) tags.push(p);
  return tags;
}

/**
 * The payment tag a member sees on their own order or registration: the
 * server's payment status, except that 尚未付款 with a report still waiting
 * reads 待確認 (the waiting record's status), so a member who has just
 * reported is not told they have not paid. Organizers keep the plain status.
 */
export function memberPaymentTag(summary: PaymentSummary | undefined): Tag | null {
  if (summary?.status === PaymentStatus.UNPAID && paymentProgress(summary).reported)
    return RECORD_STATUS[PaymentRecordStatus.PENDING];
  return PAYMENT_STATUS[summary?.status ?? PaymentStatus.UNSPECIFIED] ?? null;
}

export interface ItemRow {
  specId: string;
  /** Set on a bundle claim: a spec has a row for each bundle it is claimed in. */
  bundleId?: string;
  name: string;
  /** Quantity over the non-failed items. */
  quantity: number;
  /**
   * NT$320 × 2, when every item of the spec has the same pinned price; 整單結算
   * for a bundle claim without one.
   */
  priceLine: string;
  /** One tag per status, with its quantity when there are several. */
  tags: Tag[];
  /** Set on a line of a product this member proposed. */
  proposed?: {
    /** 代購費 NT$82 × 2 under per-item pricing; empty without a fee of its own. */
    feeLine: string;
    /** Pieces that have not failed: all there is to take off. */
    live: number;
    /** Pieces past 未下單: the member cannot go below them (OR-06). */
    locked: number;
  };
}

/** 代購費 NT$82 × 2, one part for each fee the pieces have. */
function feeLine(live: readonly OrderItem[]): string {
  const pieces = new Map<bigint, number>();
  for (const i of live) {
    const fee = i.unitProxyFee ?? 0n;
    if (fee > 0n) pieces.set(fee, (pieces.get(fee) ?? 0) + i.quantity);
  }
  const parts = [...pieces].map(([fee, n]) => `${formatTwd(fee)} × ${n}`);
  return parts.length > 0 ? `代購費 ${parts.join('、')}` : '';
}

/**
 * The items merged per spec, in order of first appearance (明細依規格合併);
 * bundle claims per spec and bundle, named with 「第 1 套」.
 */
export function itemRows(items: readonly OrderItem[]): ItemRow[] {
  const bySpec = new Map<string, OrderItem[]>();
  for (const item of items) {
    const key = `${item.specId}|${item.bundleId}`;
    const list = bySpec.get(key);
    if (list) list.push(item);
    else bySpec.set(key, [item]);
  }
  return [...bySpec.values()].map((list) => {
    const first = list[0];
    const { specId, bundleId } = first;
    const live = list.filter((i) => i.status !== OrderItemStatus.FAILED);
    const quantity = live.reduce((n, i) => n + i.quantity, 0);
    const counts = new Map<OrderItemStatus, number>();
    for (const i of list) counts.set(i.status, (counts.get(i.status) ?? 0) + i.quantity);
    const statuses = [...counts.entries()].sort(([a], [b]) => b - a);
    const tags = statuses.map(([status, n]) => {
      const s = ITEM_STATUS[status] ?? { label: '', tone: 'neutral' as const };
      return { label: statuses.length > 1 ? `${s.label} ${n}` : s.label, tone: s.tone };
    });
    const prices = new Set(live.map((i) => i.unitPrice));
    const price = prices.size === 1 ? [...prices][0] : undefined;
    const shown = live.length > 0 ? quantity : list.reduce((n, i) => n + i.quantity, 0);
    return {
      specId,
      ...(bundleId ? { bundleId } : {}),
      name: orderLineName(first),
      quantity: shown,
      priceLine:
        price !== undefined
          ? `${formatTwd(price)} × ${quantity}`
          : bundleId && live.length > 0 && prices.size === 1
            ? WHOLE_ORDER_AMOUNT
            : '',
      tags,
      ...(first.memberProposed
        ? {
            proposed: {
              feeLine: feeLine(live),
              live: quantity,
              locked: live
                .filter((i) => i.status !== OrderItemStatus.UNORDERED)
                .reduce((n, i) => n + i.quantity, 0),
            },
          }
        : {}),
    };
  });
}

const ROUTE = [
  OrderItemStatus.ORDERED,
  OrderItemStatus.ARRIVED_OVERSEAS,
  OrderItemStatus.SHIPPED_OVERSEAS,
  OrderItemStatus.ARRIVED_DOMESTIC,
  OrderItemStatus.DELIVERED,
];

/**
 * Where the pieces are on the way from 下單完成 to 發送完成: a stop says how
 * many are there now, and every stop before the furthest piece is passed.
 * Pieces not ordered yet and failed ones are on no stop.
 */
export function routeStops(items: readonly OrderItem[]): UiRouteStop[] {
  const counts = ROUTE.map((status) =>
    items.filter((i) => i.status === status).reduce((n, i) => n + i.quantity, 0),
  );
  const furthest = counts.reduce((last, n, i) => (n > 0 ? i : last), -1);
  return ROUTE.map((status, i) => ({
    label: ITEM_STATUS[status].label,
    note: counts[i] > 0 ? `${counts[i]} 件` : '',
    passed: i < furthest,
  }));
}

/** Pieces on the order, failed ones left out. */
export function itemCount(items: readonly OrderItem[]): number {
  return items
    .filter((i) => i.status !== OrderItemStatus.FAILED)
    .reduce((n, i) => n + i.quantity, 0);
}

/** Pieces that arrived in Taiwan and are waiting to be sent. */
export function arrivedCount(items: readonly OrderItem[]): number {
  return items
    .filter((i) => i.status === OrderItemStatus.ARRIVED_DOMESTIC)
    .reduce((n, i) => n + i.quantity, 0);
}

/** Pieces not yet in Taiwan (ordered or on the way), failed ones left out. */
export function onTheWayCount(items: readonly OrderItem[]): number {
  return items
    .filter(
      (i) =>
        i.status !== OrderItemStatus.FAILED &&
        i.status !== OrderItemStatus.ARRIVED_DOMESTIC &&
        i.status !== OrderItemStatus.DELIVERED,
    )
    .reduce((n, i) => n + i.quantity, 0);
}

export interface AmountRow {
  label: string;
  /** A second line under the label, e.g. the pickup not chosen yet. */
  sub?: string;
  value: string;
}

/** A signed amount without the currency: 85, -50. */
function plain(amount: bigint): string {
  return amount < 0n ? `-${groupDigits((-amount).toString())}` : groupDigits(amount.toString());
}

/** The lines that make up what is payable, as the server sent them (PY-01). */
export function amountRows(order: Order): AmountRow[] {
  const rows: AmountRow[] = [{ label: '商品', value: plain(order.goodsAmount) }];
  if (order.proxyFee > 0n) rows.push({ label: '代購費', value: plain(order.proxyFee) });
  const type = order.pickup?.type ?? PickupType.UNSPECIFIED;
  if (type === PickupType.UNSPECIFIED) {
    rows.push({ label: '運費', sub: '選好取貨方式後才會算進來', value: '0' });
  } else {
    rows.push({ label: `運費（${PICKUP_LABELS[type] ?? ''}）`, value: plain(order.shippingFee) });
  }
  for (const c of order.costShares) rows.push({ label: c.costName, value: plain(c.amount) });
  for (const a of order.adjustments) rows.push({ label: a.label, value: plain(a.amount) });
  return rows;
}

export interface Balance {
  payable: string;
  confirmed: string;
  /** Empty when nothing is waiting for the organizer. */
  pending: string;
  /** 應補 NT$85 / 應退 NT$50 / 已付清; tone says how loud. */
  difference: { label: string; value: string; tone: 'warn' | 'info' | 'plain' };
}

export function balance(order: Order): Balance {
  return summaryBalance(order.summary);
}

/** balance() of a payment summary alone: a registration has one too. */
export function summaryBalance(s: PaymentSummary | undefined): Balance {
  const diff = s?.difference ?? 0n;
  const difference =
    diff > 0n
      ? {
          label: '應補',
          value: formatTwd(diff),
          // Reported in full: nothing to press the member for.
          tone: paymentProgress(s).waiting ? ('plain' as const) : ('warn' as const),
        }
      : diff < 0n
        ? { label: '應退', value: formatTwd(-diff), tone: 'info' as const }
        : { label: '差額', value: '已付清', tone: 'plain' as const };
  return {
    payable: formatTwd(s?.payable ?? 0n),
    confirmed: formatTwd(s?.confirmedAmount ?? 0n),
    pending: s && s.pendingAmount > 0n ? formatTwd(s.pendingAmount) : '',
    difference,
  };
}

export type AlertKind = 'pickup' | 'store' | 'due' | 'reported' | 'refund' | 'timing';

export interface OrderAlert {
  kind: AlertKind;
  title: string;
  text: string;
  /** Amber when it is the member's turn, blue when it only says how things stand. */
  tone: UiAlertTone;
}

function anyItem(order: Order, statuses: OrderItemStatus[]): boolean {
  return order.items.some((i) => statuses.includes(i.status));
}

/** The convenience-store link that applies, when the member still has to fill it in (A-18). */
export function storeToFill(order: Order): string {
  const done = !!order.pickupExternalDoneAt;
  return order.pickup?.type === PickupType.STORE && order.pickupExternalUrl && !done
    ? order.pickupExternalUrl
    : '';
}

/**
 * The prompts at the top of the order page, most urgent first: choose
 * the pickup, fill in the convenience-store system, pay what is due (A-15:
 * when the group buy collects at ordering, or something arrived; what was
 * reported and waits for the organizer is not asked for again), the refund
 * owed, and a payment timing changed after ordering. Once the group buy is
 * archived nothing is asked for (HM-02): only what was reported and the
 * refund stay.
 */
export function orderAlerts(order: Order, archived = false): OrderAlert[] {
  const alerts = allAlerts(order);
  return archived ? alerts.filter((a) => a.kind === 'reported' || a.kind === 'refund') : alerts;
}

function allAlerts(order: Order): OrderAlert[] {
  const out: OrderAlert[] = [];
  if (order.needsPickupChoice) {
    const arrived = arrivedCount(order.items);
    out.push(
      arrived > 0
        ? {
            kind: 'pickup',
            title: '請選擇取貨方式',
            text: `你有 ${arrived} 件商品已到國內，選好之後主辦人才能出貨。`,
            tone: 'warn',
          }
        : {
            kind: 'pickup',
            title: '請選擇取貨方式',
            text: '選好之後主辦人才能出貨。',
            tone: 'warn',
          },
    );
  }
  if (storeToFill(order)) {
    out.push({
      kind: 'store',
      title: '請到超商系統填寫',
      text: '在超商系統選門市、填收件人，填好後回到這裡告訴主辦人。',
      tone: 'warn',
    });
  }
  const diff = order.summary?.difference ?? 0n;
  const collectNow =
    order.paymentTiming !== PaymentTiming.AT_DELIVERY ||
    anyItem(order, [OrderItemStatus.ARRIVED_DOMESTIC, OrderItemStatus.DELIVERED]);
  const progress = paymentProgress(order.summary, order.payments);
  if (progress.waiting) {
    out.push({
      kind: 'reported',
      title: progress.reported,
      text: '現在不用再付款。',
      tone: 'info',
    });
  } else if (progress.left > 0n && collectNow) {
    const none = (order.summary?.confirmedAmount ?? 0n) === 0n;
    const lead = progress.reported ? '還要付' : none ? '應付' : '應補';
    out.push({
      kind: 'due',
      title: `${lead} ${formatTwd(progress.left)}`,
      text: [progress.rejected, progress.reported].filter(Boolean).join('；'),
      tone: 'warn',
    });
  }
  if (diff < 0n) {
    out.push({
      kind: 'refund',
      title: `主辦人應退你 ${formatTwd(-diff)}`,
      text: '主辦人會和你聯絡退款的方式。',
      tone: 'info',
    });
  }
  if (order.paymentTimingChanged) {
    out.push({
      kind: 'timing',
      title:
        order.paymentTiming === PaymentTiming.AT_DELIVERY ? '改成出貨時才收款' : '改成訂時先收款',
      text:
        order.paymentTiming === PaymentTiming.AT_DELIVERY
          ? '主辦人改了收款時機：出貨前訂單頁會顯示應付多少，到時再付。'
          : '主辦人改了收款時機：請先付款並回報，主辦人收到款才會向官方下單。',
      tone: 'warn',
    });
  }
  return out;
}

/** Whether the group buy lets the member choose the pickup on this page (PK-04). */
export function choosesLater(gb: GroupBuy): boolean {
  return gb.settings?.pickupTiming === PickupTiming.AT_ARRIVAL;
}

/** Whether the pickup may still be changed by the member (PK-06: nothing delivered yet). */
export function pickupChangeable(order: Order): boolean {
  return !anyItem(order, [OrderItemStatus.DELIVERED]);
}

export interface PickupView {
  /** 店到店 · 7-ELEVEN 松江門市, or 還沒選. */
  line: string;
  /** The organizer's current note on that option (Order.pickup_note). */
  note: string;
  recipient: string;
  /** 已在超商系統填好 when reported. */
  storeDone: boolean;
}

export function pickupView(gb: GroupBuy, order: Order): PickupView {
  const p = order.pickup;
  if (!p || p.type === PickupType.UNSPECIFIED) {
    return { line: '還沒選', note: '', recipient: '', storeDone: false };
  }
  const cleared = recipientCleared(p);
  const draft = {
    type: p.type,
    storeBrand: p.storeBrand,
    storeName: p.storeName,
    recipientName: p.recipientName,
    recipientPhone: p.recipientPhone,
    address: p.address,
  };
  return {
    line:
      optionOf(gb, p.type) && !(cleared && p.type === PickupType.HOME)
        ? pickupLine(gb, draft)
        : (PICKUP_LABELS[p.type] ?? ''),
    note: order.pickupNote,
    recipient: cleared ? RECIPIENT_CLEARED : recipientLine(gb, draft),
    storeDone: !!order.pickupExternalDoneAt,
  };
}

export interface PaymentRow {
  id: string;
  /** 轉帳 · 後五碼 40217 / 現金 / 主辦人代記 · 現金 */
  title: string;
  /** 11/08 21:30 */
  when: string;
  amount: string;
  tag: Tag;
  rejectReason: string;
  /** The member may edit and delete it (PY-04: own, pending). */
  editable: boolean;
}

export function paymentRows(payments: readonly Payment[], now: Date): PaymentRow[] {
  return payments.map((p) => {
    const method = PAYMENT_METHOD_LABELS[p.method] ?? '';
    const digits = accountDigits(p);
    const base = digits ? `${method} · 後五碼 ${digits}` : method;
    const when = p.paidAt ? timestampDate(p.paidAt) : undefined;
    return {
      id: p.id,
      title: p.recordedByManager ? `主辦人代記 · ${base}` : base,
      when: when ? `${formatShortDate(when, now)} ${formatTime(when)}` : '',
      amount: formatTwd(p.amount),
      tag: RECORD_STATUS[p.status] ?? { label: '', tone: 'neutral' },
      rejectReason: p.status === PaymentRecordStatus.REJECTED ? p.rejectReason : '',
      editable: p.status === PaymentRecordStatus.PENDING && !p.recordedByManager,
    };
  });
}

/** The sentence under the actions: why the member cannot cancel, or neither edit nor cancel. */
export function lockedNote(gb: GroupBuy, order: Order): string {
  if (order.canCancel) return '';
  // While it can still be done something about, a bundle's owner is told what.
  if (order.bundles.length > 0 && order.canEditItems) {
    // A settled or ordered bundle cannot be cancelled: do not tell them to.
    const owned = order.bundles.find((b) => !b.settled && !b.ordered);
    if (!owned) return '你是套組的主人，那一套已經結算，不能取消訂單。要換主人請聯絡主辦人。';
    if (owned.canCancel) {
      return `你是第 ${owned.number} 套的主人。請先取消那一套，或請主辦人換主人。`;
    }
    return owned.othersClaimed
      ? `你是第 ${owned.number} 套的主人，已經有人認領，不能取消訂單。要換主人，請聯絡主辦人。`
      : `你是第 ${owned.number} 套的主人，現在不能取消那一套。請聯絡主辦人。`;
  }
  const who = gb.creator?.displayName ? `（${gb.creator.displayName}）` : '';
  if (order.canEditItems) {
    return `${cancelBlocker(order)}不能自己取消訂單；要取消請聯絡主辦人${who}。`;
  }
  const why =
    gb.effectiveStatus === LifecycleStatus.OPEN
      ? ''
      : gb.effectiveStatus === LifecycleStatus.ARCHIVED
        ? '已封存，'
        : '已截止，';
  return `${why}無法修改或取消訂單；要調整請聯絡主辦人${who}。`;
}

/** The first condition of A-3c, after the group buy being open, that fails. */
function cancelBlocker(order: Order): string {
  const ordered = order.items.some(
    (i) => i.status !== OrderItemStatus.UNORDERED && i.status !== OrderItemStatus.FAILED,
  );
  if (ordered) return '已有商品下單完成，';
  if (order.payments.some((p) => p.status === PaymentRecordStatus.CONFIRMED)) {
    return '主辦人已經確認收到付款，';
  }
  return order.costShares.length > 0 ? '費用已經確定分攤，' : '';
}
