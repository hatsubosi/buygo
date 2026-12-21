import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { describe, expect, it } from 'vitest';

import { LifecycleStatus, PaymentStatus } from '../../core/api/gen/buygo/v1/common_pb';
import {
  OrderItemStatus,
  OrderSchema,
  PaymentTiming,
  PickupType,
} from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { TodoKind, TodoSchema } from '../../core/api/gen/buygo/v1/user_pb';
import { actionText, amountText, orderCards, orderMeta, paidText } from './my-orders';

const NOW = new Date('2026-12-08T04:00:00Z');
const DAY = 24 * 60 * 60 * 1000;

function must<T>(value: T | null | undefined): T {
  if (value === null || value === undefined) throw new Error('missing');
  return value;
}

const partial = create(OrderSchema, {
  id: 'o1',
  groupBuyId: 'g1',
  groupBuyTitle: '2026 秋季大阪藥妝代購',
  groupBuyStatus: LifecycleStatus.CLOSED,
  paymentTiming: PaymentTiming.AT_ORDER,
  pickup: { type: PickupType.STORE },
  items: [
    { quantity: 2, status: OrderItemStatus.ARRIVED_DOMESTIC },
    { quantity: 1, status: OrderItemStatus.ARRIVED_OVERSEAS },
    { quantity: 5, status: OrderItemStatus.FAILED },
  ],
  summary: {
    status: PaymentStatus.PARTIAL,
    payable: 1065n,
    confirmedAmount: 980n,
    difference: 85n,
  },
});
const unpaid = create(OrderSchema, {
  id: 'o2',
  groupBuyId: 'g2',
  groupBuyTitle: '冬季東京',
  groupBuyStatus: LifecycleStatus.OPEN,
  groupBuyDeadline: timestampFromDate(new Date(+NOW + 15 * DAY)),
  paymentTiming: PaymentTiming.AT_ORDER,
  canEditItems: true,
  items: [{ quantity: 4, status: OrderItemStatus.UNORDERED }],
  summary: { status: PaymentStatus.UNPAID, payable: 1300n, difference: 1300n },
});
const later = create(OrderSchema, {
  id: 'o3',
  groupBuyId: 'g3',
  groupBuyTitle: '韓國文具',
  groupBuyStatus: LifecycleStatus.ARCHIVED,
  paymentTiming: PaymentTiming.AT_DELIVERY,
  items: [{ quantity: 2, status: OrderItemStatus.UNORDERED }],
  summary: { status: PaymentStatus.UNPAID, payable: 460n, difference: 460n },
});
const paid = create(OrderSchema, {
  id: 'o4',
  groupBuyId: 'g4',
  groupBuyStatus: LifecycleStatus.OPEN,
  items: [{ quantity: 5, status: OrderItemStatus.DELIVERED }],
  summary: { status: PaymentStatus.PAID, payable: 1840n, confirmedAmount: 1840n },
});

const pay = (groupBuyId: string, amount: bigint) =>
  create(TodoSchema, { kind: TodoKind.PAY_DIFFERENCE, groupBuyId, amount });

describe('orderMeta', () => {
  it('counts the pieces, then the statuses, then the pickup', () => {
    expect(orderMeta(partial)).toBe('3 件 · 國內抵達 2、海外抵達 1 · 店到店');
  });
  it('says nothing was ordered yet, and whether it can still change', () => {
    expect(orderMeta(unpaid)).toBe('4 件 · 還沒向官方下單，可以修改');
    expect(orderMeta(later)).toBe('2 件 · 還沒向官方下單');
  });
  it('says everything was delivered', () => {
    expect(orderMeta(paid)).toBe('5 件 · 全部發送完成');
  });
});

describe('amounts', () => {
  it('shows the server difference, payable and paid', () => {
    expect(amountText(partial)).toBe('應補 NT$85');
    expect(paidText(partial)).toBe('應付 NT$1,065 · 已付 NT$980');
    expect(amountText(unpaid)).toBe('應付 NT$1,300');
    expect(paidText(unpaid)).toBe('');
    expect(amountText(paid)).toBe('NT$1,840');
    const over = create(OrderSchema, {
      summary: {
        status: PaymentStatus.OVERPAID,
        payable: 100n,
        confirmedAmount: 150n,
        difference: -50n,
      },
    });
    expect(amountText(over)).toBe('應退 NT$50');
  });
});

describe('actionText', () => {
  it('words each todo of an order', () => {
    expect(actionText(pay('g1', 85n), partial)).toBe('請補款 NT$85');
    expect(actionText(pay('g2', 1300n), unpaid)).toBe('訂時先收：請付款 NT$1,300');
    const part = create(OrderSchema, { summary: { difference: 924n, pendingAmount: 300n } });
    expect(actionText(pay('g1', 624n), part)).toBe('還要付 NT$624（已回報 NT$300，等主辦人確認）');
    expect(actionText(create(TodoSchema, { kind: TodoKind.CHOOSE_PICKUP }), unpaid)).toBe(
      '請選擇取貨方式',
    );
    expect(actionText(create(TodoSchema, { kind: TodoKind.FILL_STORE_SYSTEM }), unpaid)).toBe(
      '請到超商系統填寫',
    );
  });
});

describe('orderCards', () => {
  const cards = orderCards([partial, unpaid, later, paid], [pay('g1', 85n), pay('g2', 1300n)], NOW);

  it('keeps the server order', () => {
    expect(cards.map((c) => c.id)).toEqual(['o1', 'o2', 'o3', 'o4']);
  });
  it('marks the orders with a todo and words their action', () => {
    expect(cards.map((c) => c.actions)).toEqual([
      ['請補款 NT$85'],
      ['訂時先收：請付款 NT$1,300'],
      [],
      [],
    ]);
  });
  it('explains an order that is paid at delivery', () => {
    expect(cards[2].note).toBe('出貨時收款，現在不用付');
    expect(cards[3].note).toBe('');
  });
  it('says a full report waits for the organizer', () => {
    const waiting = create(OrderSchema, { summary: { difference: 924n, pendingAmount: 924n } });
    const [c] = orderCards([waiting], [], NOW);
    expect(c.note).toBe('已回報 NT$924，等主辦人確認');
    expect(c.actions).toEqual([]);
  });
  describe('the group buy tag, from the order itself', () => {
    const tagOf = (status: LifecycleStatus, deadlineMs?: number) =>
      orderCards(
        [
          create(OrderSchema, {
            groupBuyStatus: status,
            groupBuyDeadline: deadlineMs ? timestampFromDate(new Date(deadlineMs)) : undefined,
          }),
        ],
        [],
        NOW,
      )[0].groupBuyTag;

    it('says 已封存, neutral, for an archived group buy', () => {
      expect(cards[2].groupBuyTag).toEqual({ label: '已封存', tone: 'neutral' });
    });
    it('says 已截止 for a closed one', () => {
      expect(cards[0].groupBuyTag).toEqual({ label: '已截止', tone: 'closed' });
    });
    it('says 已截止 for an open one whose deadline passed on this device', () => {
      expect(tagOf(LifecycleStatus.OPEN, +NOW - 1000)).toEqual({ label: '已截止', tone: 'closed' });
    });
    it('shows the time left of an open one', () => {
      expect(cards[1].groupBuyTag).toEqual({ label: '開放中 · 還有 15 天', tone: 'selected' });
    });
    it('turns amber in the last 24 hours', () => {
      expect(tagOf(LifecycleStatus.OPEN, +NOW + 5 * 60 * 60 * 1000).tone).toBe('warn');
    });
    it('says plain 開放中 with no deadline', () => {
      expect(cards[3].groupBuyTag).toEqual({ label: '開放中', tone: 'selected' });
    });
  });
  it('links to the order and shows the payment tag', () => {
    expect(cards[0].link).toBe('/g/g1/order');
    expect(must(cards[0].payTag).label).toBe('部分付款');
    expect(cards[0].title).toBe('2026 秋季大阪藥妝代購');
  });

  it('tags an unpaid order 待確認 while its report waits', () => {
    expect(must(cards[1].payTag)).toEqual({ label: '尚未付款', tone: 'neutral' });
    const reported = create(OrderSchema, {
      id: 'o5',
      groupBuyId: 'g2',
      summary: {
        status: PaymentStatus.UNPAID,
        payable: 1300n,
        difference: 1300n,
        pendingAmount: 1300n,
      },
    });
    expect(must(orderCards([reported], [], NOW)[0].payTag)).toEqual({
      label: '待確認',
      tone: 'selected',
    });
  });

  it('carries the cover of the group buy, and none when it has none', () => {
    const withCover = create(OrderSchema, {
      groupBuyId: 'g9',
      groupBuyCoverImageUrl: 'https://img.example.com/covers/g9.webp',
    });
    const [card] = orderCards([withCover], [], NOW);
    expect(card.cover).toBe('https://img.example.com/covers/g9.webp');
    expect(card.coverId).toBe('g9');
    expect(cards[0].cover).toBe('');
  });
});
