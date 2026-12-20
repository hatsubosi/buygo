import { LifecycleStatus, PaymentStatus } from '../../core/api/gen/buygo/v1/common_pb';
import {
  OrderItemStatus,
  PaymentTiming,
  PickupType,
  type Order,
} from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { TodoKind, type Todo } from '../../core/api/gen/buygo/v1/user_pb';
import { formatTwd } from '../../core/groupbuy/money-format';
import { PICKUP_LABELS } from '../groupbuy/checkout';
import { ITEM_STATUS, PAYMENT_STATUS, itemCount, type Tag } from '../groupbuy/my-order';
import { paymentProgress } from '../groupbuy/payment-progress';
import { statusTagAt } from '../home/home';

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
  /** The group buy's or event's status, always set (OR-19, RG-15). */
  groupBuyTag: Tag;
  meta: string;
  payTag: Tag | null;
  amount: string;
  paid: string;
  /** What the member has to do; non-empty puts the card in the colour block. */
  actions: string[];
  /** Said when there is nothing to do yet but the member may wonder (已回報, 收款時機). */
  note: string;
  /** The group buy or event: a cover without a picture takes its colour from it. */
  coverId: string;
  /** The address of the group buy's or event's cover picture; empty when it has none. */
  cover: string;
  /** Where the first thing to do is done, when it has a page of its own. */
  go: OrderGo | null;
}

export interface OrderGo {
  label: string;
  link: string;
  query?: Record<string, string>;
}

/** The page of the first todo that has one: choosing the pickup, reporting a payment. */
function goOf(todos: readonly Todo[], groupBuyId: string): OrderGo | null {
  for (const t of todos) {
    if (t.kind === TodoKind.CHOOSE_PICKUP) {
      return { label: '選取貨方式', link: `/g/${groupBuyId}/order`, query: { pickup: 'choose' } };
    }
    if (t.kind === TodoKind.PAY_DIFFERENCE) {
      return { label: '回報付款', link: `/g/${groupBuyId}/order/pay` };
    }
  }
  return null;
}

/** The group buy's status as the order carries it (archived ones included). */
function groupBuyTag(order: Order, now: Date): Tag {
  if (order.groupBuyStatus === LifecycleStatus.ARCHIVED) return ARCHIVED_TAG;
  return statusTagAt(order.groupBuyStatus, order.groupBuyDeadline, now);
}

/**
 * One card per order, in the server's order (todo orders first, then newest).
 * `todos` says which orders need action; they are matched by group buy.
 */
export function orderCards(
  orders: readonly Order[],
  todos: readonly Todo[],
  now: Date,
): OrderCard[] {
  return orders.map((order) => {
    const mine = todos.filter((t) => t.groupBuyId === order.groupBuyId);
    const actions = mine.map((t) => actionText(t, order)).filter(Boolean);
    const progress = paymentProgress(order.summary);
    const waitsForDelivery =
      actions.length === 0 &&
      order.paymentTiming === PaymentTiming.AT_DELIVERY &&
      (order.summary?.difference ?? 0n) > 0n;
    return {
      id: order.id,
      link: `/g/${order.groupBuyId}/order`,
      title: order.groupBuyTitle,
      groupBuyTag: groupBuyTag(order, now),
      meta: orderMeta(order),
      payTag: PAYMENT_STATUS[order.summary?.status ?? PaymentStatus.UNSPECIFIED] ?? null,
      amount: amountText(order),
      paid: paidText(order),
      actions,
      note: progress.waiting ? progress.reported : waitsForDelivery ? '出貨時收款，現在不用付' : '',
      coverId: order.groupBuyId,
      cover: order.groupBuyCoverImageUrl,
      go: goOf(mine, order.groupBuyId),
    };
  });
}
