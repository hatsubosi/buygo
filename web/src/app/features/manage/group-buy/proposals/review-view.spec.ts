import { create } from '@bufbuild/protobuf';
import { describe, expect, it } from 'vitest';
import {
  GroupBuySchema,
  OrderItemStatus,
  OrderSchema,
  PricingMode,
  ProductSchema,
  ProxyFeeKind,
  RoundingMethod,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { pricerOf, unitOf, type Pricer } from '../../../../core/groupbuy/proposal-price';
import { acceptPreview, feeDropped } from './review-view';

/** The design's examples: rate 0.215, rounded up to whole NT$, 3% of fee. */
const PER_ITEM: Pricer = {
  wholeOrder: false,
  currency: 'JPY',
  rate: '0.215',
  vipRate: '',
  mode: 'ceil',
  digits: 0,
  feeKind: ProxyFeeKind.PERCENT,
  feeAmount: 0n,
  feePercent: '3',
};

describe('acceptPreview', () => {
  it('gives example 1: unit 2,720, fee 82, 5,604 for two', () => {
    expect(acceptPreview(PER_ITEM, '12,650', 2, false)).toBe(
      '（單價 NT$2,720＋代購費 NT$82）× 2，共 NT$5,604',
    );
  });

  it('uses the VIP rate for a VIP, a fixed fee as it is, and no fee at all', () => {
    // 12650 × 0.21 = 2656.5 → 2657; 2657 × 0.03 = 79.71 → 80.
    expect(acceptPreview({ ...PER_ITEM, vipRate: '0.21' }, '12650', 1, true)).toBe(
      '（單價 NT$2,657＋代購費 NT$80）× 1，共 NT$2,737',
    );
    expect(
      acceptPreview(
        { ...PER_ITEM, feeKind: ProxyFeeKind.FIXED, feeAmount: 100n },
        '12650',
        2,
        false,
      ),
    ).toBe('（單價 NT$2,720＋代購費 NT$100）× 2，共 NT$5,640');
    expect(acceptPreview({ ...PER_ITEM, feeKind: ProxyFeeKind.NONE }, '12650', 2, false)).toBe(
      '單價 NT$2,720 × 2，共 NT$5,440',
    );
  });

  it('rounds the fee as the group buy does', () => {
    // 2,720 × 2.5% = 68; to tens, rounded down: unit 2,710, fee 60.
    const tens = { ...PER_ITEM, mode: 'floor' as const, digits: 1, feePercent: '2.5' };
    expect(unitOf(tens, '12650', false)).toEqual({ unit: 2710n, fee: 60n });
    expect(unitOf({ ...PER_ITEM, feePercent: '100' }, '12650', false)?.fee).toBe(2720n);
    expect(unitOf({ ...PER_ITEM, feePercent: '0.01' }, '12650', false)?.fee).toBe(1n);
  });

  it('shows only the foreign subtotal under whole-order pricing', () => {
    const whole = { ...PER_ITEM, wholeOrder: true };
    expect(acceptPreview(whole, '12650', 2, false)).toBe('外幣小計 ¥25,300');
    expect(acceptPreview(whole, '12.55', 3, false)).toBe('外幣小計 ¥37.65');
  });

  it('is empty until the price and the quantity can be read', () => {
    expect(acceptPreview(PER_ITEM, 'abc', 2, false)).toBe('');
    expect(acceptPreview(PER_ITEM, '100', null, false)).toBe('');
    expect(acceptPreview(PER_ITEM, '100', 0, false)).toBe('');
  });
});

describe('pricerOf', () => {
  it('rounds down to whole NT$ without a rounding, like the server', () => {
    const p = pricerOf(create(GroupBuySchema, { settings: { exchangeRate: '0.215' } }));
    expect([p.mode, p.digits, p.feeKind]).toEqual(['floor', 0, ProxyFeeKind.NONE]);
    const set = pricerOf(
      create(GroupBuySchema, {
        settings: {
          pricingMode: PricingMode.WHOLE_ORDER,
          rounding: { method: RoundingMethod.ROUND, digit: 1 },
        },
      }),
    );
    expect([set.wholeOrder, set.mode, set.digits]).toEqual([true, 'round', 1]);
  });
});

describe('feeDropped', () => {
  const product = (id: string, price: string) =>
    create(ProductSchema, { id, priceOriginal: price, specs: [{ id: `${id}-s` }] });
  const one = product('a', '12650');
  const other = product('b', '1000');
  const item = (specId: string, quantity: number, unitProxyFee?: bigint, failed = false) => ({
    specId,
    quantity,
    unitProxyFee,
    memberProposed: true,
    status: failed ? OrderItemStatus.FAILED : OrderItemStatus.UNORDERED,
  });

  it('sums what the product’s own live lines carry under per-item pricing', () => {
    const order = create(OrderSchema, {
      proxyFee: 999n,
      items: [
        item('a-s', 1, 82n),
        item('a-s', 2, 84n),
        item('a-s', 1, 82n, true),
        item('b-s', 1, 7n),
      ],
    });
    expect(feeDropped(PER_ITEM, order, one, [one, other], false)).toBe(250n);
  });

  it('takes the fee of the others from the order’s under whole-order pricing', () => {
    const whole = { ...PER_ITEM, wholeOrder: true };
    // (25300 + 1000) × 0.215 = 5654.5 → 5655; 3% → 170. Without a: 215 → 7.
    const order = create(OrderSchema, {
      proxyFee: 170n,
      items: [item('a-s', 2), item('b-s', 1)],
    });
    expect(feeDropped(whole, order, one, [one, other], false)).toBe(163n);
    const fixed = { ...whole, feeKind: ProxyFeeKind.FIXED, feeAmount: 100n };
    const paid = create(OrderSchema, { proxyFee: 300n, items: order.items });
    expect(feeDropped(fixed, paid, one, [one, other], false)).toBe(200n);
    const none = create(OrderSchema, { proxyFee: 7n, items: [item('b-s', 1)] });
    expect(feeDropped(whole, none, one, [one, other], false)).toBe(0n);
  });
});
