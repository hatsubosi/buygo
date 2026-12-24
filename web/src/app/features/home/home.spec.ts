import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { describe, expect, it } from 'vitest';

import {
  LifecycleStatus,
  PaymentStatus,
  PaymentSummarySchema,
} from '../../core/api/gen/buygo/v1/common_pb';
import { GroupBuySchema, OrderSchema } from '../../core/api/gen/buygo/v1/groupbuy_pb';
import {
  GetHomeFeaturedResponseSchema,
  TodoKind,
  TodoSchema,
} from '../../core/api/gen/buygo/v1/user_pb';
import { overrideDeviceTimeZone } from '../../shared/utils/local-time';
import { card, emptyText, greeting, hero, homeCase, isOpenNow, mineText, todoRows } from './home';

const NOW = new Date('2026-12-08T04:00:00Z'); // 12:00 Taipei
const HOUR = 60 * 60 * 1000;
const at = (ms: number) => timestampFromDate(new Date(+NOW + ms));

function gb(status: LifecycleStatus, deadlineIn?: number) {
  return create(GroupBuySchema, {
    id: 'g1',
    status,
    effectiveStatus: status,
    productCount: 3,
    creator: { displayName: '小安' },
    settings: {
      title: '大阪藥妝',
      deadline: deadlineIn === undefined ? undefined : at(deadlineIn),
    },
  });
}

function order(status: PaymentStatus, difference: bigint, quantity = 3) {
  return create(OrderSchema, {
    groupBuyId: 'g1',
    items: [{ quantity }],
    summary: { status, difference },
  });
}

describe('greeting', () => {
  // Taipei is UTC+8.
  it.each([
    ['2026-12-07T20:59:00Z', '晚安'],
    ['2026-12-07T21:00:00Z', '早安'],
    ['2026-12-08T02:59:00Z', '早安'],
    ['2026-12-08T03:00:00Z', '午安'],
    ['2026-12-08T09:59:00Z', '午安'],
    ['2026-12-08T10:00:00Z', '晚安'],
  ])('at %s says %s', (iso, word) => {
    expect(greeting('', new Date(iso))).toBe(word);
    expect(greeting('小明', new Date(iso))).toBe(`小明，${word}`);
  });
});

describe('greeting on other devices', () => {
  it('goes by the time of the device, not of Taipei', () => {
    const at = new Date('2026-12-08T00:30:00Z'); // 08:30 Taipei, 09:30 Tokyo, 19:30 the evening before in New York
    expect(greeting('', at)).toBe('早安');
    overrideDeviceTimeZone('America/New_York');
    expect(greeting('', at)).toBe('晚安');
    overrideDeviceTimeZone('Asia/Tokyo');
    expect(greeting('小明', new Date('2026-12-08T01:30:00Z'))).toBe('小明，早安');
    expect(greeting('小明', new Date('2026-12-08T02:00:00Z'))).toBe('小明，午安');
  });
});

describe('isOpenNow', () => {
  it('needs an open status and a deadline still ahead', () => {
    expect(isOpenNow(gb(LifecycleStatus.OPEN, HOUR), NOW)).toBe(true);
    expect(isOpenNow(gb(LifecycleStatus.OPEN), NOW)).toBe(true);
    expect(isOpenNow(gb(LifecycleStatus.OPEN, 0), NOW)).toBe(false);
    expect(isOpenNow(gb(LifecycleStatus.CLOSED, HOUR), NOW)).toBe(false);
  });
});

describe('homeCase', () => {
  const none = create(GetHomeFeaturedResponseSchema);
  it('features a group buy or an event, else tells empty from fresh', () => {
    expect(homeCase(create(GetHomeFeaturedResponseSchema, { groupBuyId: 'g1' }), [])).toBe(
      'featured',
    );
    expect(homeCase(create(GetHomeFeaturedResponseSchema, { eventId: 'e1' }), [])).toBe('featured');
    expect(homeCase(none, [gb(LifecycleStatus.CLOSED)])).toBe('empty');
    expect(homeCase(none, [])).toBe('fresh');
    expect(homeCase(undefined, [])).toBe('fresh');
  });
});

describe('hero', () => {
  it('counts down a group buy and turns closing inside 24 hours', () => {
    const h = hero(
      create(GetHomeFeaturedResponseSchema, {
        groupBuyId: 'g1',
        title: '零食團',
        creatorDisplayName: '浩子',
        itemCount: 403,
        coverImageUrl: '/c.jpg',
        deadline: at(5 * HOUR + 12 * 60_000),
      }),
      NOW,
    );
    expect(h).toEqual({
      id: 'g1',
      link: '/g/g1',
      title: '零食團',
      size: 1,
      facts: [
        { label: '截止', value: '今天 17:12' },
        { label: '主辦', value: '浩子' },
        { label: '商品', value: '403 項' },
      ],
      cover: '/c.jpg',
      countdown: '剩 5 小時 12 分截止',
      closing: true,
    });
  });

  it('shrinks a long title in two steps: past 10 characters and past 20', () => {
    const sized = (title: string) =>
      hero(create(GetHomeFeaturedResponseSchema, { groupBuyId: 'g1', title }), NOW).size;
    expect(sized('十個字的團購名稱剛剛好')).toBe(2);
    expect(sized('十個字的團購名稱剛好')).toBe(1);
    expect(sized('二'.repeat(20))).toBe(2);
    expect(sized('二'.repeat(21))).toBe(3);
    // One character, not two UTF-16 units.
    expect(sized('𠮷'.repeat(10))).toBe(1);
  });

  it('shows days and no closing beyond 24 hours', () => {
    const h = hero(
      create(GetHomeFeaturedResponseSchema, { groupBuyId: 'g1', deadline: at(24 * HOUR + 1) }),
      NOW,
    );
    expect(h.countdown).toBe('還有 1 天截止');
    expect(h.closing).toBe(false);
  });

  it('links an event and has no countdown without a deadline', () => {
    const h = hero(
      create(GetHomeFeaturedResponseSchema, {
        eventId: 'e1',
        creatorDisplayName: '小安',
        itemCount: 2,
      }),
      NOW,
    );
    expect(h.id).toBe('e1');
    expect(h.link).toBe('/e/e1');
    expect(h.facts).toEqual([
      { label: '主辦', value: '小安' },
      { label: '項目', value: '2 個' },
    ]);
    expect(h.countdown).toBe('不限時間');
    expect(h.closing).toBe(false);
  });
});

describe('mineText', () => {
  it('reads the server summary', () => {
    expect(mineText(undefined)).toBe('');
    expect(mineText(order(PaymentStatus.UNPAID, 900n, 4))).toBe('我訂了 4 件 · 尚未付款');
    expect(mineText(order(PaymentStatus.PARTIAL, 85n))).toBe('我訂了 3 件 · 部分付款，應補 NT$85');
    expect(mineText(order(PaymentStatus.OVERPAID, -20n))).toBe('我訂了 3 件 · 溢付，應退 NT$20');
    expect(mineText(order(PaymentStatus.PAID, 0n))).toBe('我訂了 3 件 · 已付清');
  });
});

describe('card', () => {
  it('tags an open group buy by its time left, which it shows on a line of its own', () => {
    expect(card(gb(LifecycleStatus.OPEN, 3 * 24 * HOUR), undefined, NOW)).toMatchObject({
      status: { label: '開放中', tone: 'selected' },
      left: '還有 3 天截止',
    });
    expect(card(gb(LifecycleStatus.OPEN, 2 * HOUR), undefined, NOW)).toMatchObject({
      status: { label: '開放中', tone: 'warn' },
      left: '剩 2 小時 0 分截止',
    });
    expect(card(gb(LifecycleStatus.OPEN), undefined, NOW)).toMatchObject({
      status: { label: '開放中', tone: 'selected' },
      left: '',
    });
  });

  it('marks a closed one and carries the member order', () => {
    const c = card(gb(LifecycleStatus.CLOSED, -HOUR), order(PaymentStatus.UNPAID, 1n), NOW);
    expect(c).toMatchObject({
      id: 'g1',
      link: '/g/g1',
      title: '大阪藥妝',
      meta: '小安 主辦，3 項商品',
      left: '',
      status: { label: '已截止', tone: 'closed' },
      mine: '我訂了 3 件 · 尚未付款',
      open: false,
    });
  });
});

describe('todoRows and emptyText', () => {
  const pay = (groupBuyId: string, amount: bigint) =>
    create(TodoSchema, { kind: TodoKind.PAY_DIFFERENCE, groupBuyId, title: 't', amount });

  it('words each kind and links the order or the event', () => {
    const rows = todoRows(
      [
        pay('g1', 1300n),
        pay('g2', 85n),
        create(TodoSchema, { kind: TodoKind.CHOOSE_PICKUP, groupBuyId: 'g3' }),
        create(TodoSchema, { kind: TodoKind.FILL_STORE_SYSTEM, groupBuyId: 'g4' }),
        create(TodoSchema, { kind: TodoKind.PAY_DIFFERENCE, eventId: 'e1', amount: 200n }),
      ],
      [
        order(PaymentStatus.UNPAID, 1300n),
        { ...order(PaymentStatus.PARTIAL, 85n), groupBuyId: 'g2' },
      ],
    );
    expect(rows.map((r) => [r.text, r.link])).toEqual([
      ['尚未付款 NT$1,300', '/g/g1/order'],
      ['應補 NT$85', '/g/g2/order'],
      ['要選取貨方式', '/g/g3/order'],
      ['要到超商系統填寫', '/g/g4/order'],
      ['應補 NT$200', '/e/e1'],
    ]);
    expect(new Set(rows.map((r) => r.key)).size).toBe(5);
  });

  it('counts the payments waiting for someone who runs it', () => {
    const rows = todoRows(
      [
        create(TodoSchema, { kind: TodoKind.CONFIRM_PAYMENTS, groupBuyId: 'g1', count: 2 }),
        create(TodoSchema, { kind: TodoKind.CONFIRM_PAYMENTS, eventId: 'e1', count: 1 }),
      ],
      [],
    );
    expect(rows.map((r) => [r.text, r.link])).toEqual([
      ['2 筆付款待確認', '/manage/g/g1/payments'],
      ['1 筆付款待確認', '/manage/e/e1/payments'],
    ]);
  });

  it('counts the proposals waiting for someone who runs it', () => {
    const rows = todoRows(
      [create(TodoSchema, { kind: TodoKind.REVIEW_PROPOSALS, groupBuyId: 'g1', count: 3 })],
      [],
    );
    expect(rows.map((r) => [r.text, r.link])).toEqual([
      ['3 筆提出的商品要審核', '/manage/g/g1/products/proposals'],
    ]);
  });

  it('asks for the rest of a partial report', () => {
    const part = order(PaymentStatus.UNPAID, 924n);
    part.summary = create(PaymentSummarySchema, {
      status: PaymentStatus.UNPAID,
      difference: 924n,
      pendingAmount: 300n,
    });
    expect(todoRows([pay('g1', 624n)], [part])[0].text).toBe('還要付 NT$624');
    expect(mineText(part)).toContain('還要付 NT$624，已回報 NT$300，等主辦人確認');
  });

  it('adds what is due under the empty message', () => {
    const base = '有新的團購開放時會出現在這裡。';
    expect(emptyText([])).toBe(base);
    expect(emptyText([create(TodoSchema, { kind: TodoKind.CHOOSE_PICKUP })])).toBe(base);
    expect(emptyText([pay('g1', 85n)])).toBe(`${base}你有 1 張訂單要補款 NT$85。`);
    expect(emptyText([pay('g1', 85n), pay('g2', 10n)])).toBe(`${base}你有 2 張訂單要補款。`);
  });
});

describe('a group buy with nothing listed that takes proposals', () => {
  const taking = (status: LifecycleStatus, open = true, productCount = 0) =>
    create(GroupBuySchema, {
      id: 'g1',
      status,
      effectiveStatus: status,
      productCount,
      creator: { displayName: '小安' },
      settings: { title: '大阪藥妝', proxy: { proposalsOpen: open } },
    });
  const featured = create(GetHomeFeaturedResponseSchema, {
    groupBuyId: 'g1',
    itemCount: 0,
    takesProposals: true,
  });

  it('says 可提出商品 instead of 0 項, on the list and on the featured card', () => {
    const list = taking(LifecycleStatus.OPEN);
    expect(card(list, undefined, NOW).meta).toBe('小安 主辦，可提出商品');
    expect(hero(featured, NOW).facts).toContainEqual({ label: '商品', value: '可提出商品' });
  });

  it.each([
    ['the switch is off', taking(LifecycleStatus.OPEN, false), '0 項'],
    ['it is closed', taking(LifecycleStatus.CLOSED), '0 項'],
    ['a product is listed', taking(LifecycleStatus.OPEN, true, 2), '2 項'],
  ])('keeps the count when %s', (_, list, words) => {
    expect(card(list, undefined, NOW).meta).toBe(`小安 主辦，${words}商品`);
  });

  it('keeps the count on a featured card that takes no proposals, or has a product', () => {
    const none = create(GetHomeFeaturedResponseSchema, { groupBuyId: 'g1', itemCount: 0 });
    expect(hero(none, NOW).facts).toContainEqual({ label: '商品', value: '0 項' });
    const listed = create(GetHomeFeaturedResponseSchema, {
      groupBuyId: 'g1',
      itemCount: 2,
      takesProposals: true,
    });
    expect(hero(listed, NOW).facts).toContainEqual({ label: '商品', value: '2 項' });
  });
});
