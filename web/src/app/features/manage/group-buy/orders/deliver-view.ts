import { timestampDate } from '@bufbuild/protobuf/wkt';
import {
  type Order,
  type OrderItem,
  OrderItemStatus,
  PickupType,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { PICKUP_LABELS, RECIPIENT_CLEARED, recipientCleared } from '../../../groupbuy/checkout';
import { arrivedCount } from '../../../groupbuy/my-order';

/**
 * Pure helpers of 交給某人 (stage-4 4-11): which items can be ticked, what is
 * sent, and who comes next. The server decides what a delivery may do; this
 * only decides what the page offers.
 */

/** Statuses shown on the page: waiting in Taiwan, or still on the way. */
const SHOWN = [
  OrderItemStatus.ARRIVED_DOMESTIC,
  OrderItemStatus.ORDERED,
  OrderItemStatus.ARRIVED_OVERSEAS,
  OrderItemStatus.SHIPPED_OVERSEAS,
];

/** Not in Taiwan yet: only 海外交付 may hand these over. */
function isOverseas(item: OrderItem): boolean {
  return item.status !== OrderItemStatus.ARRIVED_DOMESTIC;
}

export interface DeliverRow {
  item: OrderItem;
  checkable: boolean;
  /** 還沒到台灣，現在不能交給他 / 海外交付, empty for an item in Taiwan. */
  note: string;
}

/**
 * The items on the page: the ones that can be handed over now come first,
 * the rest after them, each group in the order's order. Unordered, failed
 * and delivered items are left out: they can never be handed over.
 */
export function deliverRows(order: Order | null, overseas: boolean): DeliverRow[] {
  const rows = (order?.items ?? [])
    .filter((i) => SHOWN.includes(i.status))
    .map((item): DeliverRow => {
      if (!isOverseas(item)) return { item, checkable: true, note: '' };
      return overseas
        ? { item, checkable: true, note: '海外交付' }
        : { item, checkable: false, note: '還沒到台灣，現在不能交給他' };
    });
  return [...rows.filter((r) => r.checkable), ...rows.filter((r) => !r.checkable)];
}

/** What starts ticked: every item that arrived in Taiwan. */
export function defaultSelection(order: Order | null): Set<string> {
  return new Set(
    (order?.items ?? [])
      .filter((i) => i.status === OrderItemStatus.ARRIVED_DOMESTIC)
      .map((i) => i.id),
  );
}

/** Keeps only what stays tickable when 海外交付 is off: the items in Taiwan. */
export function withoutOverseas(order: Order | null, selected: ReadonlySet<string>): Set<string> {
  const keep = new Set((order?.items ?? []).filter((i) => !isOverseas(i)).map((i) => i.id));
  return new Set([...selected].filter((id) => keep.has(id)));
}

/** The IDs to send: ticked items that are checkable now, in page order. Never empty-by-accident. */
export function selectedIds(
  order: Order | null,
  selected: ReadonlySet<string>,
  overseas: boolean,
): string[] {
  return deliverRows(order, overseas)
    .filter((r) => r.checkable && selected.has(r.item.id))
    .map((r) => r.item.id);
}

/** Pieces in the ticked items, for 「標記這 N 件」. */
export function tickedPieces(
  order: Order | null,
  selected: ReadonlySet<string>,
  overseas: boolean,
): number {
  const ids = new Set(selectedIds(order, selected, overseas));
  return (order?.items ?? []).filter((i) => ids.has(i.id)).reduce((n, i) => n + i.quantity, 0);
}

function createdMs(order: Pick<Order, 'createdAt'>): number {
  return order.createdAt ? timestampDate(order.createdAt).getTime() : 0;
}

/**
 * 下一位 (A-18): from the DELIVERABLE list, oldest first, the first order
 * created after the current one (then by ID), whether or not the current one
 * is still in the list. With none later, back to the oldest of the others.
 */
export function nextOrder(
  list: readonly Order[],
  current: { id: string; createdAt?: Order['createdAt'] } | null,
): Order | undefined {
  if (!current) return list[0];
  const others = list.filter((o) => o.id !== current.id);
  const mine = createdMs(current);
  const later = others.find(
    (o) => createdMs(o) > mine || (createdMs(o) === mine && o.id > current.id),
  );
  return later ?? others[0];
}

/** 「下一位：Mia（1 件已到國內）」. */
export function nextLine(next: Order | undefined): string {
  if (!next) return '';
  return `下一位：${next.user?.displayName ?? ''}（${arrivedCount(next.items)} 件已到國內）`;
}

/** 「店到店 ・ 7-ELEVEN 松江門市」: the pickup type and where; empty parts left out. */
export function pickupDetail(order: Order | null): string {
  const p = order?.pickup;
  if (!p || p.type === PickupType.UNSPECIFIED) return '還沒選取貨方式';
  const where =
    p.type === PickupType.STORE
      ? `${p.storeBrand} ${p.storeName}`.trim()
      : p.type === PickupType.HOME
        ? p.address
        : '';
  return [PICKUP_LABELS[p.type] ?? '', where].filter(Boolean).join('・');
}

/** 「王小明・0912-345-678」, empty when the pickup has no recipient. */
export function recipientText(order: Order | null): string {
  const p = order?.pickup;
  if (recipientCleared(p)) return RECIPIENT_CLEARED;
  return p && p.recipientName ? [p.recipientName, p.recipientPhone].filter(Boolean).join('・') : '';
}
