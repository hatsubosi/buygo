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
import { eventTime, isOpen as isEventOpen, statusTag as eventStatusTag } from '../event/event-page';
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

/** One cell of the featured card: 截止 over 今天 23:59. */
export interface Fact {
  label: string;
  value: string;
}

export interface Hero {
  /** The ID of the group buy or event. */
  id: string;
  link: string;
  title: string;
  /** How much the title shrinks: 1 up to 10 characters, 2 up to 20, 3 beyond. */
  size: 1 | 2 | 3;
  /** 截止 今天 23:59 (none without a deadline), 主辦 浩子, 商品 403 項 (項目 2 個 for an event). */
  facts: Fact[];
  cover: string;
  /** 剩 5 小時 12 分截止 / 還有 15 天截止 (截止報名 for an event) / 不限時間 */
  countdown: string;
  /** The last 24 hours: amber, with 即將截止. */
  closing: boolean;
}

/** 還有 15 天截止; 截止報名 for an event, whose deadline is for registering. */
function leftWords(left: string, isEvent: boolean): string {
  return `${left}${isEvent ? '截止報名' : '截止'}`;
}

/** The featured group buy (or event, when no group buy is open). */
/** No product listed, but members may propose some now: said instead of 「0 項」. */
function proposalsOnly(count: number, gb: GroupBuy | undefined, now: Date): boolean {
  return count === 0 && !!gb && !!gb.settings?.proxy?.proposalsOpen && isOpenNow(gb, now);
}

/** The featured group buy's card; `gb` is the same one as the list has it. */
export function hero(f: GetHomeFeaturedResponse, now: Date, gb?: GroupBuy): Hero {
  const isEvent = !f.groupBuyId;
  const facts: Fact[] = [
    { label: '主辦', value: f.creatorDisplayName },
    isEvent
      ? { label: '項目', value: `${f.itemCount} 個` }
      : {
          label: '商品',
          value: proposalsOnly(f.itemCount, gb, now) ? '可提出商品' : `${f.itemCount} 項`,
        },
  ];
  let countdown = '不限時間';
  let closing = false;
  if (f.deadline) {
    const deadline = timestampDate(f.deadline);
    const left = timeLeft(deadline, now);
    countdown = leftWords(left.text, isEvent);
    closing = left.closing;
    facts.unshift({
      label: '截止',
      value: closing ? closingDeadline(deadline, now) : formatDeadline(deadline, now),
    });
  }
  const length = [...f.title].length;
  return {
    id: isEvent ? f.eventId : f.groupBuyId,
    link: isEvent ? `/e/${f.eventId}` : `/g/${f.groupBuyId}`,
    title: f.title,
    size: length > 20 ? 3 : length > 10 ? 2 : 1,
    facts,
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
  /** 浩子 主辦，3 項商品; an event with a time reads 活動 12/20（日）13:00–18:00. */
  meta: string;
  /** 還有 15 天截止, while it is open and has a deadline; the status cell holds the status alone. */
  left: string;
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
  const open = isEventOpen(ev, now);
  const tag = eventStatusTag(ev, now);
  const deadline = ev.settings?.registrationDeadline;
  const left = open && deadline ? timeLeft(timestampDate(deadline), now) : undefined;
  const time = eventTime(ev, now);
  return {
    id: ev.id,
    link: `/e/${ev.id}`,
    title: ev.settings?.title ?? '',
    meta: time ? `活動 ${time}` : `${ev.creator?.displayName ?? ''} 主辦，${ev.itemCount} 個項目`,
    left: left ? leftWords(left.text, true) : '',
    cover: ev.coverImageUrl,
    status: open ? { label: '開放中', tone: tag.tone } : tag,
    mine: eventMineText(r),
    open,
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
  if (!isOpenAt(status, deadline, now)) return { label: '已截止', tone: 'closed' };
  const left = deadline ? timeLeft(timestampDate(deadline), now) : undefined;
  return {
    label: left ? `開放中 · ${left.text}` : '開放中',
    tone: left?.closing ? 'warn' : 'selected',
  };
}

export function card(gb: GroupBuy, order: Order | undefined, now: Date): Card {
  const open = isOpenNow(gb, now);
  const deadline = gb.settings?.deadline;
  const left = open && deadline ? timeLeft(timestampDate(deadline), now) : undefined;
  return {
    id: gb.id,
    link: `/g/${gb.id}`,
    title: gb.settings?.title ?? '',
    meta: `${gb.creator?.displayName ?? ''} 主辦，${
      proposalsOnly(gb.productCount, gb, now) ? '可提出商品' : `${gb.productCount} 項商品`
    }`,
    left: left ? leftWords(left.text, false) : '',
    cover: gb.coverImageUrl,
    status: open
      ? { label: '開放中', tone: left?.closing ? 'warn' : 'selected' }
      : { label: '已截止', tone: 'closed' },
    mine: mineText(order),
    open,
  };
}

export interface TodoRow {
  key: string;
  title: string;
  /** 應補 NT$85 / 尚未付款 NT$1,300 / 還要付 NT$60 / 要選取貨方式 / 要到超商系統填寫 /
   * 2 筆付款待確認 */
  text: string;
  link: string;
}

/** The home page's todos; a payment with nothing confirmed yet reads 尚未付款,
 * one reported in part 還要付. */
export function todoRows(
  todos: readonly Todo[],
  orders: readonly Order[],
  registrations: readonly Registration[] = [],
): TodoRow[] {
  return todos.map((t, i) => {
    let link = t.groupBuyId ? `/g/${t.groupBuyId}/order` : `/e/${t.eventId}`;
    let text = '';
    switch (t.kind) {
      case TodoKind.CONFIRM_PAYMENTS:
        // About what the person runs, not an order of their own.
        link = `/manage/${t.groupBuyId ? `g/${t.groupBuyId}` : `e/${t.eventId}`}/payments`;
        text = `${t.count} 筆付款待確認`;
        break;
      case TodoKind.REVIEW_PROPOSALS:
        // The group buy's management pages: the review page comes later.
        link = `/manage/g/${t.groupBuyId}`;
        text = `${t.count} 筆提出的商品要審核`;
        break;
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
