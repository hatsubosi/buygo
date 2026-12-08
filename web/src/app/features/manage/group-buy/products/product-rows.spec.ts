import { create } from '@bufbuild/protobuf';
import { describe, expect, it } from 'vitest';
import { ProductSchema } from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { formatPrice, formatTwd, hostOf, productRows } from './product-rows';

describe('product rows', () => {
  it('formats prices with symbols or the currency code', () => {
    expect(formatPrice('JPY', '1490')).toBe('¥1,490');
    expect(formatPrice('USD', '1234567.5')).toBe('US$1,234,567.5');
    expect(formatPrice('EUR', '12.30')).toBe('EUR 12.30');
    expect(formatPrice('JPY', '')).toBe('');
    expect(formatTwd(12800n)).toBe('NT$12,800');
    expect(hostOf('https://www.uniqlo.com/tw/x')).toBe('uniqlo.com');
    expect(hostOf('not a url')).toBe('not a url');
  });

  it('a product without variants is one line with its default spec limits', () => {
    const rows = productRows(
      [
        create(ProductSchema, {
          id: 'p1',
          name: '白色戀人 18 枚入',
          priceOriginal: '1490',
          priceFinal: 320n,
          sourceUrl: 'https://www.ishiya.co.jp/x',
          specs: [
            { id: 's', isDefault: true, maxQuantity: 30, orderedQuantity: 20, remaining: 10 },
          ],
        }),
      ],
      'JPY',
    );
    expect(rows).toEqual([
      expect.objectContaining({
        kind: 'product',
        name: '白色戀人 18 枚入',
        price: '¥1,490',
        priceFinal: 'NT$320',
        max: '30',
        limit: '不限',
        ordered: '20',
        source: { text: 'ishiya.co.jp', href: 'https://www.ishiya.co.jp/x' },
      }),
    ]);
  });

  it('a product with specs is a summary line then one line per spec', () => {
    const rows = productRows(
      [
        create(ProductSchema, {
          id: 'p2',
          name: 'HEATTECH',
          priceOriginal: '1290',
          priceFinal: 280n,
          specs: [
            { id: 'a', name: '黑 S', maxQuantity: 5, orderedQuantity: 3, remaining: 2 },
            { id: 'b', name: '黑 L', maxQuantity: 2, orderedQuantity: 2, remaining: 0 },
            { id: 'c', name: '灰 M', sourceUrl: 'https://uniqlo.com/g', orderedQuantity: 1 },
          ],
        }),
      ],
      'JPY',
    );
    expect(rows.map((r) => [r.kind, r.name, r.max, r.ordered, r.source.text])).toEqual([
      ['product', 'HEATTECH（3 種規格）', '', '6', ''],
      ['spec', '黑 S', '5', '3', '同商品'],
      ['spec', '黑 L', '2', '2（已售完）', '同商品'],
      ['spec', '灰 M', '不限', '1', 'uniqlo.com'],
    ]);
    expect(rows[2].soldOut).toBe(true);
    expect(new Set(rows.map((r) => r.key)).size).toBe(4);
    expect(rows.every((r) => r.productId === 'p2')).toBe(true);
  });
});
