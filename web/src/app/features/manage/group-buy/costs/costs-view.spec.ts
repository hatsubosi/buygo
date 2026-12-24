import { create } from '@bufbuild/protobuf';
import { timestampNow } from '@bufbuild/protobuf/wkt';
import { describe, expect, it } from 'vitest';
import { UserRefSchema } from '../../../../core/api/gen/buygo/v1/common_pb';
import {
  CostKind,
  CostSchema,
  CostShareSchema,
  GetProfitSummaryResponseSchema,
  PickupOptionSchema,
  PickupType,
  RepriceRowSchema,
  SplitMethod,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import {
  costAmount,
  costDraft,
  costErrors,
  costInput,
  costLabel,
  costState,
  profitView,
  rateError,
  repriceLines,
  repriceSummary,
  shareRows,
  shippingNote,
  twd,
} from './costs-view';

const user = (displayName: string) => create(UserRefSchema, { displayName });

describe('costs view', () => {
  it('names a cost state from sharing and confirmation', () => {
    expect(costState(create(CostSchema, { shared: false }))).toBe('absorbed');
    expect(costState(create(CostSchema, { shared: true }))).toBe('preview');
    expect(costState(create(CostSchema, { shared: true, shareConfirmedAt: timestampNow() }))).toBe(
      'confirmed',
    );
  });

  it('writes amounts as entered and signed TWD', () => {
    expect(costAmount(create(CostSchema, { currency: 'JPY', amount: '1800' }))).toBe('¥1,800');
    expect(costAmount(create(CostSchema, { currency: 'TWD', amount: '3200.5' }))).toBe(
      'NT$3,200.5',
    );
    expect(twd(1950n)).toBe('NT$1,950');
    expect(twd(-40n)).toBe('-NT$40');
  });

  it('checks the cost fields like the server (CO-06)', () => {
    const ok = {
      kind: CostKind.CUSTOMS,
      name: ' 關稅 ',
      amount: '1,950',
      currency: 'TWD',
      shared: true,
      split: SplitMethod.BY_AMOUNT,
    };
    expect(costErrors(ok)).toEqual({});
    expect(costInput(ok)).toEqual({
      kind: CostKind.CUSTOMS,
      name: '關稅',
      amount: '1950',
      currency: 'TWD',
      shared: true,
      splitMethod: SplitMethod.BY_AMOUNT,
    });
    expect(costErrors({ ...ok, kind: CostKind.UNSPECIFIED, name: '', amount: '' })).toEqual({
      kind: '請選擇費用類別',
      name: '請填寫費用名稱',
      amount: '請填寫金額',
    });
    expect(costErrors({ ...ok, amount: '1.234' }).amount).toBe('金額最多兩位小數');
    expect(costErrors({ ...ok, amount: '0' }).amount).toBe('金額要大於 0');
    expect(costErrors({ ...ok, name: 'x'.repeat(101) }).name).toBe('名稱最多 100 個字');
  });

  it('reads a typed cost amount the way every amount field does', () => {
    const ok = {
      kind: CostKind.CUSTOMS,
      name: '關稅',
      amount: '１，９５０．５',
      currency: 'TWD',
      shared: true,
      split: SplitMethod.BY_AMOUNT,
    };
    // Full-width digits, comma and full stop reach the request as 1950.5.
    expect(costErrors(ok)).toEqual({});
    expect(costInput(ok).amount).toBe('1950.5');
    // A misplaced comma is refused, not dropped.
    for (const amount of ['1,,950', ',5', '5,']) {
      expect(costErrors({ ...ok, amount }).amount, amount).toBe('金額要是數字');
    }
    // A negative amount is said to be negative, not to have too many decimals.
    expect(costErrors({ ...ok, amount: '-5' }).amount).toBe('金額要大於 0');
    expect(costErrors({ ...ok, amount: '－５' }).amount).toBe('金額要大於 0');
    expect(costErrors({ ...ok, amount: '1e3' }).amount).toBe('金額要是數字');
    expect(costErrors({ ...ok, amount: '12abc' }).amount).toBe('金額要是數字');
    expect(costErrors({ ...ok, amount: '1.234' }).amount).toBe('金額最多兩位小數');
    expect(costErrors({ ...ok, amount: '12345678901' }).amount).toBe('金額的整數最多十位');
    expect(costErrors({ ...ok, amount: '9,999,999,999.99' })).toEqual({});
  });

  it('defaults an unset split method to 按商品金額比例 when editing', () => {
    expect(costDraft(create(CostSchema, { splitMethod: SplitMethod.UNSPECIFIED })).split).toBe(
      SplitMethod.BY_AMOUNT,
    );
  });

  it('checks rates: the quote rate is required, the actual one is not', () => {
    expect(rateError('', true)).toBe('請填寫報價匯率');
    expect(rateError('', false)).toBe('');
    expect(rateError('0.205', true)).toBe('');
    expect(rateError('0', false)).toBe('匯率最多六位小數，要大於 0');
    expect(rateError('0.1234567', true)).toBe('匯率最多六位小數，要大於 0');
    for (const ok of ['１２３４．５', '１２３', '０．２１５', ' 0.21 '])
      expect(rateError(ok, true), ok).toBe('');
    for (const bad of [
      'abc',
      '1e3',
      '+1',
      '-1',
      '0,0',
      '1234567',
      '0.0000000',
      '1,234.5',
      '0,215',
      '1,5',
      '１，５',
    ])
      expect(rateError(bad, false), bad).toBe('匯率最多六位小數，要大於 0');
  });

  it('lists shares as sent, approximate for estimates', () => {
    const shares = [create(CostShareSchema, { user: user('小明'), amount: 85n })];
    expect(shareRows(shares)).toEqual([{ name: '小明', amount: '85' }]);
    expect(shareRows(shares, true)).toEqual([{ name: '小明', amount: '約 85' }]);
  });

  it('writes the domestic shipping fees from the pickup options', () => {
    expect(
      shippingNote([
        create(PickupOptionSchema, { type: PickupType.HOME, fee: 120n }),
        create(PickupOptionSchema, { type: PickupType.SELF, fee: 0n }),
        create(PickupOptionSchema, { type: PickupType.STORE, fee: 60n }),
      ]),
    ).toBe('自取 0、店到店 60、宅配 120');
  });

  it('counts refunds and dues by the sign of the new difference', () => {
    const rows = [
      create(RepriceRowSchema, { newDifference: 45n }),
      create(RepriceRowSchema, { newDifference: -60n }),
      create(RepriceRowSchema, { newDifference: 0n }),
      create(RepriceRowSchema, { newDifference: 820n }),
    ];
    expect(repriceSummary({ rows, oldGoodsTotal: 21100n, newGoodsTotal: 20150n })).toEqual({
      people: 4,
      oldTotal: '21,100',
      newTotal: '20,150',
      refunds: 1,
      due: 2,
    });
  });

  it('writes each re-price row with pending payments and the new difference', () => {
    const [mia, ahua, even] = repriceLines([
      create(RepriceRowSchema, {
        orderId: 'o1',
        user: user('Mia'),
        oldPayable: 860n,
        payableChange: -40n,
        newPayable: 820n,
        confirmedAmount: 0n,
        pendingAmount: 860n,
        newDifference: 820n,
      }),
      create(RepriceRowSchema, {
        orderId: 'o2',
        user: user('阿華'),
        payableChange: 15n,
        newDifference: -60n,
      }),
      create(RepriceRowSchema, { orderId: 'o3', newDifference: 0n }),
    ]);
    expect(mia).toEqual({
      orderId: 'o1',
      name: 'Mia',
      oldPayable: '860',
      change: '-40',
      newPayable: '820',
      confirmed: '0',
      pending: '另有 860 待確認',
      difference: { label: '應補 820', tone: 'warn' },
    });
    expect(ahua.change).toBe('+15');
    expect(ahua.pending).toBe('');
    expect(ahua.difference).toEqual({ label: '應退 60', tone: 'info' });
    expect(even.difference).toEqual({ label: '已付清', tone: 'plain' });
  });

  it('shows the formula of a foreign-currency cost in the profit list', () => {
    const jpy = create(CostSchema, {
      name: '海外運送',
      currency: 'JPY',
      amount: '1800',
      amountTwd: 360n,
    });
    const twdCost = create(CostSchema, {
      name: '關稅',
      currency: 'TWD',
      amount: '1950',
      amountTwd: 1950n,
    });
    expect(costLabel(jpy, '0.200')).toBe('海外運送 ¥1,800 × 0.200');
    expect(costLabel(twdCost, '0.200')).toBe('關稅');
    expect(costLabel(jpy, '')).toBe('海外運送');
    expect(costLabel({ ...jpy, shared: true } as typeof jpy, '0.200')).toBe(
      '海外運送 ¥1,800 × 0.200（預估中）',
    );
  });

  it('lays out the profit from GetProfitSummary only', () => {
    const p = create(GetProfitSummaryResponseSchema, {
      goodsRevenue: 21100n,
      shareRevenue: 1950n,
      adjustments: 0n,
      revenue: 23050n,
      confirmedPayments: 18460n,
      shippingCollected: 1260n,
      goodsCost: 17200n,
      costs: [
        create(CostSchema, { name: '國際運費', shared: true, amountTwd: 3200n }),
        create(CostSchema, {
          name: '關稅',
          shared: true,
          shareConfirmedAt: timestampNow(),
          amountTwd: 1950n,
        }),
      ],
      cost: 22350n,
      profit: 700n,
      rateUsed: '0.205',
      usedQuoteRate: true,
    });
    const v = profitView(p);
    expect(v.revenue.map((l) => [l.label, l.value])).toEqual([
      ['商品', '21,100'],
      ['已確定的分攤', '1,950'],
      ['收入合計', '23,050'],
      ['其中已確認收款', '18,460'],
      ['另代收國內運費（不計入獲利）', '1,260'],
    ]);
    expect(v.cost.map((l) => [l.label, l.value])).toEqual([
      ['商品（依 0.205）', '17,200'],
      ['國際運費（預估中）', '3,200'],
      ['關稅', '1,950'],
      ['成本合計', '22,350'],
    ]);
    expect(v.profit).toBe('NT$700');
    expect(v.rateNote).toBe('還沒填實際結匯匯率，暫用報價匯率');
    const loss = profitView(
      create(GetProfitSummaryResponseSchema, { profit: -5n, adjustments: -50n }),
    );
    expect(loss.negative).toBe(true);
    expect(loss.rateNote).toBe('');
    expect(loss.revenue.map((l) => l.label)).toContain('加減項');
  });
});

describe('the proxy fee beside the goods', () => {
  const totals = { rows: [], oldGoodsTotal: 5566n, newGoodsTotal: 5566n };

  it('shows the fee totals of a re-price when there is a fee, old and new', () => {
    const changed = repriceSummary({ ...totals, oldProxyFeeTotal: 164n, newProxyFeeTotal: 276n });
    expect(changed.fee).toEqual({ before: '164', after: '276' });
    expect(repriceSummary({ ...totals, oldProxyFeeTotal: 0n, newProxyFeeTotal: 0n }).fee).toBe(
      undefined,
    );
  });

  it('gives the fee its own row after 商品 in the profit view, when there is one', () => {
    const view = profitView(
      create(GetProfitSummaryResponseSchema, {
        goodsRevenue: 5440n,
        proxyFeeRevenue: 164n,
        revenue: 5604n,
      }),
    );
    expect(view.revenue.slice(0, 2)).toEqual([
      { label: '商品', value: '5,440' },
      { label: '代購費', value: '164' },
    ]);
    const without = profitView(create(GetProfitSummaryResponseSchema, { goodsRevenue: 5440n }));
    expect(without.revenue.map((l) => l.label)).not.toContain('代購費');
  });
});
