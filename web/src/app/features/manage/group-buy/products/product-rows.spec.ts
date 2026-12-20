import { create } from '@bufbuild/protobuf';
import { describe, expect, it } from 'vitest';
import { ProductSchema } from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { hostOf, productRows } from './product-rows';

describe('product rows', () => {
  it('shows the site of a link', () => {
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
        limits: '上限 30',
        image: '',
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
            {
              id: 'a',
              name: '黑 S',
              maxQuantity: 5,
              orderedQuantity: 3,
              remaining: 2,
              priceFinal: 280n,
            },
            {
              id: 'b',
              name: '黑 L',
              maxQuantity: 2,
              orderedQuantity: 2,
              remaining: 0,
              priceFinal: 280n,
            },
            {
              id: 'c',
              name: '灰 M',
              sourceUrl: 'https://uniqlo.com/g',
              orderedQuantity: 1,
              priceFinal: 280n,
            },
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
    expect(rows.map((r) => r.specId)).toEqual([undefined, 'a', 'b', 'c']);
    // In words, for the narrow list; the product line leaves them to its specs.
    expect(rows[0].limits).toBe('');
    expect(rows[2].limits).toBe('上限 2');
    expect(rows[3].limits).toBe('不限量');
    expect(rows.map((r) => [r.price, r.priceFinal])).toEqual([
      ['¥1,290', 'NT$280'],
      ['', ''],
      ['', ''],
      ['', ''],
    ]);
    expect(rows[2].soldOut).toBe(true);
    expect(new Set(rows.map((r) => r.key)).size).toBe(4);
    expect(rows.every((r) => r.productId === 'p2')).toBe(true);
  });

  it('specs with their own prices: the product line shows the lowest with 起', () => {
    const rows = productRows(
      [
        create(ProductSchema, {
          id: 'p3',
          name: '化妝水',
          priceOriginal: '1000',
          priceFinal: 220n,
          specs: [
            { id: 'a', name: '300ml', priceOriginal: '2000', priceFinal: 430n },
            { id: 'b', name: '150ml', priceFinal: 220n },
            { id: 'c', name: '50ml', priceOriginal: '600', priceFinal: 130n },
          ],
        }),
      ],
      'JPY',
    );
    expect(rows.map((r) => [r.name, r.price, r.priceFinal])).toEqual([
      ['化妝水（3 種規格）', '¥600 起', 'NT$130 起'],
      ['300ml', '¥2,000', 'NT$430'],
      ['150ml', '¥1,000', 'NT$220'],
      ['50ml', '¥600', 'NT$130'],
    ]);
  });
});
