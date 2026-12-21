import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { describe, expect, it } from 'vitest';

import {
  ContactPlatform,
  LifecycleStatus,
  PaymentRecordStatus,
  PaymentStatus,
} from '../../core/api/gen/buygo/v1/common_pb';
import {
  EventDiscountSchema,
  EventItemSchema,
  EventSchema,
  RegistrationSchema,
  type EventItem,
} from '../../core/api/gen/buygo/v1/event_pb';
import { MeSchema } from '../../core/api/gen/buygo/v1/user_pb';
import { MAX_ITEM_QUANTITY } from '../../core/groupbuy/cart';
import { overrideDeviceTimeZone } from '../../shared/utils/local-time';
import {
  discountFor,
  barLine,
  discountHint,
  discountRules,
  estimate,
  eventFacts,
  eventState,
  eventTime,
  isOpen,
  itemLine,
  lockedNote,
  needsNotice,
  registeredCard,
  sameSeats,
  savedSeats,
  startContact,
  summaryLines,
  statusTag,
} from './event-page';

function must<T>(value: T | null | undefined): T {
  if (value === null || value === undefined) throw new Error('missing');
  return value;
}

// 2026-11-17 12:00 Taipei.
const now = new Date('2026-11-17T04:00:00Z');
const at = (iso: string) => timestampFromDate(new Date(iso));

const entry = create(EventItemSchema, {
  id: 'entry',
  name: '入場',
  price: 300n,
  maxParticipants: 24,
  registeredQuantity: 18,
  remaining: 6,
  allowMultiple: true,
});
const lunch = create(EventItemSchema, {
  id: 'lunch',
  name: '午餐便當',
  price: 150n,
  registeredQuantity: 11,
  allowMultiple: true,
});
const dice = create(EventItemSchema, {
  id: 'dice',
  name: '紀念骰子',
  price: 80n,
  minParticipants: 8,
  maxParticipants: 10,
  registeredQuantity: 6,
  remaining: 4,
  belowMinimum: true,
});
const rules = [
  create(EventDiscountSchema, { minDistinctItems: 2, discountAmount: 50n }),
  create(EventDiscountSchema, { minDistinctItems: 3, discountAmount: 120n }),
];

function event(effectiveStatus = LifecycleStatus.OPEN) {
  return create(EventSchema, {
    id: 'ev',
    effectiveStatus,
    creator: { id: 'u', displayName: '小安' },
    settings: {
      title: '12/20 桌遊聚會',
      startTime: at('2026-12-20T05:00:00Z'),
      endTime: at('2026-12-20T10:00:00Z'),
      location: '台北市中山區 骰子工坊',
      registrationDeadline: at('2026-12-18T15:59:00Z'),
      payment: { cashEnabled: true, transferEnabled: true },
    },
  });
}

const registration = create(RegistrationSchema, {
  id: 'r',
  items: [
    { eventItemId: 'entry', itemName: '入場', quantity: 1, unitPrice: 280n, attendedQuantity: 1 },
    { eventItemId: 'lunch', itemName: '午餐便當', quantity: 1, unitPrice: 150n },
  ],
  subtotal: 430n,
  discount: 50n,
  summary: { payable: 380n, confirmedAmount: 0n, difference: 380n, status: PaymentStatus.UNPAID },
  contact: { platform: ContactPlatform.LINE, handle: 'xiaoming', note: '晚到' },
});

describe('event page', () => {
  it('is open only while open and before the deadline', () => {
    expect(isOpen(event(), now)).toBe(true);
    expect(isOpen(event(), new Date('2026-12-19T00:00:00Z'))).toBe(false);
    expect(isOpen(event(LifecycleStatus.CLOSED), now)).toBe(false);
    const noDeadline = event();
    must(noDeadline.settings).registrationDeadline = undefined;
    expect(isOpen(noDeadline, new Date('2030-01-01T00:00:00Z'))).toBe(true);
  });

  it('shows each item with its cap, seats taken, minimum and full', () => {
    expect(itemLine(entry, undefined)).toMatchObject({
      price: 'NT$300',
      capacity: '上限 24，已報 18',
      tags: [],
      min: 0,
      max: 6,
      single: false,
      full: false,
    });
    // No cap: still at most 100,000 seats on one registration.
    expect(itemLine(lunch, undefined)).toMatchObject({
      capacity: '不限，已報 11',
      max: MAX_ITEM_QUANTITY,
    });
    expect(itemLine(dice, undefined)).toMatchObject({
      single: true,
      max: 1,
      tags: [{ label: '下限 8，還差 2', tone: 'warn' }],
    });
    const full = create(EventItemSchema, { ...entry, remaining: 0, registeredQuantity: 24 });
    expect(itemLine(full, undefined)).toMatchObject({
      full: true,
      max: 0,
      tags: [{ label: '已額滿', tone: 'closed' }],
    });
  });

  it('stops at 100,000 seats even when more remain', () => {
    const big = create(EventItemSchema, { ...entry, remaining: 250_000 });
    expect(itemLine(big, undefined).max).toBe(MAX_ITEM_QUANTITY);
  });

  it('counts the seats held as free and floors at the seats arrived', () => {
    const full = create(EventItemSchema, { ...entry, remaining: 0, registeredQuantity: 24 });
    // Held 1 of a full item: still changeable down to the one arrived.
    expect(itemLine(full, registration)).toMatchObject({
      full: false,
      min: 1,
      max: 1,
      attended: 1,
    });
    expect(itemLine(entry, registration)).toMatchObject({ min: 1, max: 7 });
  });

  it('tags 已額滿 only when the registration holds none of the full item', () => {
    const full = create(EventItemSchema, { ...entry, remaining: 0, registeredQuantity: 24 });
    expect(itemLine(full, undefined).tags).toEqual([{ label: '已額滿', tone: 'closed' }]);
    expect(itemLine(full, registration).tags).toEqual([]);
  });

  it('takes the largest reached discount, at most the subtotal', () => {
    expect(discountFor(rules, 1, 1000n)).toBe(0n);
    expect(discountFor(rules, 2, 1000n)).toBe(50n);
    expect(discountFor(rules, 3, 1000n)).toBe(120n);
    expect(discountFor(rules, 3, 100n)).toBe(100n);
  });

  it('estimates new seats and keeps the server numbers for the saved ones', () => {
    const items: EventItem[] = [entry, lunch, dice];
    const fresh = estimate(
      items,
      rules,
      new Map([
        ['entry', 1],
        ['lunch', 1],
      ]),
      undefined,
    );
    expect(fresh).toEqual({
      lines: '入場 ×1、午餐便當 ×1',
      distinct: 2,
      subtotal: 450n,
      discount: 50n,
      payable: 400n,
      estimated: true,
    });
    const saved = estimate(items, rules, savedSeats(registration), registration);
    expect(saved).toMatchObject({ subtotal: 430n, discount: 50n, payable: 380n, estimated: false });
    // A change: the pinned 280 for 入場, the current 80 for the new 紀念骰子.
    const changed = estimate(
      items,
      rules,
      new Map([
        ['entry', 2],
        ['lunch', 1],
        ['dice', 1],
      ]),
      registration,
    );
    expect(changed).toMatchObject({
      subtotal: 790n,
      discount: 120n,
      payable: 670n,
      estimated: true,
    });
  });

  it('says what the discount is, or how many more items reach one', () => {
    const items = [entry, lunch, dice];
    const two = estimate(
      items,
      rules,
      new Map([
        ['entry', 1],
        ['lunch', 1],
      ]),
      undefined,
    );
    expect(discountHint(rules, two)).toBe('多項目優惠：已選 2 個項目，折 NT$50（估計）。');
    const one = estimate(items, rules, new Map([['entry', 1]]), undefined);
    expect(discountHint(rules, one)).toBe('多項目優惠：再選 1 個項目，折 NT$50。');
    const saved = estimate(items, rules, savedSeats(registration), registration);
    expect(discountHint(rules, saved)).toBe('多項目優惠：已選 2 個項目，折 NT$50。');
    expect(discountHint([], one)).toBe('');
    const three = estimate(
      items,
      [rules[0]],
      new Map([
        ['entry', 1],
        ['lunch', 1],
        ['dice', 1],
      ]),
      undefined,
    );
    expect(discountHint([rules[0]], { ...three, discount: 0n })).toBe('');
  });

  it('compares seat choices ignoring zeros', () => {
    expect(
      sameSeats(
        new Map([
          ['a', 1],
          ['b', 0],
        ]),
        new Map([['a', 1]]),
      ),
    ).toBe(true);
    expect(sameSeats(new Map([['a', 2]]), new Map([['a', 1]]))).toBe(false);
  });

  it('writes the status, time, place and meta lines', () => {
    expect(statusTag(event(), now)).toEqual({ label: '開放中 · 還有 31 天', tone: 'selected' });
    expect(statusTag(event(), new Date('2026-12-18T10:00:00Z')).tone).toBe('warn');
    expect(statusTag(event(LifecycleStatus.CLOSED), now).label).toBe('已截止');
    expect(statusTag(event(LifecycleStatus.DRAFT), now).label).toBe('草稿');
    expect(statusTag(event(LifecycleStatus.ARCHIVED), now).label).toBe('已封存');
    const noDeadline = event();
    must(noDeadline.settings).registrationDeadline = undefined;
    expect(statusTag(noDeadline, now).label).toBe('開放中');

    expect(eventTime(event(), now)).toBe('12/20（日）13:00–18:00');
    const twoDays = event();
    must(twoDays.settings).endTime = at('2026-12-21T10:00:00Z');
    expect(eventTime(twoDays, now)).toBe('12/20（日）13:00–12/21（一）18:00');
    expect(eventFacts(event(), now)).toEqual([
      { label: '報名截止', value: '12/18（五）23:59' },
      { label: '收款', value: '現金或轉帳' },
      { label: '主辦', value: '小安' },
    ]);
    const bare = event();
    must(bare.settings).registrationDeadline = undefined;
    must(bare.settings).payment = undefined;
    bare.creator = undefined;
    expect(eventFacts(bare, now)).toEqual([]);
  });

  it('writes the state line under the name: a tag and how long registering stays open', () => {
    expect(eventState(event(), now)).toEqual({
      label: '開放中',
      tone: 'selected',
      words: '還有 31 天截止報名',
    });
    expect(eventState(event(), new Date('2026-12-18T10:00:00Z'))).toEqual({
      label: '最後 24 小時',
      tone: 'warn',
      words: '剩 5 小時 59 分截止報名',
    });
    const noDeadline = event();
    must(noDeadline.settings).registrationDeadline = undefined;
    expect(eventState(noDeadline, now)).toEqual({
      label: '開放中',
      tone: 'selected',
      words: '不限時間',
    });
    // Past the deadline while still set to open: closed all the same.
    expect(eventState(event(), new Date('2026-12-19T00:00:00Z'))).toEqual({
      label: '已截止',
      tone: 'closed',
      words: '',
    });
    expect(eventState(event(LifecycleStatus.DRAFT), now)).toEqual({
      label: '草稿',
      tone: 'neutral',
      words: '還沒開放報名',
    });
    expect(eventState(event(LifecycleStatus.ARCHIVED), now)).toEqual({
      label: '已封存',
      tone: 'neutral',
      words: '',
    });
  });

  it('lists the seats chosen for the summary, and says them in one line for the bar', () => {
    const items = [entry, lunch, dice];
    const seats = new Map([
      ['entry', 2],
      ['dice', 1],
      ['lunch', 0],
    ]);
    // 入場 takes several seats and says how many; 紀念骰子 is one seat each.
    expect(summaryLines(items, seats, undefined)).toEqual([
      { id: 'entry', label: '入場 ×2', value: '600' },
      { id: 'dice', label: '紀念骰子', value: '80' },
    ]);
    // A seat already held keeps the price it was registered at (RG-07).
    expect(summaryLines(items, new Map([['entry', 2]]), registration)).toEqual([
      { id: 'entry', label: '入場 ×2', value: '560' },
    ]);
    const two = estimate(items, rules, seats, undefined);
    expect(barLine(two)).toBe('2 個項目，已折 NT$50，估計');
    expect(barLine(estimate(items, [], seats, undefined))).toBe('2 個項目，估計');
    expect(barLine(estimate(items, rules, new Map(), undefined))).toBe('還沒選項目');
    const saved = estimate(
      items,
      rules,
      new Map([
        ['entry', 1],
        ['lunch', 1],
      ]),
      registration,
    );
    expect(barLine(saved)).toBe('2 個項目，已折 NT$50');
  });

  it('says the discount rules beside the heading of the items', () => {
    expect(discountRules(rules)).toBe('選 2 個項目折 NT$50，3 個折 NT$120');
    expect(discountRules([rules[1], rules[0]])).toBe('選 2 個項目折 NT$50，3 個折 NT$120');
    expect(discountRules([rules[0]])).toBe('選 2 個項目折 NT$50');
    expect(discountRules([])).toBe('');
  });

  it('writes the event time in the zone of the event, with one suffix at the end', () => {
    const inZone = (zone: string, start: string, end: string) => {
      const ev = event();
      must(ev.settings).timeZone = zone;
      must(ev.settings).startTime = at(start);
      must(ev.settings).endTime = at(end);
      return ev;
    };
    // A Tokyo event on a Taipei device (default Taipei): 14:00 to 18:00 Tokyo time.
    expect(
      eventTime(inZone('Asia/Tokyo', '2026-12-20T05:00:00Z', '2026-12-20T09:00:00Z'), now),
    ).toBe('12/20（日）14:00–18:00（GMT+9）');
    // Over midnight in the zone shown (Tokyo), though it is the same day in Taipei.
    expect(
      eventTime(inZone('Asia/Tokyo', '2026-12-20T14:30:00Z', '2026-12-20T15:30:00Z'), now),
    ).toBe('12/20（日）23:30–12/21（一）00:30（GMT+9）');
    // The year is judged in the zone shown: 2026-12-31 23:30 in Tokyo is still 2026,
    // while `now` in Tokyo is already 2027 (2026-12-31T15:30Z).
    const newYear = new Date('2026-12-31T15:30:00Z');
    expect(
      eventTime(inZone('Asia/Tokyo', '2026-12-31T14:30:00Z', '2026-12-31T14:50:00Z'), newYear),
    ).toBe('2026/12/31（四）23:30–23:50（GMT+9）');
    // A Hong Kong event shows no suffix on a Taipei device: the same offset.
    expect(
      eventTime(inZone('Asia/Hong_Kong', '2026-12-20T05:00:00Z', '2026-12-20T10:00:00Z'), now),
    ).toBe('12/20（日）13:00–18:00');
    // New York: winter and summer are different offsets.
    expect(
      eventTime(inZone('America/New_York', '2026-07-04T16:00:00Z', '2026-07-04T20:00:00Z'), now),
    ).toBe('07/04（六）12:00–16:00（GMT-4）');
  });

  it('writes a Taipei event with the suffix on a Tokyo device, and the deadline in device time', () => {
    overrideDeviceTimeZone('Asia/Tokyo');
    const ev = event();
    must(ev.settings).timeZone = 'Asia/Taipei';
    expect(eventTime(ev, now)).toBe('12/20（日）13:00–18:00（GMT+8）');
    // Deadline 23:59 Taipei is 00:59 in Tokyo: the device's zone, not the default's.
    expect(eventFacts(ev, now)[0]).toEqual({
      label: '報名截止',
      value: '12/19（六）00:59（GMT+9）',
    });
  });

  it('an event without a zone is shown in the default zone', () => {
    const ev = event();
    must(ev.settings).timeZone = '';
    expect(eventTime(ev, now)).toBe('12/20（日）13:00–18:00');
    must(ev.settings).timeZone = 'Mars/Base';
    expect(eventTime(ev, now)).toBe('12/20（日）13:00–18:00');
  });

  it('says why a registration cannot be changed or cancelled, and whom to ask', () => {
    const r = (o: Parameters<typeof create<typeof RegistrationSchema>>[1]) =>
      create(RegistrationSchema, o);
    expect(lockedNote(event(), r({ canModify: true, canCancel: true }), now)).toBe('');
    expect(lockedNote(event(), r({}), now)).toBe(
      '主辦人不開放自行修改或取消報名；要調整請聯絡主辦人（小安）。',
    );
    const closed = '報名已截止，無法修改或取消報名；要調整請聯絡主辦人（小安）。';
    expect(lockedNote(event(LifecycleStatus.CLOSED), r({}), now)).toBe(closed);
    expect(lockedNote(event(LifecycleStatus.ARCHIVED), r({}), now)).toBe(
      '活動已封存，無法修改或取消報名；要調整請聯絡主辦人（小安）。',
    );
    // Past the deadline while still marked open.
    expect(lockedNote(event(), r({}), new Date('2026-12-19T00:00:00Z'))).toBe(closed);
    expect(
      lockedNote(
        event(),
        r({ canModify: true, payments: [{ status: PaymentRecordStatus.CONFIRMED }] }),
        now,
      ),
    ).toBe('主辦人已經確認收到付款，不能自己取消報名；要取消請聯絡主辦人（小安）。');
    expect(lockedNote(event(), r({ canModify: true, items: [{ attendedQuantity: 1 }] }), now)).toBe(
      '已經有人到場，不能自己取消報名；要取消請聯絡主辦人（小安）。',
    );
  });

  it('shows the registration amounts as the server sent them', () => {
    expect(registeredCard(registration)).toEqual({
      amounts: '應付 NT$380 · 已付 NT$0',
      status: { label: '尚未付款', tone: 'neutral' },
      note: '',
      waiting: false,
    });
    const reported = (pendingAmount: bigint) =>
      registeredCard(
        create(RegistrationSchema, { summary: { payable: 380n, difference: 380n, pendingAmount } }),
      );
    expect(reported(380n)).toMatchObject({ note: '已回報 NT$380，等主辦人確認', waiting: true });
    expect(reported(100n)).toMatchObject({
      note: '還要付 NT$280，已回報 NT$100，等主辦人確認',
      waiting: false,
    });
    // Unpaid with a report that waits: the tag says 待確認, not 尚未付款.
    const waits = (pendingAmount: bigint) =>
      registeredCard(
        create(RegistrationSchema, {
          summary: { status: PaymentStatus.UNPAID, payable: 380n, difference: 380n, pendingAmount },
        }),
      ).status;
    expect(waits(380n)).toEqual({ label: '待確認', tone: 'selected' });
    expect(waits(100n)).toEqual({ label: '待確認', tone: 'selected' });
    expect(waits(0n)).toEqual({ label: '尚未付款', tone: 'neutral' });
    const back = create(RegistrationSchema, {
      summary: { payable: 380n, difference: 380n },
      payments: [{ amount: 380n, status: PaymentRecordStatus.REJECTED, rejectReason: '沒收到' }],
    });
    expect(registeredCard(back).note).toBe('上一筆 NT$380 被退回：沒收到');
  });

  it('starts the contact from the registration, else the profile default', () => {
    expect(startContact(registration, null)).toEqual({
      platform: ContactPlatform.LINE,
      handle: 'xiaoming',
      note: '晚到',
    });
    const me = create(MeSchema, {
      defaultContact: { platform: ContactPlatform.DISCORD, handle: 'ming', note: '不帶' },
    });
    expect(startContact(undefined, me)).toEqual({
      platform: ContactPlatform.DISCORD,
      handle: 'ming',
      note: '',
    });
    expect(startContact(undefined, null).handle).toBe('');
  });

  it('asks for the notice until it is agreed', () => {
    const withNotice = event();
    must(withNotice.settings).noticeText = '活動前五天起不退費。';
    expect(needsNotice(withNotice, undefined)).toBe(true);
    expect(needsNotice(withNotice, registration)).toBe(true);
    const agreed = create(RegistrationSchema, { noticeAgreedAt: at('2026-11-10T00:00:00Z') });
    expect(needsNotice(withNotice, agreed)).toBe(false);
    expect(needsNotice(event(), undefined)).toBe(false);
  });
});
