import { create } from '@bufbuild/protobuf';
import { timestampNow } from '@bufbuild/protobuf/wkt';
import { describe, expect, it } from 'vitest';
import {
  ContactPlatform,
  ContactSchema,
  PaymentRecordStatus,
  PaymentSchema,
  PaymentStatus,
  PaymentSummarySchema,
} from '../../../../core/api/gen/buygo/v1/common_pb';
import {
  GroupBuySchema,
  GroupBuySettingsSchema,
  OrderItemSchema,
  OrderItemStatus as S,
  OrderSchema,
  PickupInfoMode,
  PickupOptionSchema,
  PickupSchema,
  PickupType,
  ProductSchema,
  ProductSpecSchema,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import {
  canDeliver,
  amountLines,
  canFail,
  contactChanged,
  desiredItems,
  itemPriceLines,
  lockedBySpec,
  orderedItems,
  overLimitText,
  owesMoney,
  paymentBar,
  paymentCell,
  offRoute,
  orderStations,
  pickupCell,
  pickupHeadline,
  specIndex,
  specLabel,
  unorderedBySpec,
} from './order-view';

const item = (id: string, specId: string, quantity: number, status: S) =>
  create(OrderItemSchema, { id, specId, quantity, status });

const ITEMS = [
  item('a', 'm', 2, S.ARRIVED_DOMESTIC),
  item('b', 'm', 1, S.UNORDERED),
  item('c', 'l', 1, S.ARRIVED_OVERSEAS),
  item('d', 'l', 1, S.FAILED),
  item('e', 'c', 3, S.UNORDERED),
  item('f', 'm', 1, S.DELIVERED),
];

describe('order view', () => {
  it('puts the store in the pickup headline', () => {
    const store = create(OrderSchema, {
      pickup: create(PickupSchema, {
        type: PickupType.STORE,
        storeBrand: '7-ELEVEN',
        storeName: '松江門市',
      }),
    });
    expect(pickupHeadline(null, store)).toBe('店到店・7-ELEVEN 松江門市');
    expect(pickupHeadline(null, create(OrderSchema, {}))).toBe('還沒選取貨方式');
    const self = create(OrderSchema, { pickup: create(PickupSchema, { type: PickupType.SELF }) });
    expect(pickupHeadline(null, self)).toBe('自取');
  });

  it('writes each placed row as unit × quantity with a subtotal', () => {
    const row = create(OrderItemSchema, { quantity: 2, unitPrice: 320n });
    expect(itemPriceLines(row)).toEqual({ unit: 'NT$320 × 2', subtotal: 'NT$640' });
    expect(itemPriceLines(create(OrderItemSchema, { quantity: 2 }))).toEqual({
      unit: '',
      subtotal: '',
    });
  });

  it('gives every amount line NT$, a discount as -NT$', () => {
    const order = create(OrderSchema, {
      goodsAmount: 1350n,
      shippingFee: 60n,
      pickup: create(PickupSchema, { type: PickupType.STORE }),
      adjustments: [{ id: 'a', label: '老客戶折讓', amount: -50n } as never],
    });
    expect(amountLines(order).map((l) => l.value)).toEqual(['NT$1,350', 'NT$60', '-NT$50']);
  });

  it('shows the proxy fee to the manager with the other lines of the amount', () => {
    const order = create(OrderSchema, { goodsAmount: 5440n, proxyFee: 1164n });
    expect(amountLines(order).map((l) => [l.label, l.value])).toContainEqual([
      '代購費',
      'NT$1,164',
    ]);
  });

  it('shows the payment state and what is owed, nothing when settled', () => {
    const o = (status: PaymentStatus, difference: bigint) =>
      create(OrderSchema, { summary: create(PaymentSummarySchema, { status, difference }) });
    expect(paymentBar(o(PaymentStatus.PARTIAL, 85n))).toEqual({
      label: '部分付款',
      amount: '應補 NT$85',
      tone: 'warn',
    });
    expect(paymentBar(o(PaymentStatus.UNPAID, 500n))?.label).toBe('尚未付款');
    expect(paymentBar(o(PaymentStatus.OVERPAID, -60n))).toEqual({
      label: '溢付',
      amount: '應退 NT$60',
      tone: 'info',
    });
    expect(paymentBar(o(PaymentStatus.PAID, 0n))).toBeNull();
    expect(owesMoney(o(PaymentStatus.PARTIAL, 85n))).toBe(true);
    expect(owesMoney(o(PaymentStatus.OVERPAID, -60n))).toBe(false);
    expect(owesMoney(null)).toBe(false);
  });

  it('writes the progress and says when 出貨 applies', () => {
    // Pieces per status in status order: the five stops, then the two that are no stop.
    expect(orderStations(ITEMS).map((c) => [c.name, c.count])).toEqual([
      ['下單完成', 0],
      ['海外抵達', 1],
      ['海外發送', 0],
      ['國內抵達', 2],
      ['發送完成', 1],
    ]);
    expect(
      orderStations(ITEMS)
        .filter((c) => c.ready)
        .map((c) => c.name),
    ).toEqual(['國內抵達']);
    expect(offRoute(ITEMS)).toEqual([
      { text: '未下單 4', bad: false },
      { text: '失敗 1', bad: true },
    ]);
    expect(offRoute([item('x', 'm', 1, S.ORDERED)])).toEqual([]);
    const order = create(OrderSchema, { items: ITEMS });
    expect(canDeliver(order)).toBe(true);
    expect(
      canDeliver(create(OrderSchema, { items: [item('x', 'm', 1, S.SHIPPED_OVERSEAS)] })),
    ).toBe(false);
  });

  it('shows the payment status, what is due or over, and what waits', () => {
    const pending = create(PaymentSchema, { status: PaymentRecordStatus.PENDING, amount: 860n });
    const partial = create(OrderSchema, {
      summary: create(PaymentSummarySchema, {
        status: PaymentStatus.PARTIAL,
        difference: 85n,
        pendingAmount: 860n,
      }),
      payments: [pending, create(PaymentSchema, { status: PaymentRecordStatus.CONFIRMED })],
    });
    expect(paymentCell(partial)).toEqual({
      label: '部分付款',
      tone: 'warn',
      amount: '應補 NT$85',
      pending: '有 1 筆 NT$860 待確認',
    });
    const over = create(OrderSchema, {
      summary: create(PaymentSummarySchema, { status: PaymentStatus.OVERPAID, difference: -60n }),
    });
    expect(paymentCell(over)).toEqual({
      label: '溢付',
      tone: 'warn',
      amount: 'NT$60',
      pending: '',
    });
    expect(paymentCell(create(OrderSchema)).label).toBe('尚未付款');
  });

  it('shows the pickup, its note, and what is still missing', () => {
    const gb = create(GroupBuySchema, {
      settings: create(GroupBuySettingsSchema, {
        pickupOptions: [
          create(PickupOptionSchema, {
            type: PickupType.STORE,
            infoMode: PickupInfoMode.EXTERNAL_LINK,
          }),
          create(PickupOptionSchema, { type: PickupType.SELF }),
        ],
      }),
    });
    const order = (type: PickupType, extra = {}) =>
      create(OrderSchema, { pickup: create(PickupSchema, { type }), ...extra });
    expect(pickupCell(gb, create(OrderSchema))).toEqual({
      text: '還沒選取貨方式',
      note: '',
      warn: true,
    });
    expect(pickupCell(gb, order(PickupType.STORE))).toEqual({
      text: '店到店・待填超商資料',
      note: '',
      warn: true,
    });
    expect(
      pickupCell(gb, order(PickupType.STORE, { pickupExternalDoneAt: timestampNow() })).warn,
    ).toBe(false);
    expect(pickupCell(gb, order(PickupType.SELF, { pickupNote: '面交（限雙北）' }))).toEqual({
      text: '自取',
      note: '面交（限雙北）',
      warn: false,
    });
  });

  it('splits items into ordered ones and unordered quantities', () => {
    const order = create(OrderSchema, { items: ITEMS });
    expect(orderedItems(order).map((i) => i.id)).toEqual(['a', 'c', 'd', 'f']);
    expect(Object.fromEntries(unorderedBySpec(order))).toEqual({ m: 1, c: 3 });
    expect(Object.fromEntries(lockedBySpec(order))).toEqual({ m: 3, l: 1 });
    expect(orderedItems(order).map(canFail)).toEqual([true, true, false, false]);
  });

  it('locks only the ordinary pieces of a spec that bundles hold too', () => {
    const order = create(OrderSchema, {
      items: [item('a', 'm', 2, S.ORDERED), { ...item('b', 'm', 5, S.ORDERED), bundleId: 'b1' }],
    });
    expect(Object.fromEntries(lockedBySpec(order))).toEqual({ m: 2 });
  });

  it('sends only changed specs, as locked + unordered totals', () => {
    const order = create(OrderSchema, { items: ITEMS });
    // m: 1 → 4 unordered (3 locked); c unchanged; x newly added; l untouched.
    const draft = new Map([
      ['m', 4],
      ['c', 3],
      ['x', 2],
    ]);
    expect(desiredItems(order, draft).map((d) => [d.specId, d.quantity])).toEqual([
      ['m', 7],
      ['x', 2],
    ]);
    // Removing every unordered piece of c sends c: 0.
    expect(desiredItems(order, new Map([['m', 1]])).map((d) => [d.specId, d.quantity])).toEqual([
      ['c', 0],
    ]);
    // A new order: everything is new.
    expect(desiredItems(null, new Map([['m', 2]])).map((d) => [d.specId, d.quantity])).toEqual([
      ['m', 2],
    ]);
  });

  it('names specs and warns past the per-person limit without blocking', () => {
    const index = specIndex([
      create(ProductSchema, {
        name: '白色戀人',
        specs: [
          create(ProductSpecSchema, { id: 'c', isDefault: true, name: '', priceFinal: 320n }),
        ],
      }),
      create(ProductSchema, {
        name: 'HEATTECH',
        specs: [create(ProductSpecSchema, { id: 'm', name: '黑 M', perPersonLimit: 2 })],
      }),
    ]);
    expect(specLabel(index.get('c'))).toBe('白色戀人');
    expect(specLabel(index.get('m'))).toBe('HEATTECH・黑 M');
    expect(overLimitText(index.get('m'), 2)).toBe('');
    expect(overLimitText(index.get('m'), 3)).toBe('每人限購 2，這次會超過（仍可儲存）');
    expect(overLimitText(index.get('c'), 99)).toBe('');
  });

  it('sends the contact only when it changed', () => {
    const order = create(OrderSchema, {
      contact: create(ContactSchema, { platform: ContactPlatform.LINE, handle: 'ming', note: '' }),
    });
    expect(
      contactChanged(order, { platform: ContactPlatform.LINE, handle: ' ming ', note: '' }),
    ).toBe(false);
    expect(
      contactChanged(order, { platform: ContactPlatform.LINE, handle: 'ming2', note: '' }),
    ).toBe(true);
    expect(contactChanged(null, { platform: ContactPlatform.LINE, handle: 'a', note: '' })).toBe(
      true,
    );
  });
});
