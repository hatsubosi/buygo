import { create } from '@bufbuild/protobuf';
import { describe, expect, it } from 'vitest';

import {
  ContactPlatform,
  PaymentMethod,
  PaymentSchema,
} from '../../core/api/gen/buygo/v1/common_pb';
import {
  GroupBuySchema,
  OrderSchema,
  PaymentTiming,
  PickupInfoMode,
  PickupTiming,
  PickupType,
  type GroupBuy,
  type Order,
} from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { MeSchema } from '../../core/api/gen/buygo/v1/user_pb';
import {
  EMPTY_CONTACT,
  EMPTY_PICKUP,
  contactInit,
  pickupInit,
  type PickupDraft,
} from '../../core/groupbuy/order-draft';
import {
  accountDigits,
  contactErrors,
  defaultContact,
  defaultPickup,
  feeLabel,
  needsNotice,
  paymentTimingNote,
  pickupErrors,
  pickupLine,
  recipientCleared,
  recipientLine,
  shippingEstimate,
} from './checkout';

function gb(
  o: { notice?: string; timing?: PickupTiming; external?: boolean; only?: PickupType } = {},
): GroupBuy {
  const options = o.only
    ? [{ type: o.only, fee: 0n }]
    : [
        { type: PickupType.SELF, fee: 0n, note: '面交（限雙北）' },
        {
          type: PickupType.STORE,
          fee: 60n,
          infoMode: o.external ? PickupInfoMode.EXTERNAL_LINK : PickupInfoMode.COLLECT,
        },
        { type: PickupType.HOME, fee: 120n },
      ];
  return create(GroupBuySchema, {
    id: 'g1',
    settings: {
      noticeText: o.notice ?? '',
      pickupTiming: o.timing ?? PickupTiming.AT_ORDER,
      pickupOptions: options,
    },
  });
}

function order(o: Parameters<typeof create<typeof OrderSchema>>[1]): Order {
  return create(OrderSchema, o);
}

const store: PickupDraft = {
  ...EMPTY_PICKUP,
  type: PickupType.STORE,
  storeBrand: '7-ELEVEN',
  storeName: ' 松江門市 ',
  recipientName: '王小明',
  recipientPhone: '0912-345-678',
  address: '不該送出',
};

describe('checkout helpers', () => {
  it('asks for the notice only while there is one this order has not agreed to', () => {
    expect(needsNotice(gb(), undefined)).toBe(false);
    expect(needsNotice(gb({ notice: '  ' }), undefined)).toBe(false);
    expect(needsNotice(gb({ notice: '先付款' }), undefined)).toBe(true);
    expect(needsNotice(gb({ notice: '先付款' }), order({ noticeAgreedAt: { seconds: 1n } }))).toBe(
      false,
    );
  });

  it('labels the fee', () => {
    expect(feeLabel(0n)).toBe('免運');
    expect(feeLabel(60n)).toBe('+NT$60');
  });

  it('takes the contact from the order, then the profile, then the latest other order', () => {
    const line = { platform: ContactPlatform.LINE, handle: 'ming', note: '晚上方便' };
    const me = create(MeSchema, {
      defaultContact: { platform: ContactPlatform.DISCORD, handle: 'd' },
    });
    const others = [
      order({
        groupBuyId: 'g0',
        createdAt: { seconds: 1n },
        contact: { platform: ContactPlatform.PLURK, handle: 'old' },
      }),
      order({
        groupBuyId: 'g2',
        createdAt: { seconds: 5n },
        contact: { platform: ContactPlatform.OTHER, handle: 'new', note: 'x' },
      }),
      order({
        groupBuyId: 'g1',
        createdAt: { seconds: 9n },
        contact: { platform: ContactPlatform.LINE, handle: 'self' },
      }),
    ];
    expect(defaultContact(order({ contact: line }), me, others, 'g1')).toEqual(line);
    expect(defaultContact(undefined, me, others, 'g1')).toEqual({
      platform: ContactPlatform.DISCORD,
      handle: 'd',
      note: '',
    });
    // The note is per order, so the latest other order's note is not taken.
    expect(defaultContact(undefined, null, others, 'g1')).toEqual({
      platform: ContactPlatform.OTHER,
      handle: 'new',
      note: '',
    });
    expect(defaultContact(undefined, null, [], 'g1')).toEqual(EMPTY_CONTACT);
  });

  it('takes the pickup from the order, then a past order of an offered type, then the only option', () => {
    const home = {
      type: PickupType.HOME,
      address: '台北市',
      recipientName: 'A',
      recipientPhone: '1',
    };
    expect(defaultPickup(gb(), order({ pickup: home }), []).address).toBe('台北市');
    const past = [
      order({ groupBuyId: 'g0', createdAt: { seconds: 9n }, pickup: home }),
      order({ groupBuyId: 'g2', createdAt: { seconds: 5n }, pickup: { type: PickupType.SELF } }),
    ];
    expect(defaultPickup(gb(), undefined, past).type).toBe(PickupType.HOME);
    // HOME is not offered here, so the older SELF one is taken.
    expect(defaultPickup(gb({ only: PickupType.SELF }), undefined, past).type).toBe(
      PickupType.SELF,
    );
    expect(defaultPickup(gb({ only: PickupType.STORE }), undefined, [])).toEqual({
      ...EMPTY_PICKUP,
      type: PickupType.STORE,
    });
    expect(defaultPickup(gb(), undefined, [])).toEqual(EMPTY_PICKUP);
  });

  it('skips past orders whose recipient was cleared (GB-22)', () => {
    const cleared = [
      { type: PickupType.HOME },
      { type: PickupType.STORE, storeBrand: '7-ELEVEN', storeName: '松江門市' },
    ];
    const older = order({
      groupBuyId: 'g2',
      createdAt: { seconds: 5n },
      pickup: {
        type: PickupType.HOME,
        address: '台北市',
        recipientName: '王',
        recipientPhone: '1',
      },
    });
    for (const pickup of cleared) {
      const past = order({ groupBuyId: 'g0', createdAt: { seconds: 9n }, pickup });
      expect(recipientCleared(past.pickup)).toBe(true);
      expect(defaultPickup(gb(), undefined, [past, older]).address).toBe('台北市');
      expect(defaultPickup(gb(), undefined, [past])).toEqual(EMPTY_PICKUP);
    }
    expect(recipientCleared(older.pickup)).toBe(false);
    // Nothing was ever kept for these: not chosen, self pickup, the store's own system.
    expect(recipientCleared(undefined)).toBe(false);
    expect(recipientCleared(order({ pickup: { type: PickupType.SELF } }).pickup)).toBe(false);
    expect(recipientCleared(order({ pickup: { type: PickupType.STORE } }).pickup)).toBe(false);
  });

  it('says when the digits of a transfer were cleared', () => {
    const pay = (method: PaymentMethod, accountLast5: string) =>
      accountDigits(create(PaymentSchema, { method, accountLast5 }));
    expect(pay(PaymentMethod.TRANSFER, '40217')).toBe('40217');
    expect(pay(PaymentMethod.TRANSFER, '')).toBe('已清掉');
    expect(pay(PaymentMethod.CASH, '')).toBe('');
  });

  it('requires the fields the pickup type uses', () => {
    expect(pickupErrors(gb(), EMPTY_PICKUP)).toEqual({ type: '請選擇取貨方式' });
    expect(pickupErrors(gb(), { ...EMPTY_PICKUP, type: PickupType.SELF })).toEqual({});
    expect(pickupErrors(gb(), { ...EMPTY_PICKUP, type: PickupType.STORE })).toEqual({
      storeBrand: '請填寫超商',
      storeName: '請填寫門市名稱',
      recipientName: '請填寫收件人姓名',
      recipientPhone: '請填寫手機',
    });
    expect(
      pickupErrors(gb({ external: true }), { ...EMPTY_PICKUP, type: PickupType.STORE }),
    ).toEqual({});
    expect(Object.keys(pickupErrors(gb(), { ...EMPTY_PICKUP, type: PickupType.HOME }))).toEqual([
      'address',
      'recipientName',
      'recipientPhone',
    ]);
    expect(pickupErrors(gb(), store)).toEqual({});
  });

  it('counts lengths in characters at the boundary', () => {
    const at = (n: number) => ({ ...store, storeName: '店'.repeat(n) });
    expect(pickupErrors(gb(), at(50)).storeName).toBeUndefined();
    expect(pickupErrors(gb(), at(51)).storeName).toBe('門市名稱最多 50 個字');
    const c = { platform: ContactPlatform.LINE, handle: 'a', note: '字'.repeat(500) };
    expect(contactErrors(c)).toEqual({});
    expect(contactErrors({ ...c, note: '字'.repeat(501) }).note).toBe('備註最多 500 個字');
    expect(contactErrors({ ...c, handle: 'x'.repeat(101) }).handle).toBe('ID 最多 100 個字');
    expect(contactErrors(EMPTY_CONTACT)).toEqual({
      platform: '請選擇聯絡方式',
      handle: '請填寫 ID',
    });
  });

  it('estimates shipping from the kept fee, the option, or nothing when chosen later', () => {
    const kept = order({ pickup: { type: PickupType.STORE }, shippingFee: 45n });
    expect(shippingEstimate(gb(), kept, store)).toBe(45n);
    expect(shippingEstimate(gb(), kept, { ...store, type: PickupType.HOME })).toBe(120n);
    expect(shippingEstimate(gb(), undefined, store)).toBe(60n);
    expect(shippingEstimate(gb({ timing: PickupTiming.AT_ARRIVAL }), undefined, store)).toBe(0n);
  });

  it('describes the pickup and the recipient', () => {
    expect(pickupLine(gb(), store)).toBe('店到店 · 7-ELEVEN 松江門市');
    expect(pickupLine(gb({ external: true }), store)).toBe('店到店 · 下單後到超商系統填寫');
    expect(recipientLine(gb(), store)).toBe('王小明 · 0912-345-678');
    expect(recipientLine(gb({ external: true }), store)).toBe('');
    expect(recipientLine(gb(), { ...store, type: PickupType.SELF })).toBe('');
  });

  it('tells when to pay', () => {
    expect(paymentTimingNote(PaymentTiming.AT_ORDER, 1300n, false)).toContain(
      '送出後請付款 NT$1,300',
    );
    expect(paymentTimingNote(PaymentTiming.AT_ORDER, 1300n, true)).toBe(
      '送出後，訂單頁會顯示還要付多少。',
    );
    expect(paymentTimingNote(PaymentTiming.AT_DELIVERY, 1300n, true)).toContain('出貨時才收款');
  });

  it('sends only the fields the pickup type uses, trimmed', () => {
    expect(pickupInit(store, false)).toEqual({
      type: PickupType.STORE,
      storeBrand: '7-ELEVEN',
      storeName: '松江門市',
      recipientName: '王小明',
      recipientPhone: '0912-345-678',
    });
    expect(pickupInit(store, true)).toEqual({ type: PickupType.STORE });
    expect(pickupInit({ ...store, type: PickupType.SELF }, false)).toEqual({
      type: PickupType.SELF,
    });
    expect(pickupInit({ ...store, type: PickupType.HOME }, false)).toEqual({
      type: PickupType.HOME,
      address: '不該送出',
      recipientName: '王小明',
      recipientPhone: '0912-345-678',
    });
    expect(contactInit({ platform: ContactPlatform.LINE, handle: ' a ', note: ' ' })).toEqual({
      platform: ContactPlatform.LINE,
      handle: 'a',
      note: '',
    });
  });
});
