import { create } from '@bufbuild/protobuf';
import { describe, expect, it } from 'vitest';
import {
  BundleOpening,
  ProductSchema,
  RoundingMethod,
  type Product,
  type ProductSpec,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import {
  addSpec,
  applySpecNames,
  clearSpecPrices,
  hasVariants,
  productFieldError,
  productForm,
  toProductInput,
} from './product-form';

function spec(extra: Partial<Omit<ProductSpec, '$typeName'>>) {
  return { id: '', name: '', isDefault: false, orderedQuantity: 0, ...extra };
}

/** A product without variants: one default spec, no name (A-1e). */
function plain(extra: Partial<Omit<Product, '$typeName'>> = {}): Product {
  return create(ProductSchema, {
    id: 'p1',
    name: '白色戀人',
    priceOriginal: '1490',
    specs: [spec({ id: 'sp-default', isDefault: true, maxQuantity: 3, orderedQuantity: 1 })],
    ...extra,
  });
}

function variants(): Product {
  return create(ProductSchema, {
    id: 'p2',
    name: 'HEATTECH',
    priceOriginal: '1290',
    specs: [
      spec({ id: 'sp-s', name: '黑 S', maxQuantity: 5, orderedQuantity: 3 }),
      spec({ id: 'sp-m', name: '黑 M' }),
    ],
  });
}

describe('productForm and toProductInput (A-1e)', () => {
  it('a new product without specs sends one spec with an empty name', () => {
    const form = productForm();
    form.patchValue({ name: ' 白色戀人 ', priceOriginal: '1490' });
    form.controls.defaultSpec.patchValue({ maxQuantity: 3 });
    expect(form.valid).toBe(true);
    expect(hasVariants(form)).toBe(false);
    const input = toProductInput(form);
    expect(input.name).toBe('白色戀人');
    expect(input.specs).toHaveLength(1);
    expect(input.specs[0]).toMatchObject({ id: '', name: '', maxQuantity: 3 });
    expect(input.specs[0].perPersonLimit).toBeUndefined();
    expect(input.rounding).toBeUndefined();
  });

  it('editing a product without variants sends the default spec ID back', () => {
    const form = productForm(plain());
    form.patchValue({ priceOriginal: '1590' });
    const input = toProductInput(form);
    expect(input.priceOriginal).toBe('1590');
    expect(input.specs).toEqual([
      expect.objectContaining({ id: 'sp-default', name: '', maxQuantity: 3 }),
    ]);
  });

  it('editing a product with variants sends every spec with its ID', () => {
    const form = productForm(variants());
    expect(hasVariants(form)).toBe(true);
    const input = toProductInput(form);
    expect(input.specs.map((s) => [s.id, s.name])).toEqual([
      ['sp-s', '黑 S'],
      ['sp-m', '黑 M'],
    ]);
  });

  it('加規格 on a product without variants: the first keeps the default ID, the rest have none', () => {
    const form = productForm(plain());
    addSpec(form);
    expect(form.controls.specs.length).toBe(2);
    form.controls.specs.at(0).controls.name.setValue('S');
    form.controls.specs.at(1).controls.name.setValue('M');
    const input = toProductInput(form);
    expect(input.specs.map((s) => [s.id, s.name, s.maxQuantity])).toEqual([
      ['sp-default', 'S', 3],
      ['', 'M', undefined],
    ]);
    // The ordered count moves along: the converted spec cannot be removed.
    expect(form.controls.specs.at(0).controls.ordered.value).toBe(1);
  });

  it('加規格 on a product with variants adds one new row', () => {
    const form = productForm(variants());
    addSpec(form, '黑 L');
    expect(toProductInput(form).specs.map((s) => [s.id, s.name])).toEqual([
      ['sp-s', '黑 S'],
      ['sp-m', '黑 M'],
      ['', '黑 L'],
    ]);
  });

  it('a template on a product without variants renames the default spec first', () => {
    const form = productForm(plain());
    applySpecNames(form, ['S', 'M', 'L']);
    expect(toProductInput(form).specs.map((s) => [s.id, s.name])).toEqual([
      ['sp-default', 'S'],
      ['', 'M'],
      ['', 'L'],
    ]);
  });

  it('a template skips names already there and fills blank rows first', () => {
    const form = productForm(variants());
    addSpec(form);
    applySpecNames(form, ['黑 M', '灰 M', '灰 L']);
    expect(toProductInput(form).specs.map((s) => s.name)).toEqual(['黑 S', '黑 M', '灰 M', '灰 L']);
  });

  it('removing every named spec falls back to the default spec', () => {
    const form = productForm(plain());
    addSpec(form);
    form.controls.specs.clear();
    expect(toProductInput(form).specs).toEqual([
      expect.objectContaining({ id: 'sp-default', name: '' }),
    ]);
  });

  it('rejects repeated names, compared trimmed', () => {
    const form = productForm(variants());
    addSpec(form, ' 黑 S ');
    expect(form.controls.specs.errors).toEqual({ duplicate: true });
    expect(form.valid).toBe(false);
  });

  it('a named spec needs a name; the default spec does not', () => {
    const form = productForm(plain());
    expect(form.valid).toBe(true);
    addSpec(form);
    expect(form.valid).toBe(false);
  });

  it('checks price, rate, links and counts', () => {
    const form = productForm(plain());
    const c = form.controls;
    c.priceOriginal.setValue('1,490');
    expect(c.priceOriginal.valid).toBe(true);
    c.priceOriginal.setValue('1,490.555');
    expect(productFieldError(c.priceOriginal, '原始價格')).toBe('請填數字，最多 2 位小數');
    c.priceOriginal.setValue('1490.55');
    expect(c.priceOriginal.valid).toBe(true);
    c.exchangeRate.setValue('0');
    expect(productFieldError(c.exchangeRate, '匯率')).toContain('大於 0');
    c.sourceUrl.setValue('ishiya.co.jp');
    expect(productFieldError(c.sourceUrl, '來源連結')).toBe('請填 https:// 開頭的網址');
    c.sourceUrl.setValue('http://ishiya.co.jp/x');
    expect(productFieldError(c.sourceUrl, '來源連結')).toBe('請填 https:// 開頭的網址');
    c.sourceUrl.setValue('https://ishiya.co.jp/x');
    expect(c.sourceUrl.valid).toBe(true);
    c.sourceUrl.setValue('');
    c.defaultSpec.controls.perPersonLimit.setValue(0);
    expect(productFieldError(c.defaultSpec.controls.perPersonLimit, '每人限購')).toBe(
      '請填 1 以上的整數，或留空',
    );
    c.defaultSpec.controls.maxQuantity.setValue(2.5);
    expect(c.defaultSpec.controls.maxQuantity.valid).toBe(false);
    c.name.setValue('  ');
    expect(productFieldError(c.name, '商品名稱')).toBe('請填寫商品名稱');
  });

  it('sends its own rounding only when one is chosen, and keeps an external image', () => {
    const form = productForm(
      plain({ imageKey: '', imageUrl: 'https://cdn.example.com/a.jpg', exchangeRate: '0.22' }),
    );
    form.patchValue({ roundingMethod: RoundingMethod.ROUND, roundingDigit: 1 });
    const input = toProductInput(form);
    expect(input.rounding).toMatchObject({ method: RoundingMethod.ROUND, digit: 1 });
    expect(input.exchangeRate).toBe('0.22');
    expect(input.externalImageUrl).toBe('https://cdn.example.com/a.jpg');
    expect(input.imageKey).toBe('');
  });

  it('an uploaded image is sent by key only', () => {
    const form = productForm(plain({ imageKey: 'k/abc.jpg', imageUrl: 'https://img/abc.jpg' }));
    const input = toProductInput(form);
    expect(input.imageKey).toBe('k/abc.jpg');
    expect(input.externalImageUrl).toBe('');
  });

  describe('typed price and rate are read like every amount field', () => {
    const typedForm = (price: string, rate: string) => {
      const form = productForm(plain());
      form.controls.priceOriginal.setValue(price);
      form.controls.exchangeRate.setValue(rate);
      return form;
    };

    it.each([
      ['1,490.50', '１２３４．５', '1490.50', '1234.5'],
      ['１４９０．５０', '０．２１５', '1490.50', '0.215'],
      [' 1234.50 ', ' 0.21 ', '1234.50', '0.21'],
      ['9,999,999,999.99', '999999.999999', '9999999999.99', '999999.999999'],
    ])('accepts %j / %j and sends %j / %j', (price, rate, sentPrice, sentRate) => {
      const form = typedForm(price, rate);
      expect(form.controls.priceOriginal.valid).toBe(true);
      expect(form.controls.exchangeRate.valid).toBe(true);
      const input = toProductInput(form);
      expect(input.priceOriginal).toBe(sentPrice);
      expect(input.exchangeRate).toBe(sentRate);
    });

    it('sends a per-spec price as parsed text too', () => {
      const form = productForm(variants());
      form.controls.perSpecPrice.setValue(true);
      form.controls.specs.at(0).controls.priceOriginal.setValue('１，５９０');
      expect(toProductInput(form).specs[0].priceOriginal).toBe('1590');
    });

    it.each(['abc', '1e3', '+5', '-5', '1.234', '12345678901', '１２３４５６７８９０１', '1,,5'])(
      'refuses the price %j',
      (price) => {
        expect(typedForm(price, '').controls.priceOriginal.errors).toEqual({ price: true });
      },
    );

    it.each([
      'abc',
      '1e3',
      '+5',
      '0',
      '0.000',
      '0,0',
      '１.1234567',
      '1234567',
      '1.1234567',
      '1,234.5',
      '0,215',
      '1,5',
      '１，５',
    ])('refuses the rate %j', (rate) => {
      expect(typedForm('1', rate).controls.exchangeRate.errors).toEqual({ rate: true });
    });
  });

  describe('spec prices (PR-13)', () => {
    it('starts on 所有規格同價 unless a spec has its own price, and loads it', () => {
      expect(productForm(variants()).controls.perSpecPrice.value).toBe(false);
      const p = variants();
      p.specs[1].priceOriginal = '1590';
      const form = productForm(p);
      expect(form.controls.perSpecPrice.value).toBe(true);
      expect(form.controls.specs.at(1).controls.priceOriginal.value).toBe('1590');
    });

    it('sends spec prices only with 各規格自訂價格; blank means the product price', () => {
      const form = productForm(variants());
      form.controls.specs.at(0).controls.priceOriginal.setValue(' 1590 ');
      expect(toProductInput(form).specs.map((s) => s.priceOriginal)).toEqual(['', '']);
      form.controls.perSpecPrice.setValue(true);
      expect(toProductInput(form).specs.map((s) => s.priceOriginal)).toEqual(['1590', '']);
    });

    it('the default spec never sends a price', () => {
      const form = productForm(plain());
      form.controls.perSpecPrice.setValue(true);
      form.controls.defaultSpec.controls.priceOriginal.setValue('9');
      expect(toProductInput(form).specs[0].priceOriginal).toBe('');
    });

    it('checks a spec price like any price, and 同價 clears them', () => {
      const form = productForm(variants());
      form.controls.perSpecPrice.setValue(true);
      const price = form.controls.specs.at(0).controls.priceOriginal;
      price.setValue('1,590.123');
      expect(price.errors).toEqual({ price: true });
      clearSpecPrices(form);
      expect(price.value).toBe('');
      expect(form.valid).toBe(true);
    });
  });
});

describe('a bundle product through the form (BD-01, BD-03)', () => {
  function bundle(opening = BundleOpening.MEMBERS): Product {
    return create(ProductSchema, {
      id: 'p3',
      name: '盒玩',
      priceOriginal: '2500',
      bundle: { opening, maxBundles: 4, priceTotal: 550n },
      specs: [
        spec({
          id: 'sp-a',
          name: 'A',
          priceOriginal: '1000',
          bundleQuantity: 2,
          perPersonLimit: 3,
        }),
        spec({ id: 'sp-b', name: 'B', priceOriginal: '500', bundleQuantity: 1 }),
      ],
    });
  }

  it('editing it sends back who may open, the maximum and every count', () => {
    for (const opening of [BundleOpening.MEMBERS, BundleOpening.MANAGERS]) {
      const form = productForm(bundle(opening));
      form.patchValue({ name: '新盒玩' });
      expect(form.valid).toBe(true);
      const input = toProductInput(form);
      expect(input.bundle).toMatchObject({ opening, maxBundles: 4 });
      expect(input.specs.map((s) => [s.id, s.priceOriginal, s.bundleQuantity])).toEqual([
        ['sp-a', '1000', 2],
        ['sp-b', '500', 1],
      ]);
      expect(input.specs[0].perPersonLimit).toBe(3);
      expect(input.specs[0].maxQuantity).toBeUndefined();
    }
  });

  it('an ordinary product sends neither', () => {
    for (const form of [productForm(), productForm(plain()), productForm(variants())]) {
      const input = toProductInput(form);
      expect(input.bundle).toBeUndefined();
      expect(input.specs.every((s) => s.bundleQuantity === undefined)).toBe(true);
    }
  });
});
