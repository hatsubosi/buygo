import { timestampDate, type Timestamp } from '@bufbuild/protobuf/wkt';

import {
  ContactPlatform,
  LifecycleStatus,
  PaymentRecordStatus,
  PaymentStatus,
  type Contact,
} from '../../core/api/gen/buygo/v1/common_pb';
import type {
  Event,
  EventDiscount,
  EventItem,
  Registration,
} from '../../core/api/gen/buygo/v1/event_pb';
import type { Me } from '../../core/api/gen/buygo/v1/user_pb';
import { MAX_ITEM_QUANTITY } from '../../core/groupbuy/cart';
import { EMPTY_CONTACT, type ContactDraft } from '../../core/groupbuy/order-draft';
import { formatTwd, groupDigits } from '../../core/groupbuy/money-format';
import { formatDeadline, formatTime, isSameDay, zoneSuffix } from '../../shared/utils/local-time';
import type { UiTagTone } from '../../shared/ui/tag/tag';
import { PAYMENT_STATUS, type Tag } from '../groupbuy/my-order';
import { paymentProgress } from '../groupbuy/payment-progress';
import { timeLeft } from '../groupbuy/shop';

// The event page (/e/:id): what each item shows, the
// bounds of its seats, the estimate before saving and the lines at the top.
// Amounts after a save come from the server's Registration.

/** Seats chosen per event item ID. */
export type Seats = ReadonlyMap<string, number>;

/** Whether members can register or change a registration now (RG-08's open part). */
export function isOpen(ev: Event, now: Date): boolean {
  if (ev.effectiveStatus !== LifecycleStatus.OPEN) return false;
  const deadline = ev.settings?.registrationDeadline;
  return !deadline || now.getTime() < timestampDate(deadline).getTime();
}

/** The seats the registration holds, per item. */
export function savedSeats(r: Registration | undefined): Map<string, number> {
  return new Map((r?.items ?? []).map((i) => [i.eventItemId, i.quantity]));
}

export interface ItemLine {
  id: string;
  name: string;
  price: string;
  /** 上限 24，已報 18 / 不限，已報 11 */
  capacity: string;
  tags: Tag[];
  /** Seats arrived on this member's registration: the stepper's floor. */
  attended: number;
  /** Seats this registration holds (saved), for 「已到 n」's colour. */
  held: number;
  min: number;
  /** MAX_ITEM_QUANTITY at most, also when the item has no cap. */
  max: number;
  /** One seat at most: a checkbox, not a stepper (RG-02). */
  single: boolean;
  /** Full and not held: nothing to choose. */
  full: boolean;
}

/**
 * How one item shows and how far its seats go. The seats already held count
 * as free for this member (they are theirs); a full item they do not hold is
 * disabled (RG-03); a minimum is only labelled (RG-05).
 */
export function itemLine(item: EventItem, r: Registration | undefined): ItemLine {
  const held = r?.items.find((i) => i.eventItemId === item.id);
  const own = held?.quantity ?? 0;
  const attended = held?.attendedQuantity ?? 0;
  const cap = item.maxParticipants;
  const tags: Tag[] = [];
  const full = item.remaining !== undefined && item.remaining <= 0 && own === 0;
  // Only when nothing here is held: a holder's own seats are not "unavailable".
  if (full) {
    tags.push({ label: '已額滿', tone: 'closed' });
  }
  if (item.belowMinimum && item.minParticipants !== undefined) {
    const short = item.minParticipants - item.registeredQuantity;
    tags.push({ label: `下限 ${item.minParticipants}，還差 ${short}`, tone: 'warn' });
  }
  let max = Math.min(
    item.remaining === undefined ? MAX_ITEM_QUANTITY : own + Math.max(0, item.remaining),
    MAX_ITEM_QUANTITY,
  );
  if (!item.allowMultiple) max = Math.min(max, 1);
  return {
    id: item.id,
    name: item.name,
    price: formatTwd(item.price),
    capacity: `${cap === undefined ? '不限' : `上限 ${cap}`}，已報 ${item.registeredQuantity}`,
    tags,
    attended,
    held: own,
    min: attended,
    max,
    single: !item.allowMultiple,
    full,
  };
}

/** The largest discount whose rule the distinct items reach, at most the subtotal (RG-06). */
export function discountFor(
  rules: readonly EventDiscount[],
  distinct: number,
  subtotal: bigint,
): bigint {
  let best = 0n;
  for (const d of rules) {
    if (distinct >= d.minDistinctItems && d.discountAmount > best) best = d.discountAmount;
  }
  return best > subtotal ? subtotal : best;
}

export interface Estimate {
  /** 入場 ×1、午餐便當 ×1 */
  lines: string;
  distinct: number;
  subtotal: bigint;
  discount: bigint;
  payable: bigint;
  /** Worked out here, not yet the server's: shown with 估計. */
  estimated: boolean;
}

/**
 * The amounts of the seats chosen. While they are the saved ones the
 * server's numbers stand; otherwise an estimate with the pinned price of
 * items already held and the current price of new ones (RG-07).
 */
export function estimate(
  items: readonly EventItem[],
  rules: readonly EventDiscount[],
  seats: Seats,
  r: Registration | undefined,
): Estimate {
  const chosen = items.filter((i) => (seats.get(i.id) ?? 0) > 0);
  const lines = chosen.map((i) => `${i.name} ×${seats.get(i.id)}`).join('、');
  if (r && sameSeats(seats, savedSeats(r))) {
    return {
      lines,
      distinct: chosen.length,
      subtotal: r.subtotal,
      discount: r.discount,
      payable: r.summary?.payable ?? r.subtotal - r.discount,
      estimated: false,
    };
  }
  let subtotal = 0n;
  for (const i of chosen) {
    const pinned = r?.items.find((h) => h.eventItemId === i.id)?.unitPrice;
    subtotal += (pinned ?? i.price) * BigInt(seats.get(i.id) ?? 0);
  }
  const discount = discountFor(rules, chosen.length, subtotal);
  return {
    lines,
    distinct: chosen.length,
    subtotal,
    discount,
    payable: subtotal - discount,
    estimated: true,
  };
}

export interface SummaryLine {
  id: string;
  /** 入場 ×2; an item of one seat each is only its name. */
  label: string;
  /** The line's amount without the currency: 600. */
  value: string;
}

/**
 * The seats chosen, one line an item, for the summary beside the items: the
 * pinned price of items already held and the current price of new ones, as
 * estimate() adds them up.
 */
export function summaryLines(
  items: readonly EventItem[],
  seats: Seats,
  r: Registration | undefined,
): SummaryLine[] {
  return items
    .filter((i) => (seats.get(i.id) ?? 0) > 0)
    .map((i) => {
      const quantity = seats.get(i.id) ?? 0;
      const pinned = r?.items.find((h) => h.eventItemId === i.id)?.unitPrice;
      return {
        id: i.id,
        label: i.allowMultiple ? `${i.name} ×${quantity}` : i.name,
        value: groupDigits(((pinned ?? i.price) * BigInt(quantity)).toString()),
      };
    });
}

/** The line over the amount in the phone's bottom bar: 2 個項目，已折 NT$50，估計. */
export function barLine(e: Estimate): string {
  if (e.distinct === 0) return '還沒選項目';
  const parts = [`${e.distinct} 個項目`];
  if (e.discount > 0n) parts.push(`已折 ${formatTwd(e.discount)}`);
  if (e.estimated) parts.push('估計');
  return parts.join('，');
}

/** Beside the items' heading, the rules as a member reads them: 選 2 個項目折 NT$50，3 個折 NT$120. */
export function discountRules(rules: readonly EventDiscount[]): string {
  const sorted = rules
    .filter((d) => d.discountAmount > 0n)
    .sort((a, b) => a.minDistinctItems - b.minDistinctItems);
  return sorted
    .map((d, i) =>
      i === 0
        ? `選 ${d.minDistinctItems} 個項目折 ${formatTwd(d.discountAmount)}`
        : `${d.minDistinctItems} 個折 ${formatTwd(d.discountAmount)}`,
    )
    .join('，');
}

/** Whether two seat choices hold the same seats (zeros ignored). */
export function sameSeats(a: Seats, b: Seats): boolean {
  const keys = new Set([...a.keys(), ...b.keys()]);
  for (const k of keys) if ((a.get(k) ?? 0) !== (b.get(k) ?? 0)) return false;
  return true;
}

/**
 * The line under the items: 多項目優惠：已選 2 個項目，折 NT$50。 or how many
 * more items reach the next rule; empty without rules.
 */
export function discountHint(rules: readonly EventDiscount[], e: Estimate): string {
  if (rules.length === 0) return '';
  if (e.discount > 0n) {
    const amount = `折 ${formatTwd(e.discount)}${e.estimated ? '（估計）' : ''}`;
    return `多項目優惠：已選 ${e.distinct} 個項目，${amount}。`;
  }
  const next = [...rules]
    .filter((d) => d.minDistinctItems > e.distinct && d.discountAmount > 0n)
    .sort((a, b) => a.minDistinctItems - b.minDistinctItems)[0];
  if (!next) return '';
  const more = next.minDistinctItems - e.distinct;
  return `多項目優惠：再選 ${more} 個項目，折 ${formatTwd(next.discountAmount)}。`;
}

/** The status tag under the title: 開放中 · 還有 33 天, 已截止, 草稿, 已封存. */
export function statusTag(ev: Event, now: Date): Tag {
  return statusTagAt(ev.effectiveStatus, ev.settings?.registrationDeadline, now);
}

/**
 * statusTag from the event's status and registration deadline alone, which is
 * what a registration carries (RG-15). Not home.ts's statusTagAt: that one
 * has no draft or archived tag.
 */
export function statusTagAt(
  status: LifecycleStatus,
  deadline: Timestamp | undefined,
  now: Date,
): Tag {
  if (
    status === LifecycleStatus.OPEN &&
    (!deadline || now.getTime() < timestampDate(deadline).getTime())
  ) {
    const left = deadline ? timeLeft(timestampDate(deadline), now) : undefined;
    return {
      label: left ? `開放中 · ${left.text}` : '開放中',
      tone: left?.closing ? 'warn' : 'selected',
    };
  }
  const tone: UiTagTone = 'neutral';
  if (status === LifecycleStatus.DRAFT) return { label: '草稿', tone };
  if (status === LifecycleStatus.ARCHIVED) return { label: '已封存', tone };
  return { label: '已截止', tone: 'closed' };
}

/**
 * 12/20（日）13:00–18:00 in the event's own zone (EV-06), with one suffix at the
 * end (12/20（日）13:00–18:00（GMT+9）) when that zone's offset is not the
 * default's or the device's. A year, and "same day", are the zone's.
 */
export function eventTime(ev: Event, now: Date): string {
  const s = ev.settings;
  if (!s?.startTime) return '';
  const zone = s.timeZone;
  const start = timestampDate(s.startTime);
  const end = s.endTime ? timestampDate(s.endTime) : undefined;
  const endText = !end
    ? ''
    : isSameDay(start, end, zone)
      ? `–${formatTime(end, zone, false)}`
      : `–${formatDeadline(end, now, zone, false)}`;
  return `${formatDeadline(start, now, zone, false)}${endText}${zoneSuffix(end ?? start, zone)}`;
}

export interface EventFact {
  label: string;
  value: string;
}

/** The cells under the time and the place: 報名截止 12/18（五）23:59, 收款 現金或轉帳, 主辦 小安. */
export function eventFacts(ev: Event, now: Date): EventFact[] {
  const s = ev.settings;
  const facts: EventFact[] = [];
  if (s?.registrationDeadline) {
    facts.push({
      label: '報名截止',
      value: formatDeadline(timestampDate(s.registrationDeadline), now),
    });
  }
  const methods = [s?.payment?.cashEnabled && '現金', s?.payment?.transferEnabled && '轉帳'].filter(
    Boolean,
  );
  if (methods.length) facts.push({ label: '收款', value: methods.join('或') });
  if (ev.creator?.displayName) facts.push({ label: '主辦', value: ev.creator.displayName });
  return facts;
}

export interface EventState extends Tag {
  /** 還有 9 天截止報名, 不限時間, 還沒開放報名; empty once closed. */
  words: string;
}

/**
 * The line under the event's name: a tag (開放中, 最後 24 小時, 已截止, 草稿,
 * 已封存) and how long registering stays open, the way the group-buy page
 * says it. A draft and an archived event are not a result, so their tag is
 * the plain grey one, not the stamp.
 */
export function eventState(ev: Event, now: Date): EventState {
  if (!isOpen(ev, now)) {
    if (ev.effectiveStatus === LifecycleStatus.DRAFT) {
      return { label: '草稿', tone: 'neutral', words: '還沒開放報名' };
    }
    return ev.effectiveStatus === LifecycleStatus.ARCHIVED
      ? { label: '已封存', tone: 'neutral', words: '' }
      : { label: '已截止', tone: 'closed', words: '' };
  }
  const deadline = ev.settings?.registrationDeadline;
  if (!deadline) return { label: '開放中', tone: 'selected', words: '不限時間' };
  const left = timeLeft(timestampDate(deadline), now);
  return {
    label: left.closing ? '最後 24 小時' : '開放中',
    tone: left.closing ? 'warn' : 'selected',
    words: `${left.text}截止報名`,
  };
}

export interface RegisteredCard {
  /** 應付 NT$400 · 已付 NT$0 */
  amounts: string;
  status: Tag;
  /** What was reported and waits, or why the last report came back. */
  note: string;
  /** Everything owed is reported. */
  waiting: boolean;
}

/** The card at the top of a member's registration: amounts as the server sent them. */
export function registeredCard(r: Registration): RegisteredCard {
  const s = r.summary;
  const status = PAYMENT_STATUS[s?.status ?? PaymentStatus.UNSPECIFIED] ?? {
    label: '',
    tone: 'neutral',
  };
  const p = paymentProgress(s, r.payments);
  const note = p.waiting
    ? p.reported
    : [p.rejected, p.reported && `還要付 ${formatTwd(p.left)}，${p.reported}`]
        .filter(Boolean)
        .join('；');
  return {
    amounts: `應付 ${formatTwd(s?.payable ?? 0n)} · 已付 ${formatTwd(s?.confirmedAmount ?? 0n)}`,
    status,
    note,
    waiting: p.waiting,
  };
}

function fromContact(c: Contact | undefined, withNote: boolean): ContactDraft | undefined {
  if (!c || c.platform === ContactPlatform.UNSPECIFIED || !c.handle) return undefined;
  return { platform: c.platform, handle: c.handle, note: withNote ? c.note : '' };
}

/** The contact to start from: this registration's, else the profile's default. */
export function startContact(r: Registration | undefined, me: Me | null): ContactDraft {
  return fromContact(r?.contact, true) ?? fromContact(me?.defaultContact, false) ?? EMPTY_CONTACT;
}

/** The notice block shows while the event has one this registration has not agreed to. */
export function needsNotice(ev: Event, r: Registration | undefined): boolean {
  return !!ev.settings?.noticeText.trim() && !r?.noticeAgreedAt;
}

/**
 * Why the member cannot change the registration, or only cannot cancel it
 * (A-18), and whom to ask. Empty while both are possible.
 */
export function lockedNote(ev: Event, r: Registration, now: Date): string {
  if (r.canModify && r.canCancel) return '';
  const who = ev.creator?.displayName ? `（${ev.creator.displayName}）` : '';
  if (!r.canModify) {
    return isOpen(ev, now)
      ? `主辦人不開放自行修改或取消報名；要調整請聯絡主辦人${who}。`
      : `${ev.effectiveStatus === LifecycleStatus.ARCHIVED ? '活動已封存' : '報名已截止'}，無法修改或取消報名；要調整請聯絡主辦人${who}。`;
  }
  const why = r.payments.some((p) => p.status === PaymentRecordStatus.CONFIRMED)
    ? '主辦人已經確認收到付款，'
    : r.items.some((i) => i.attendedQuantity > 0)
      ? '已經有人到場，'
      : '';
  return `${why}不能自己取消報名；要取消請聯絡主辦人${who}。`;
}
