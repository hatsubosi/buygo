import { LifecycleStatus, PaymentStatus } from '../../core/api/gen/buygo/v1/common_pb';
import {
  OrderItemStatus,
  PaymentTiming,
  PickupType,
  type GroupBuy,
  type Order,
} from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { TodoKind, type Todo } from '../../core/api/gen/buygo/v1/user_pb';
import { formatTwd } from '../../core/groupbuy/money-format';
import { PICKUP_LABELS } from '../groupbuy/checkout';
import { ITEM_STATUS, PAYMENT_STATUS, itemCount, type Tag } from '../groupbuy/my-order';
import { paymentProgress } from '../groupbuy/payment-progress';
import { statusTag } from '../home/home';

// The list's text comes from the server's Order and GetMyTodos; amounts,
// payment status and differences are shown as sent, never added up here.

const ARCHIVED_TAG: Tag = { label: '已封存', tone: 'neutral' };

/** 3 件 · 國內抵達 2、海外抵達 1 · 店到店 */
export function orderMeta(order: Order): string {
  const parts = [`${itemCount(order.items)} 件`];
  const live = order.items.filter((i) => i.status !== OrderItemStatus.FAILED);
  if (live.length > 0 && live.every((i) => i.status === OrderItemStatus.UNORDERED)) {
    parts.push(order.canEditItems ? '還沒向官方下單，可以修改' : '還沒向官方下單');
  } else if (live.length > 0 && live.every((i) => i.status === OrderItemStatus.DELIVERED)) {
    parts.push('全部發送完成');
  } else if (live.length > 0) {
    const counts = new Map<number, number>();
    for (const i of live) counts.set(i.status, (counts.get(i.status) ?? 0) + i.quantity);
    const text = [...counts.entries()]
      .sort(([a], [b]) => b - a)
      .map(([status, n]) => `${ITEM_STATUS[status]?.label ?? ''} ${n}`)
      .join('、');
    parts.push(text);
  }
  const pickup = PICKUP_LABELS[order.pickup?.type ?? PickupType.UNSPECIFIED];
  if (pickup) parts.push(pickup);
  return parts.join(' · ');
}

/** The right-hand amount: 應補 NT$85 / 應付 NT$1,300 / 應退 NT$50 / NT$1,840. */
export function amountText(order: Pick<Order, 'summary'>): string {
  const s = order.summary;
  const diff = s?.difference ?? 0n;
  switch (s?.status) {
    case PaymentStatus.PARTIAL:
      return diff > 0n ? `應補 ${formatTwd(diff)}` : formatTwd(s.payable);
    case PaymentStatus.OVERPAID:
      return `應退 ${formatTwd(-diff)}`;
    case PaymentStatus.UNPAID:
      return `應付 ${formatTwd(s.payable)}`;
    default:
      return formatTwd(s?.payable ?? 0n);
  }
}

/** 應付 NT$1,065 · 已付 NT$980, only when something was paid. */
export function paidText(order: Pick<Order, 'summary'>): string {
  const s = order.summary;
  if (s?.status !== PaymentStatus.PARTIAL && s?.status !== PaymentStatus.OVERPAID) return '';
  return `應付 ${formatTwd(s.payable)} · 已付 ${formatTwd(s.confirmedAmount)}`;
}

/** The action line of one todo of this order. */
export function actionText(todo: Todo, order: Order): string {
  switch (todo.kind) {
    case TodoKind.CHOOSE_PICKUP:
      return '請選擇取貨方式';
    case TodoKind.FILL_STORE_SYSTEM:
      return '請到超商系統填寫';
    case TodoKind.PAY_DIFFERENCE: {
      const { reported } = paymentProgress(order.summary);
      if (reported) return `還要付 ${formatTwd(todo.amount)}（${reported}）`;
      if (order.summary?.status !== PaymentStatus.UNPAID) return `請補款 ${formatTwd(todo.amount)}`;
      const lead = order.paymentTiming === PaymentTiming.AT_ORDER ? '訂時先收：' : '';
      return `${lead}請付款 ${formatTwd(todo.amount)}`;
    }
    default:
      return '';
  }
}

export interface OrderCard {
  id: string;
  /** /g/:id/order */
  link: string;
  title: string;
  /** Null when the group buy is not in the home list (it holds at most 200). */
  groupBuyTag: Tag | null;
  meta: string;
  payTag: Tag | null;
  amount: string;
  paid: string;
  /** What the member has to do; non-empty puts the card in the colour block. */
  actions: string[];
  /** Said when there is nothing to do yet but the member may wonder (已回報, 收款時機). */
  note: string;
}

/** The group buy's status; unknown (no tag) when the list does not carry it. */
function groupBuyTag(gb: GroupBuy | undefined, now: Date): Tag | null {
  if (!gb) return null;
  if (gb.effectiveStatus === LifecycleStatus.ARCHIVED) return ARCHIVED_TAG;
  return statusTag(gb, now);
}

/**
 * One card per order, in the server's order (todo orders first, then newest).
 * `todos` says which orders need action; they are matched by group buy.
 */
export function orderCards(
  orders: readonly Order[],
  todos: readonly Todo[],
  groupBuys: readonly GroupBuy[],
  now: Date,
): OrderCard[] {
  const byId = new Map(groupBuys.map((g) => [g.id, g]));
  return orders.map((order) => {
    const actions = todos
      .filter((t) => t.groupBuyId === order.groupBuyId)
      .map((t) => actionText(t, order))
      .filter(Boolean);
    const progress = paymentProgress(order.summary);
    const waitsForDelivery =
      actions.length === 0 &&
      order.paymentTiming === PaymentTiming.AT_DELIVERY &&
      (order.summary?.difference ?? 0n) > 0n;
    return {
      id: order.id,
      link: `/g/${order.groupBuyId}/order`,
      title: order.groupBuyTitle,
      groupBuyTag: groupBuyTag(byId.get(order.groupBuyId), now),
      meta: orderMeta(order),
      payTag: PAYMENT_STATUS[order.summary?.status ?? PaymentStatus.UNSPECIFIED] ?? null,
      amount: amountText(order),
      paid: paidText(order),
      actions,
      note: progress.waiting ? progress.reported : waitsForDelivery ? '出貨時收款，現在不用付' : '',
    };
  });
}
