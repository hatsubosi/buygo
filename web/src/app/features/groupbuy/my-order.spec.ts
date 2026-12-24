import { create, type MessageInitShape } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { describe, expect, it } from 'vitest';
import { overrideDeviceTimeZone } from '../../shared/utils/local-time';

import {
  LifecycleStatus,
  PaymentMethod,
  PaymentRecordStatus,
  PaymentStatus,
} from '../../core/api/gen/buygo/v1/common_pb';
import {
  GroupBuySchema,
  OrderItemStatus,
  OrderSchema,
  PaymentTiming,
  PickupTiming,
  PickupType,
  type Order,
} from '../../core/api/gen/buygo/v1/groupbuy_pb';
import {
  amountRows,
  balance,
  headerTags,
  itemCount,
  itemRows,
  lockedNote,
  orderAlerts,
  paymentRows,
  pickupChangeable,
  pickupView,
  routeStops,
  storeToFill,
} from './my-order';
import {
  acceptedMethods,
  editPayment,
  newPayment,
  paymentErrors,
  toMyPayment,
} from './payment-form';

const gb = create(GroupBuySchema, {
  id: 'g1',
  effectiveStatus: LifecycleStatus.CLOSED,
  creator: { displayName: '小安' },
  settings: {
    pickupTiming: PickupTiming.AT_ARRIVAL,
    payment: { cashEnabled: true, transferEnabled: true },
    pickupOptions: [
      { type: PickupType.STORE, fee: 60n },
      { type: PickupType.HOME, fee: 120n },
    ],
  },
});

function order(o: Exclude<MessageInitShape<typeof OrderSchema>, Order> = {}): Order {
  return create(OrderSchema, { id: 'o1', ...o });
}

const item = (specId: string, quantity: number, status: OrderItemStatus, unitPrice?: bigint) => ({
  specId,
  productName: specId === 'mask' ? '面膜' : 'HEATTECH',
  specName: specId === 'mask' ? '' : '黑 M',
  quantity,
  status,
  unitPrice,
});

describe('my order', () => {
  it('merges items per spec and counts each status', () => {
    const items = [
      item('mask', 2, OrderItemStatus.ARRIVED_DOMESTIC, 320n),
      item('shirt', 1, OrderItemStatus.ARRIVED_OVERSEAS, 280n),
      item('mask', 1, OrderItemStatus.ARRIVED_OVERSEAS, 320n),
      item('shirt', 1, OrderItemStatus.FAILED, 280n),
    ];
    const rows = itemRows(order({ items }).items);
    expect(rows.map((r) => [r.name, r.quantity, r.priceLine, r.tags.map((t) => t.label)])).toEqual([
      ['面膜', 3, 'NT$320 × 3', ['國內抵達 2', '海外抵達 1']],
      ['HEATTECH・黑 M', 1, 'NT$280 × 1', ['失敗 1', '海外抵達 1']],
    ]);
    expect(itemCount(order({ items }).items)).toBe(4);
    // Whole-order pricing has no unit price, so no price line.
    expect(
      itemRows(order({ items: [item('mask', 1, OrderItemStatus.ORDERED)] }).items)[0],
    ).toMatchObject({
      priceLine: '',
      tags: [{ label: '下單完成', tone: 'selected' }],
    });
  });

  it('keeps a row for each bundle a piece is claimed in, named with its number', () => {
    const claim = (bundle: number, quantity: number) => ({
      ...item('a', quantity, OrderItemStatus.UNORDERED, 220n),
      productName: '公仔',
      specName: 'A 款',
      bundleId: `b${bundle}`,
      bundleNumber: bundle,
    });
    const rows = itemRows(order({ items: [claim(1, 1), claim(2, 2)] }).items);
    expect(rows.map((r) => [r.bundleId, r.name, r.quantity, r.priceLine])).toEqual([
      ['b1', '公仔・A 款・第 1 套', 1, 'NT$220 × 1'],
      ['b2', '公仔・A 款・第 2 套', 2, 'NT$220 × 2'],
    ]);
  });

  it('shows the amounts the server sent, with a pickup not chosen yet', () => {
    const o = order({
      goodsAmount: 920n,
      shippingFee: 60n,
      pickup: { type: PickupType.STORE },
      costShares: [{ costName: '關稅分攤', amount: 85n }],
      adjustments: [{ label: '少給一包', amount: -50n }],
      summary: { payable: 1015n, confirmedAmount: 980n, pendingAmount: 0n, difference: 35n },
    });
    expect(amountRows(o)).toEqual([
      { label: '商品', value: '920' },
      { label: '運費（店到店）', value: '60' },
      { label: '關稅分攤', value: '85' },
      { label: '少給一包', value: '-50' },
    ]);
    expect(amountRows(order({ goodsAmount: 920n }))[1]).toEqual({
      label: '運費',
      sub: '選好取貨方式後才會算進來',
      value: '0',
    });
    expect(balance(o)).toEqual({
      payable: 'NT$1,015',
      confirmed: 'NT$980',
      pending: '',
      difference: { label: '應補', value: 'NT$35', tone: 'warn' },
    });
    expect(balance(order({ summary: { difference: -50n } })).difference).toEqual({
      label: '應退',
      value: 'NT$50',
      tone: 'info',
    });
    expect(balance(order({ summary: { difference: 0n } })).difference.value).toBe('已付清');
  });

  it('lists the proxy fee on a row of its own after the goods, only when there is one', () => {
    const o = order({
      goodsAmount: 5440n,
      proxyFee: 164n,
      shippingFee: 60n,
      pickup: { type: PickupType.HOME },
    });
    expect(amountRows(o)).toEqual([
      { label: '商品', value: '5,440' },
      { label: '代購費', value: '164' },
      { label: '運費（宅配）', value: '60' },
    ]);
    expect(amountRows(order({ goodsAmount: 920n, proxyFee: 0n })).map((r) => r.label)).toEqual([
      '商品',
      '運費',
    ]);
  });

  it('says where the pieces are on the route and what they have passed', () => {
    const on = (...items: ReturnType<typeof item>[]) => routeStops(order({ items }).items);
    const stops = on(
      item('mask', 2, OrderItemStatus.ORDERED),
      item('cake', 1, OrderItemStatus.ARRIVED_DOMESTIC),
      item('tea', 4, OrderItemStatus.FAILED),
      item('gum', 3, OrderItemStatus.UNORDERED),
    );
    expect(stops.map((s) => s.label)).toEqual([
      '下單完成',
      '海外抵達',
      '海外發送',
      '國內抵達',
      '發送完成',
    ]);
    expect(stops.map((s) => s.note)).toEqual(['2 件', '', '', '1 件', '']);
    expect(stops.map((s) => s.passed)).toEqual([true, true, true, false, false]);
    // Nothing ordered yet: no stop is lit and none is passed.
    const before = on(item('gum', 3, OrderItemStatus.UNORDERED));
    expect(before.every((s) => !s.note && !s.passed)).toBe(true);
    // Everything delivered: the whole line is behind it.
    const done = on(item('mask', 2, OrderItemStatus.DELIVERED));
    expect(done.map((s) => s.note)).toEqual(['', '', '', '', '2 件']);
    expect(done.map((s) => s.passed)).toEqual([true, true, true, true, false]);
  });

  it('puts the prompts in order and only when they apply', () => {
    const kinds = (o: Order) => orderAlerts(o).map((a) => a.kind);
    expect(kinds(order())).toEqual([]);
    const arrived = order({
      needsPickupChoice: true,
      items: [item('mask', 2, OrderItemStatus.ARRIVED_DOMESTIC)],
      paymentTiming: PaymentTiming.AT_DELIVERY,
      summary: { difference: 640n, confirmedAmount: 0n },
    });
    expect(kinds(arrived)).toEqual(['pickup', 'due']);
    expect(orderAlerts(arrived)[0].text).toBe('你有 2 件商品已到國內，選好之後主辦人才能出貨。');
    expect(orderAlerts(arrived)[1].title).toBe('應付 NT$640');
    // 出貨時才收款 and nothing arrived: nothing to pay yet.
    const waiting = order({
      items: [item('mask', 2, OrderItemStatus.ORDERED)],
      paymentTiming: PaymentTiming.AT_DELIVERY,
      summary: { difference: 640n },
    });
    expect(kinds(waiting)).toEqual([]);
    expect(
      orderAlerts(
        order({
          paymentTiming: PaymentTiming.AT_ORDER,
          summary: { difference: 85n, confirmedAmount: 980n },
        }),
      )[0],
    ).toMatchObject({ kind: 'due', title: '應補 NT$85', tone: 'warn' });
    expect(kinds(order({ summary: { difference: -20n } }))).toEqual(['refund']);
    expect(kinds(order({ paymentTimingChanged: true }))).toEqual(['timing']);
    // Archived: nothing is asked for, the refund still shows (HM-02).
    expect(orderAlerts(arrived, true)).toEqual([]);
    const refund = order({ summary: { difference: -20n }, paymentTimingChanged: true });
    expect(orderAlerts(refund, true).map((a) => a.kind)).toEqual(['refund']);
    const storeInit = {
      pickup: { type: PickupType.STORE },
      pickupExternalUrl: 'https://emap.7-11.com.tw/x',
    };
    const store = order(storeInit);
    expect(kinds(store)).toEqual(['store']);
    expect(
      storeToFill(order({ ...storeInit, pickupExternalDoneAt: timestampFromDate(new Date()) })),
    ).toBe('');
    expect(storeToFill(order({ pickup: { type: PickupType.STORE } }))).toBe('');
  });

  it('stops asking for what was reported and waits for the organizer', () => {
    const owed = (pendingAmount: bigint, payments: Order['payments'] = []) =>
      order({
        paymentTiming: PaymentTiming.AT_ORDER,
        summary: { difference: 924n, pendingAmount },
        payments,
      });
    expect(orderAlerts(owed(924n))).toEqual([
      {
        kind: 'reported',
        title: '已回報 NT$924，等主辦人確認',
        text: '現在不用再付款。',
        tone: 'info',
      },
    ]);
    expect(orderAlerts(owed(924n), true).map((a) => a.kind)).toEqual(['reported']);
    expect(balance(owed(924n)).difference.tone).toBe('plain');
    expect(orderAlerts(owed(300n))).toMatchObject([
      {
        kind: 'due',
        title: '還要付 NT$624',
        text: '已回報 NT$300，等主辦人確認',
      },
    ]);
    const rejected = order({
      payments: [{ amount: 924n, status: PaymentRecordStatus.REJECTED, rejectReason: '沒收到' }],
    });
    expect(orderAlerts(owed(0n, rejected.payments))).toMatchObject([
      { kind: 'due', title: '應付 NT$924', text: '上一筆 NT$924 被退回：沒收到' },
    ]);
  });

  it('describes the pickup with its current note', () => {
    expect(pickupView(gb, order())).toEqual({
      line: '還沒選',
      note: '',
      recipient: '',
      storeDone: false,
    });
    const home = order({
      pickup: {
        type: PickupType.HOME,
        address: '台北市',
        recipientName: '王小明',
        recipientPhone: '0912',
      },
      pickupNote: '黑貓宅急便',
    });
    expect(pickupView(gb, home)).toEqual({
      line: '宅配 · 台北市',
      note: '黑貓宅急便',
      recipient: '王小明 · 0912',
      storeDone: false,
    });
    const cleared = '收件資料已清掉（封存滿 90 天）';
    expect(pickupView(gb, order({ pickup: { type: PickupType.HOME } }))).toMatchObject({
      line: '宅配',
      recipient: cleared,
    });
    const store = { type: PickupType.STORE, storeBrand: '7-ELEVEN', storeName: '松江門市' };
    expect(pickupView(gb, order({ pickup: store }))).toMatchObject({
      line: '店到店 · 7-ELEVEN 松江門市',
      recipient: cleared,
    });
    expect(pickupChangeable(order({ items: [item('mask', 1, OrderItemStatus.DELIVERED)] }))).toBe(
      false,
    );
    expect(
      pickupChangeable(order({ items: [item('mask', 1, OrderItemStatus.ARRIVED_DOMESTIC)] })),
    ).toBe(true);
  });

  it('lists payments; only own pending ones can be changed', () => {
    const at = timestampFromDate(new Date('2026-11-08T13:30:00Z'));
    const rows = paymentRows(
      order({
        payments: [
          {
            id: 'a',
            method: PaymentMethod.TRANSFER,
            accountLast5: '40217',
            amount: 980n,
            paidAt: at,
            status: PaymentRecordStatus.CONFIRMED,
          },
          {
            id: 'b',
            method: PaymentMethod.CASH,
            amount: 85n,
            paidAt: at,
            status: PaymentRecordStatus.PENDING,
          },
          {
            id: 'c',
            method: PaymentMethod.CASH,
            amount: 10n,
            status: PaymentRecordStatus.REJECTED,
            rejectReason: '沒收到',
          },
          {
            id: 'd',
            method: PaymentMethod.CASH,
            amount: 5n,
            status: PaymentRecordStatus.PENDING,
            recordedByManager: true,
          },
        ],
      }).payments,
      new Date('2026-12-01T00:00:00Z'),
    );
    expect(
      rows.map((r) => [r.title, r.when, r.amount, r.tag.label, r.rejectReason, r.editable]),
    ).toEqual([
      ['轉帳 · 後五碼 40217', '11/08 21:30', 'NT$980', '已確認', '', false],
      ['現金', '11/08 21:30', 'NT$85', '待確認', '', true],
      ['現金', '', 'NT$10', '已退回', '沒收到', false],
      ['主辦人代記 · 現金', '', 'NT$5', '待確認', '', false],
    ]);
  });

  it('tags a report that waits 待確認 while nothing is confirmed (decision 111)', () => {
    const unpaid = { status: PaymentStatus.UNPAID, payable: 924n, difference: 924n };
    const payTag = (o: ReturnType<typeof order>) => headerTags(gb, o)[1];
    expect(payTag(order({ summary: { ...unpaid, pendingAmount: 924n } }))).toEqual({
      label: '待確認',
      tone: 'selected',
    });
    // A report of part of it waits just the same; the line below says what is left.
    expect(payTag(order({ summary: { ...unpaid, pendingAmount: 500n } })).label).toBe('待確認');
    expect(payTag(order({ summary: unpaid }))).toEqual({ label: '尚未付款', tone: 'neutral' });
    // Once something is confirmed the server's status stays.
    const partial = {
      status: PaymentStatus.PARTIAL,
      payable: 924n,
      confirmedAmount: 500n,
      difference: 424n,
      pendingAmount: 424n,
    };
    expect(payTag(order({ summary: partial })).label).toBe('部分付款');
  });

  it('tags the group buy and payment status, and says why nothing can change', () => {
    expect(headerTags(gb, order({ summary: { status: PaymentStatus.PARTIAL } }))).toEqual([
      { label: '已截止', tone: 'closed' },
      { label: '部分付款', tone: 'warn' },
    ]);
    expect(lockedNote(gb, order())).toBe(
      '已截止，無法修改或取消訂單；要調整請聯絡主辦人（小安）。',
    );
    expect(lockedNote({ ...gb, effectiveStatus: LifecycleStatus.ARCHIVED }, order())).toBe(
      '已封存，無法修改或取消訂單；要調整請聯絡主辦人（小安）。',
    );
    expect(lockedNote(gb, order({ canEditItems: true, canCancel: true }))).toBe('');
    const blocked = (o: Parameters<typeof order>[0]) =>
      lockedNote(gb, order({ canEditItems: true, ...o }));
    const rest = '不能自己取消訂單；要取消請聯絡主辦人（小安）。';
    const paid = { status: PaymentRecordStatus.CONFIRMED };
    // The order the server checks them in (A-3c); failed items do not count.
    expect(blocked({ items: [item('mask', 1, OrderItemStatus.ORDERED)], payments: [paid] })).toBe(
      `已有商品下單完成，${rest}`,
    );
    expect(blocked({ items: [item('mask', 1, OrderItemStatus.FAILED)], payments: [paid] })).toBe(
      `主辦人已經確認收到付款，${rest}`,
    );
    expect(blocked({ costShares: [{ amount: 5n }] })).toBe(`費用已經確定分攤，${rest}`);
  });
});

describe('payment form', () => {
  const now = new Date('2026-11-15T12:10:00Z');

  it('starts from the last transfer digits and what is due', () => {
    const o = order({
      summary: { difference: 85n },
      payments: [
        { method: PaymentMethod.TRANSFER, accountLast5: '11111', createdAt: { seconds: 1n } },
        { method: PaymentMethod.TRANSFER, accountLast5: '40217', createdAt: { seconds: 5n } },
        { method: PaymentMethod.CASH, createdAt: { seconds: 9n } },
      ],
    });
    expect(newPayment(gb, o, now)).toEqual({
      method: PaymentMethod.TRANSFER,
      accountLast5: '40217',
      amount: '85',
      paidAt: '2026-11-15T20:10',
    });
    expect(newPayment(gb, order({ summary: { difference: -5n } }), now).amount).toBe('');
    // What was reported already is not filled in again.
    const reported = (pendingAmount: bigint) =>
      newPayment(gb, order({ summary: { difference: 85n, pendingAmount } }), now).amount;
    expect(reported(25n)).toBe('60');
    expect(reported(85n)).toBe('');
    expect(
      acceptedMethods(create(GroupBuySchema, { settings: { payment: { cashEnabled: true } } })),
    ).toEqual([PaymentMethod.CASH]);
  });

  it('checks the fields like the server (PY-05)', () => {
    const ok = {
      method: PaymentMethod.TRANSFER,
      accountLast5: '40217',
      amount: '85',
      paidAt: '2026-11-15T20:10',
    };
    const all = [PaymentMethod.TRANSFER, PaymentMethod.CASH];
    expect(paymentErrors(ok, all, now)).toEqual({});
    expect(paymentErrors({ ...ok, accountLast5: '4021' }, all, now).accountLast5).toBe(
      '後五碼是五個數字',
    );
    expect(paymentErrors({ ...ok, accountLast5: '' }, all, now).accountLast5).toBe('請填寫後五碼');
    expect(
      paymentErrors({ ...ok, method: PaymentMethod.CASH, accountLast5: '' }, all, now),
    ).toEqual({});
    expect(paymentErrors({ ...ok, amount: '0' }, all, now).amount).toBe('金額要是大於 0 的整數');
    expect(paymentErrors({ ...ok, amount: '8.5' }, all, now).amount).toBe('金額要是大於 0 的整數');
    expect(paymentErrors({ ...ok, amount: '1,085' }, all, now)).toEqual({});
    // One minute after now is too late; now itself is fine.
    expect(paymentErrors({ ...ok, paidAt: '2026-11-15T20:11' }, all, now).paidAt).toBe(
      '付款時間不能晚於現在',
    );
    expect(paymentErrors({ ...ok, paidAt: '' }, all, now).paidAt).toBe('請填寫付款時間');
    expect(paymentErrors(ok, [PaymentMethod.CASH], now).method).toBe('請選擇付款方式');
  });

  it('reads a typed payment amount the way every amount field does', () => {
    const ok = {
      method: PaymentMethod.CASH,
      accountLast5: '',
      amount: '１，０８５',
      paidAt: '2026-11-15T20:10',
    };
    const all = [PaymentMethod.TRANSFER, PaymentMethod.CASH];
    // Full-width digits and comma reach the request as 1085.
    expect(paymentErrors(ok, all, now)).toEqual({});
    expect(toMyPayment(ok).amount).toBe(1085n);
    // A misplaced comma is refused, not dropped.
    for (const amount of ['1,,085', ',85', '85,']) {
      expect(paymentErrors({ ...ok, amount }, all, now).amount, amount).toBe(
        '金額要是大於 0 的整數',
      );
    }
    // The server refuses beyond 1,000,000,000.
    expect(paymentErrors({ ...ok, amount: '1,000,000,000' }, all, now)).toEqual({});
    expect(paymentErrors({ ...ok, amount: '1,000,000,001' }, all, now).amount).toBe('金額太大了');
    expect(paymentErrors({ ...ok, amount: '-5' }, all, now).amount).toBe('金額要是大於 0 的整數');
    expect(paymentErrors({ ...ok, amount: '1e3' }, all, now).amount).toBe('金額要是大於 0 的整數');
    expect(paymentErrors({ ...ok, amount: '  ' }, all, now).amount).toBe('請填寫金額');
  });

  it('sends whole dollars without a float, and no digits for cash', () => {
    const d = {
      method: PaymentMethod.CASH,
      accountLast5: '40217',
      amount: '9,007,199,254,740,993',
      paidAt: '2026-11-15T20:10',
    };
    expect(toMyPayment(d)).toEqual({
      method: PaymentMethod.CASH,
      accountLast5: undefined,
      amount: 9007199254740993n,
      paidAt: new Date('2026-11-15T12:10:00Z'),
    });
    expect(
      editPayment(
        order({
          payments: [
            {
              method: PaymentMethod.TRANSFER,
              accountLast5: '40217',
              amount: 520n,
              paidAt: timestampFromDate(now),
            },
          ],
        }).payments[0],
      ),
    ).toEqual({
      method: PaymentMethod.TRANSFER,
      accountLast5: '40217',
      amount: '520',
      paidAt: '2026-11-15T20:10',
    });
  });

  it('reads the time in the device zone, and keeps the stored one while the text is the same', () => {
    overrideDeviceTimeZone('America/New_York');
    const stored = new Date('2026-11-01T06:30:20Z'); // the second 01:30 in New York
    const d = {
      method: PaymentMethod.CASH,
      accountLast5: '',
      amount: '85',
      paidAt: '2026-11-01T01:30',
    };
    const later = new Date('2026-11-02T00:00:00Z');
    expect(paymentErrors(d, [PaymentMethod.CASH], later, stored)).toEqual({});
    expect(toMyPayment(d, stored).paidAt).toBe(stored);
    // Without the stored one the same text is the earlier 01:30.
    expect(toMyPayment(d).paidAt).toEqual(new Date('2026-11-01T05:30:00Z'));
    // A time the clocks skip is not a time.
    const skipped = { ...d, paidAt: '2026-03-08T02:30' };
    expect(paymentErrors(skipped, [PaymentMethod.CASH], later).paidAt).toBe('請填寫付款時間');
    // And "not later than now" is judged on the instant, whatever the zone.
    expect(
      paymentErrors(
        { ...d, paidAt: '2026-11-15T20:10' },
        [PaymentMethod.CASH],
        new Date('2026-11-15T12:10:00Z'),
      ).paidAt,
    ).toBe('付款時間不能晚於現在');
  });
});
