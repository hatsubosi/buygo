import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { describe, expect, it } from 'vitest';

import { LifecycleStatus } from '../../core/api/gen/buygo/v1/common_pb';
import { overrideDeviceTimeZone } from '../../shared/utils/local-time';
import {
  GroupBuySchema,
  OrderSchema,
  PaymentTiming,
  ProductSchema,
  ProductSpecSchema,
} from '../../core/api/gen/buygo/v1/groupbuy_pb';
import {
  SPEC_NAME_COLUMN_MAX,
  availabilityText,
  isLowStock,
  externalLink,
  groupBuyFacts,
  isPlainProduct,
  maxReasonText,
  nextStepLabel,
  nextStepPath,
  priceParts,
  specsInColumns,
  stateWords,
  stripView,
  summaryLines,
} from './shop';

/** The label and amount as the page reads them together. */
const priceLabel = (p: Parameters<typeof priceParts>[0]) => {
  const { lead, amount } = priceParts(p);
  return lead ? `${lead} ${amount}` : amount;
};

// 2026-11-30 12:00 Taipei.
const NOW = new Date('2026-11-30T04:00:00Z');

function gb(deadline: Date | undefined, status = LifecycleStatus.OPEN) {
  return create(GroupBuySchema, {
    id: 'g1',
    effectiveStatus: status,
    settings: { deadline: deadline ? timestampFromDate(deadline) : undefined },
  });
}

const product = (names: string[], prices: bigint[] = names.map(() => 280n)) =>
  create(ProductSchema, {
    id: 'p',
    name: '長袖',
    specs: names.map((name, i) => ({ id: `s${i}`, name, priceFinal: prices[i] })),
  });

describe('specs in columns', () => {
  it('keeps columns up to the threshold and goes to rows past it', () => {
    expect(SPEC_NAME_COLUMN_MAX).toBe(6);
    expect(specsInColumns(product(['黑 S', '一二三四五六']))).toBe(true);
    expect(specsInColumns(product(['黑 S', '一二三四五六七']))).toBe(false);
  });

  it('knows a product without variants', () => {
    const plain = create(ProductSchema, { specs: [{ id: 'd', isDefault: true }] });
    expect(isPlainProduct(plain)).toBe(true);
    expect(isPlainProduct(product(['黑 S']))).toBe(false);
  });
});

describe('labels', () => {
  it('prices a product from its specs, with 起 when they differ', () => {
    expect(priceLabel(product(['a', 'b']))).toBe('NT$280');
    expect(priceLabel(product(['a', 'b'], [1320n, 280n]))).toBe('NT$280 起');
  });

  it('says what is left', () => {
    expect(availabilityText(create(ProductSpecSchema, {}))).toBe('不限量');
    expect(availabilityText(create(ProductSpecSchema, { remaining: 3 }))).toBe('剩 3');
    expect(availabilityText(create(ProductSpecSchema, { remaining: 0 }))).toBe('已售完');
  });

  it('calls 1 to 5 left few, and nothing else', () => {
    const low = (remaining?: number) => isLowStock(create(ProductSpecSchema, { remaining }));
    expect([1, 5].map(low)).toEqual([true, true]);
    // Sold out says 已售完, and no cap is 不限量: neither is "few left".
    expect([0, 6, 100].map(low)).toEqual([false, false, false]);
    expect(low()).toBe(false);
  });

  it('explains why plus stopped', () => {
    expect(maxReasonText({ min: 0 })).toBe('');
    expect(maxReasonText({ min: 0, max: 2, maxReason: 'PER_PERSON_LIMIT' })).toBe('每人限購 2');
    expect(maxReasonText({ min: 0, max: 3, maxReason: 'QUANTITY_EXCEEDED' })).toBe('只剩 3');
    expect(maxReasonText({ min: 0, max: 0, maxReason: 'QUANTITY_EXCEEDED' })).toBe('');
    expect(maxReasonText({ min: 0, max: 100_000, maxReason: 'LINE_LIMIT' })).toBe('最多 100,000');
  });

  it('lists the deadline, the rate, when it is paid and who runs it', () => {
    const g = create(GroupBuySchema, {
      creator: { displayName: '小安' },
      settings: {
        sourceCurrency: 'JPY',
        exchangeRate: '0.215',
        paymentTiming: PaymentTiming.AT_DELIVERY,
      },
    });
    expect(groupBuyFacts(g, NOW)).toEqual([
      { label: '截止', value: '沒有設定' },
      { label: '匯率', value: '¥1 = NT$0.215' },
      { label: '收款', value: '出貨時收' },
      { label: '主辦', value: '小安' },
    ]);
    const twd = create(GroupBuySchema, {
      effectiveStatus: LifecycleStatus.OPEN,
      settings: {
        sourceCurrency: 'TWD',
        exchangeRate: '1',
        deadline: timestampFromDate(new Date('2026-11-30T15:59:00Z')),
      },
    });
    expect(groupBuyFacts(twd, NOW)).toEqual([{ label: '截止', value: '今天 23:59' }]);
  });

  it('lists the chosen specs with their estimated amounts', () => {
    const p = product(['黑 S', '黑 M'], [280n, 300n]);
    const lines = summaryLines([p], new Map([['s1', 2]]));
    expect(lines).toEqual([{ specId: 's1', name: '長袖・黑 M', quantity: 2, amount: 600n }]);
  });
});

describe('the words beside the state tag', () => {
  it('says what the countdown runs to, and leaves the other headlines as they are', () => {
    const words = (deadline?: Date, status = LifecycleStatus.OPEN) =>
      stateWords(stripView(gb(deadline, status), NOW));
    expect(words(new Date(NOW.getTime() + 15.5 * 86_400_000))).toBe('還有 15 天截止');
    expect(words(new Date('2026-11-30T15:59:00Z'))).toBe('剩 11 小時 59 分截止');
    expect(words(undefined)).toBe('不限時間');
    expect(words(undefined, LifecycleStatus.CLOSED)).toBe('無法再下單');
    expect(words(undefined, LifecycleStatus.DRAFT)).toBe('還沒開放');
  });
});

describe('the state of the group buy', () => {
  it('counts days while open', () => {
    const v = stripView(gb(new Date(NOW.getTime() + 15.5 * 86_400_000)), NOW);
    expect(v).toEqual({
      state: 'open',
      label: '開放中',
      headline: '還有 15 天',
      deadline: '12/16（三）00:00',
    });
  });

  it('turns amber in the last 24 hours, with hours and minutes', () => {
    const v = stripView(gb(new Date('2026-11-30T15:59:00Z')), NOW);
    expect(v).toEqual({
      state: 'closing',
      label: '最後 24 小時',
      headline: '剩 11 小時 59 分',
      deadline: '今天 23:59',
    });
    const tomorrow = stripView(gb(new Date('2026-11-30T17:00:00Z')), NOW);
    expect(tomorrow.deadline).toBe('明天 01:00');
    expect(stripView(gb(new Date(NOW.getTime() + 30_000)), NOW).headline).toBe('不到 1 分鐘');
  });

  it('counts today and tomorrow in the device zone, and names its offset', () => {
    overrideDeviceTimeZone('Asia/Tokyo');
    // 15:59Z is 00:59 on 12/01 in Tokyo, while it is 13:00 on 11/30 there: tomorrow.
    const v = stripView(gb(new Date('2026-11-30T15:59:00Z')), NOW);
    expect(v.deadline).toBe('明天 00:59（GMT+9）');
    overrideDeviceTimeZone('America/New_York');
    // 10:59 on 11/30 in New York, now 23:00 on 11/29: tomorrow.
    expect(stripView(gb(new Date('2026-11-30T15:59:00Z')), NOW).deadline).toBe(
      '明天 10:59（GMT-5）',
    );
  });

  it('is grey once the deadline passed or the group buy closed', () => {
    expect(stripView(gb(new Date(NOW.getTime() - 1)), NOW).state).toBe('closed');
    const closed = stripView(gb(undefined, LifecycleStatus.CLOSED), NOW);
    expect(closed).toEqual({
      state: 'closed',
      label: '已截止',
      headline: '無法再下單',
      deadline: '沒有設定',
    });
  });

  it('names a draft and an archived group buy on the grey strip', () => {
    const draft = stripView(gb(undefined, LifecycleStatus.DRAFT), NOW);
    expect([draft.state, draft.label, draft.headline]).toEqual(['closed', '草稿', '還沒開放']);
    const archived = stripView(gb(undefined, LifecycleStatus.ARCHIVED), NOW);
    expect([archived.state, archived.label, archived.headline]).toEqual([
      'closed',
      '已封存',
      '無法再下單',
    ]);
  });

  it('has no countdown without a deadline', () => {
    expect(stripView(gb(undefined), NOW)).toEqual({
      state: 'open',
      label: '開放中',
      headline: '不限時間',
      deadline: '沒有設定',
    });
  });
});

describe('next step and outside links', () => {
  it('goes to the notice only while it is not agreed', () => {
    const withNotice = create(GroupBuySchema, { id: 'g1', settings: { noticeText: '請讀' } });
    expect(nextStepPath(withNotice, undefined)).toBe('/g/g1/notice');
    expect(nextStepLabel(withNotice, undefined)).toBe('下一步：注意事項');
    const agreed = create(OrderSchema, { noticeAgreedAt: timestampFromDate(NOW) });
    expect(nextStepPath(withNotice, agreed)).toBe('/g/g1/checkout');
    expect(nextStepLabel(withNotice, agreed)).toBe('下一步：取貨與聯絡');
    expect(nextStepPath(gb(undefined), undefined)).toBe('/g/g1/checkout');
  });

  it('opens only https links and names their domain', () => {
    expect(externalLink('https://www.muji.com/jp/x')).toEqual({
      href: 'https://www.muji.com/jp/x',
      domain: 'muji.com',
    });
    expect(externalLink('http://www.muji.com/jp/x')).toBeUndefined();
    expect(externalLink('javascript:alert(1)')).toBeUndefined();
    expect(externalLink('not a url')).toBeUndefined();
    expect(externalLink('')).toBeUndefined();
  });
});
