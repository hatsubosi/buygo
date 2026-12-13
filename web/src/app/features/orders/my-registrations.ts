import { PaymentStatus } from '../../core/api/gen/buygo/v1/common_pb';
import type { Event, Registration } from '../../core/api/gen/buygo/v1/event_pb';
import { TodoKind, type Todo } from '../../core/api/gen/buygo/v1/user_pb';
import { formatTwd } from '../../core/groupbuy/money-format';
import { statusTag } from '../event/event-page';
import { PAYMENT_STATUS, type Tag } from '../groupbuy/my-order';
import { paymentProgress } from '../groupbuy/payment-progress';
import { amountText, paidText, type OrderCard } from './my-orders';

// The 活動 section of /orders (5-9): one card per registration, built like
// the group buys' cards from the server's Registration and GetMyTodos.

/** 入場 ×1、午餐便當 ×1 · 2 個項目折 NT$50 */
export function registrationMeta(r: Registration): string {
  const parts = [r.items.map((i) => `${i.itemName} ×${i.quantity}`).join('、')];
  if (r.discount > 0n) parts.push(`${r.items.length} 個項目折 ${formatTwd(r.discount)}`);
  return parts.filter(Boolean).join(' · ');
}

/** The action line of one todo of this registration. */
export function registrationAction(todo: Todo, r: Registration): string {
  if (todo.kind !== TodoKind.PAY_DIFFERENCE) return '';
  const { reported } = paymentProgress(r.summary);
  if (reported) return `還要付 ${formatTwd(todo.amount)}（${reported}）`;
  const none = r.summary?.status === PaymentStatus.UNPAID;
  return `${none ? '請付款' : '請補款'} ${formatTwd(todo.amount)}`;
}

/**
 * One card per registration, in the server's order. `events` is the public
 * list, for the event's status; an event not in it shows no tag.
 */
export function registrationCards(
  registrations: readonly Registration[],
  todos: readonly Todo[],
  events: readonly Event[],
  now: Date,
): OrderCard[] {
  const byId = new Map(events.map((e) => [e.id, e]));
  return registrations.map((r) => {
    const ev = byId.get(r.eventId);
    const tag: Tag | null = ev ? statusTag(ev, now) : null;
    const progress = paymentProgress(r.summary);
    return {
      id: r.id,
      link: `/e/${r.eventId}`,
      title: r.eventTitle,
      groupBuyTag: tag,
      meta: registrationMeta(r),
      payTag: PAYMENT_STATUS[r.summary?.status ?? PaymentStatus.UNSPECIFIED] ?? null,
      amount: amountText(r),
      paid: paidText(r),
      actions: todos
        .filter((t) => t.eventId === r.eventId)
        .map((t) => registrationAction(t, r))
        .filter(Boolean),
      note: progress.waiting ? progress.reported : '',
    };
  });
}
