import { timestampDate, type Timestamp } from '@bufbuild/protobuf/wkt';

import { LifecycleStatus, PaymentStatus } from '../../core/api/gen/buygo/v1/common_pb';
import type { Event, Registration } from '../../core/api/gen/buygo/v1/event_pb';
import type { GroupBuy, Order } from '../../core/api/gen/buygo/v1/groupbuy_pb';
import {
  TodoKind,
  type GetHomeFeaturedResponse,
  type Todo,
} from '../../core/api/gen/buygo/v1/user_pb';
import { formatTwd } from '../../core/groupbuy/money-format';
import type { UiTagTone } from '../../shared/ui/tag/tag';
import { formatDeadline, hourOf } from '../../shared/utils/local-time';
import { isOpen as isEventOpen, statusTag as eventStatusTag } from '../event/event-page';
import { itemCount } from '../groupbuy/my-order';
import { paymentProgress } from '../groupbuy/payment-progress';
import { closingDeadline, timeLeft } from '../groupbuy/shop';

/** 小明，晚安 (the device's time: 早安 5–11, 午安 11–18, else 晚安); no name for a guest. */
export function greeting(name: string, now: Date): string {
  const hour = hourOf(now);
  const word = hour >= 5 && hour < 11 ? '早安' : hour >= 11 && hour < 18 ? '午安' : '晚安';
  return name ? `${name}，${word}` : word;
}

/** Open at `now`: the status is open and the deadline, if any, is still ahead. */
export function isOpenAt(
  status: LifecycleStatus,
  deadline: Timestamp | undefined,
  now: Date,
): boolean {
  if (status !== LifecycleStatus.OPEN) return false;
  return !deadline || timestampDate(deadline).getTime() > now.getTime();
}

export function isOpenNow(gb: GroupBuy, now: Date): boolean {
  return isOpenAt(gb.effectiveStatus, gb.settings?.deadline, now);
}

/** Which of the three home pages to show. */
export type HomeCase = 'featured' | 'empty' | 'fresh';

export function homeCase(
  featured: GetHomeFeaturedResponse | undefined,
  /** The group buys and events listed below. */
  list: readonly unknown[],
): HomeCase {
  if (featured && (featured.groupBuyId || featured.eventId)) return 'featured';
  return list.length > 0 ? 'empty' : 'fresh';
}

export interface Hero {
  /** The ID of the group buy or event. */
  id: string;
  link: string;
  title: string;
  /** 浩子 主辦 · 403 項商品 · 今天 23:59 截止 */
  meta: string;
  cover: string;
  /** 剩 5 小時 12 分 / 還有 15 天 / 不限時間 */
  countdown: string;
  /** The last 24 hours: amber, with 即將截止. */
  closing: boolean;
}

/** The featured group buy (or event, when no group buy is open). */
export function hero(f: GetHomeFeaturedResponse, now: Date): Hero {
  const isEvent = !f.groupBuyId;
  const parts = [`${f.creatorDisplayName} 主辦`];
  parts.push(isEvent ? `${f.itemCount} 個項目` : `${f.itemCount} 項商品`);
  let countdown = '不限時間';
  let closing = false;
  if (f.deadline) {
    const deadline = timestampDate(f.deadline);
    const left = timeLeft(deadline, now);
    countdown = left.text;
    closing = left.closing;
    parts.push(`${closing ? closingDeadline(deadline, now) : formatDeadline(deadline, now)} 截止`);
  }
  return {
    id: isEvent ? f.eventId : f.groupBuyId,
    link: isEvent ? `/e/${f.eventId}` : `/g/${f.groupBuyId}`,
    title: f.title,
    meta: parts.join(' · '),
    cover: f.coverImageUrl,
    countdown,
    closing,
  };
}

export interface Tag {
  label: string;
  tone: UiTagTone;
}

export interface Card {
  id: string;
  link: string;
  title: string;
  meta: string;
  cover: string;
  status: Tag;
  /** 我訂了 4 件 · 尚未付款; empty without an order. */
  mine: string;
  open: boolean;
}

const PAYMENT_WORDS: Record<number, string> = {
  [PaymentStatus.UNPAID]: '尚未付款',
  [PaymentStatus.PARTIAL]: '部分付款',
  [PaymentStatus.PAID]: '已付清',
  [PaymentStatus.OVERPAID]: '溢付',
};

/** 尚未付款 / 部分付款，應補 NT$85 / 溢付，應退 NT$50 / 已付清 / 已回報 NT$85，等主辦人確認. */
function payWords(s: Order['summary']): string {
  const p = paymentProgress(s);
  if (p.waiting) return p.reported;
  if (p.reported) return `還要付 ${formatTwd(p.left)}，${p.reported}`;
  let pay = PAYMENT_WORDS[s?.status ?? PaymentStatus.UNSPECIFIED] ?? '';
  const diff = s?.difference ?? 0n;
  if (s?.status === PaymentStatus.PARTIAL && diff > 0n) pay += `，應補 ${formatTwd(diff)}`;
  if (s?.status === PaymentStatus.OVERPAID && diff < 0n) pay += `，應退 ${formatTwd(-diff)}`;
  return pay;
}

/** 我報了 2 個項目 · 尚未付款 NT$400, from the server's summary. */
export function eventMineText(r: Registration | undefined): string {
  if (!r) return '';
  const s = r.summary;
  let pay = payWords(s);
  if (s?.status === PaymentStatus.UNPAID && s.payable > 0n && !paymentProgress(s).reported)
    pay += ` ${formatTwd(s.payable)}`;
  return [`我報了 ${r.items.length} 個項目`, pay].filter(Boolean).join(' · ');
}

/** One event of the home list: like a group buy's card, with items for products. */
export function eventCard(ev: Event, r: Registration | undefined, now: Date): Card {
  const status = eventStatusTag(ev, now);
  return {
    id: ev.id,
    link: `/e/${ev.id}`,
    title: ev.settings?.title ?? '',
    meta: `${ev.creator?.displayName ?? ''} 主辦 · ${ev.itemCount} 個項目`,
    cover: ev.coverImageUrl,
    status,
    mine: eventMineText(r),
    open: isEventOpen(ev, now),
  };
}

/** 我訂了 3 件 · 部分付款，應補 NT$85, from the server's summary. */
export function mineText(order: Order | undefined): string {
  if (!order) return '';
  const pay = payWords(order.summary);
  return [`我訂了 ${itemCount(order.items)} 件`, pay].filter(Boolean).join(' · ');
}

/** 已截止, or 開放中 with the time left (amber in the last 24 hours). */
export function statusTagAt(
  status: LifecycleStatus,
  deadline: Timestamp | undefined,
  now: Date,
): Tag {
  if (!isOpenAt(status, deadline, now)) return { label: '已截止', tone: 'sunken' };
  const left = deadline ? timeLeft(timestampDate(deadline), now) : undefined;
  return {
    label: left ? `開放中 · ${left.text}` : '開放中',
    tone: left?.closing ? 'warn' : 'selected',
  };
}

export function statusTag(gb: GroupBuy, now: Date): Tag {
  return statusTagAt(gb.effectiveStatus, gb.settings?.deadline, now);
}

export function card(gb: GroupBuy, order: Order | undefined, now: Date): Card {
  const open = isOpenNow(gb, now);
  const status = statusTag(gb, now);
  return {
    id: gb.id,
    link: `/g/${gb.id}`,
    title: gb.settings?.title ?? '',
    meta: `${gb.creator?.displayName ?? ''} 主辦 · ${gb.productCount} 項商品`,
    cover: gb.coverImageUrl,
    status,
    mine: mineText(order),
    open,
  };
}

export interface TodoRow {
  key: string;
  title: string;
  /** 應補 NT$85 / 尚未付款 NT$1,300 / 還要付 NT$60 / 要選取貨方式 / 要到超商系統填寫 */
  text: string;
  link: string;
}

/** The member's todos; a payment with nothing confirmed yet reads 尚未付款,
 * one reported in part 還要付. */
export function todoRows(
  todos: readonly Todo[],
  orders: readonly Order[],
  registrations: readonly Registration[] = [],
): TodoRow[] {
  return todos.map((t, i) => {
    const link = t.groupBuyId ? `/g/${t.groupBuyId}/order` : `/e/${t.eventId}`;
    let text = '';
    switch (t.kind) {
      case TodoKind.CHOOSE_PICKUP:
        text = '要選取貨方式';
        break;
      case TodoKind.FILL_STORE_SYSTEM:
        text = '要到超商系統填寫';
        break;
      case TodoKind.PAY_DIFFERENCE: {
        const paid = t.groupBuyId
          ? orders.find((o) => o.groupBuyId === t.groupBuyId)
          : registrations.find((r) => r.eventId === t.eventId);
        const none = paid?.summary?.status === PaymentStatus.UNPAID;
        const part = !!paymentProgress(paid?.summary).reported;
        text = `${part ? '還要付' : none ? '尚未付款' : '應補'} ${formatTwd(t.amount)}`;
        break;
      }
    }
    return { key: `${t.kind}-${t.groupBuyId || t.eventId}-${i}`, title: t.title, text, link };
  });
}

/** The line under 目前沒有開放中的團購或活動. */
export function emptyText(todos: readonly Todo[]): string {
  const base = '有新的團購開放時會出現在這裡。';
  const due = todos.filter((t) => t.kind === TodoKind.PAY_DIFFERENCE);
  if (due.length === 1) return `${base}你有 1 張訂單要補款 ${formatTwd(due[0].amount)}。`;
  if (due.length > 1) return `${base}你有 ${due.length} 張訂單要補款。`;
  return base;
}
