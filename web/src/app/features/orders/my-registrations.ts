import { PaymentStatus } from '../../core/api/gen/buygo/v1/common_pb';
import type { Registration } from '../../core/api/gen/buygo/v1/event_pb';
import { TodoKind, type Todo } from '../../core/api/gen/buygo/v1/user_pb';
import { formatTwd } from '../../core/groupbuy/money-format';
import { statusTagAt } from '../event/event-page';
import { PAYMENT_STATUS } from '../groupbuy/my-order';
import { paymentProgress } from '../groupbuy/payment-progress';
import { amountText, paidText, type OrderCard } from './my-orders';

// The 活動 section of /orders: one card per registration, built like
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
 * One card per registration, in the server's order. The tag comes from the
 * event's status and deadline the registration carries (RG-15), archived
 * events included.
 */
export function registrationCards(
  registrations: readonly Registration[],
  todos: readonly Todo[],
  now: Date,
): OrderCard[] {
  return registrations.map((r) => {
    const progress = paymentProgress(r.summary);
    const mine = todos.filter((t) => t.eventId === r.eventId);
    return {
      id: r.id,
      link: `/e/${r.eventId}`,
      title: r.eventTitle,
      groupBuyTag: statusTagAt(r.eventStatus, r.eventRegistrationDeadline, now),
      meta: registrationMeta(r),
      payTag: PAYMENT_STATUS[r.summary?.status ?? PaymentStatus.UNSPECIFIED] ?? null,
      amount: amountText(r),
      paid: paidText(r),
      actions: mine.map((t) => registrationAction(t, r)).filter(Boolean),
      note: progress.waiting ? progress.reported : '',
      coverId: r.eventId,
      cover: r.eventCoverImageUrl,
      go: mine.some((t) => t.kind === TodoKind.PAY_DIFFERENCE)
        ? { label: '回報付款', link: `/e/${r.eventId}/pay` }
        : null,
    };
  });
}
