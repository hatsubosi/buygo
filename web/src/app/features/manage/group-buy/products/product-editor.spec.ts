import { DIALOG_DATA } from '@angular/cdk/dialog';
import { TestBed } from '@angular/core/testing';
import { create } from '@bufbuild/protobuf';
import { describe, expect, it, onTestFinished, vi } from 'vitest';
import {
  ProductSchema,
  SpecTemplateSchema,
  type Product,
  type ProductInput,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { ImagePurpose } from '../../../../core/api/gen/buygo/v1/upload_pb';
import { UiDialogRef } from '../../../../shared/ui/dialog/dialog.service';
import { coverColour } from '../../../../shared/utils/cover-colour';
import { ProductEditorComponent, type ProductEditorData } from './product-editor';

/** The value, or a failed test when it is missing. */
function must<T>(value: T | null | undefined): T {
  if (value === null || value === undefined) throw new Error('missing');
  return value;
}

function plain(): Product {
  return create(ProductSchema, {
    id: 'p1',
    name: '白色戀人',
    priceOriginal: '1490',
    specs: [{ id: 'sp-default', isDefault: true, maxQuantity: 3 }],
  });
}

function withSpecs(): Product {
  return create(ProductSchema, {
    id: 'p2',
    name: 'HEATTECH',
    priceOriginal: '1290',
    specs: [
      { id: 'sp-s', name: '黑 S', orderedQuantity: 2 },
      { id: 'sp-m', name: '黑 M', orderedQuantity: 0 },
    ],
  });
}

interface Options {
  product?: Product;
  wholeOrder?: boolean;
  startWithTemplate?: boolean;
  focusSpecId?: string;
  save?: (input: ProductInput) => Promise<void>;
}

async function setup(o: Options = {}) {
  const ref = new UiDialogRef<string>(false);
  const close = vi.spyOn(ref, 'close').mockImplementation(() => undefined);
  const data: ProductEditorData = {
    product: o.product,
    currency: 'JPY',
    wholeOrder: o.wholeOrder ?? false,
    startWithTemplate: o.startWithTemplate,
    focusSpecId: o.focusSpecId,
    save: vi.fn(o.save ?? (async () => undefined)),
    remove: vi.fn(async () => undefined),
    loadTemplates: vi.fn(async () => [
      create(SpecTemplateSchema, { id: 't1', name: '衣服尺寸', specNames: ['S', 'M', 'L'] }),
    ]),
    upload: vi.fn(async () => ({ key: 'k/new.jpg', publicUrl: 'https://img/new.jpg' })),
  };
  TestBed.configureTestingModule({
    providers: [
      { provide: DIALOG_DATA, useValue: data },
      { provide: UiDialogRef, useValue: ref },
    ],
  });
  const fixture = TestBed.createComponent(ProductEditorComponent);
  const el = fixture.nativeElement as HTMLElement;
  const settle = async () => {
    fixture.detectChanges();
    await fixture.whenStable();
    await new Promise((r) => setTimeout(r));
    fixture.detectChanges();
  };
  await settle();
  const button = (text: string) =>
    must(Array.from(el.querySelectorAll('button')).find((b) => b.textContent?.trim() === text));
  const fields = (label: string) =>
    Array.from(el.querySelectorAll<HTMLInputElement>('input, textarea')).filter(
      (i) =>
        i
          .closest('label')
          ?.querySelector('.ui-field__name')
          ?.textContent?.replace(/（選填）$/, '')
          .replace(/，選填）$/, '）')
          .trim() === label,
    );
  const input = (label: string, index = 0) => must(fields(label)[index]);
  const type = (i: HTMLInputElement, value: string) => {
    i.value = value;
    i.dispatchEvent(new Event('input'));
    i.dispatchEvent(new Event('blur'));
  };
  const click = async (text: string) => {
    button(text).click();
    await settle();
  };
  /** Presses 「加上⋯」 for the optional field of that name (the first one inside `within`). */
  const add = async (name: string, within = 'form') => {
    must(
      Array.from(el.querySelectorAll<HTMLButtonElement>(`${within} button[uiAdd]`)).find(
        (b) => b.textContent?.replace(/\s+/g, '') === `+加上${name}`,
      ),
    ).click();
    await settle();
  };
  const sent = () => (data.save as ReturnType<typeof vi.fn>).mock.calls[0][0] as ProductInput;
  return { el, data, close, settle, button, fields, input, type, click, add, sent };
}

describe('ProductEditorComponent', () => {
  it('draws a missing product picture in the colour of the product, neutral before it is saved', async () => {
    const empty = (el: HTMLElement) =>
      must(el.querySelector<HTMLElement>('ui-image-pick [aria-hidden="true"]'));
    const saved = await setup({ product: plain() });
    const thumb = empty(saved.el);
    expect(thumb.textContent?.trim()).toBe('商品圖');
    expect(thumb.style.background).toBe(coverColour('p1'));
    expect(thumb.style.background).toMatch(/^var\(--cover-solid-[1-6]\)$/);
    TestBed.resetTestingModule();
    const fresh = await setup();
    expect(empty(fresh.el).style.background).toBe('var(--surface-sunken)');
  });

  it('keeps the fields most products leave empty behind 加上, and puts the cursor in the one asked for', async () => {
    const t = await setup();
    expect(t.fields('來源連結')).toHaveLength(0);
    expect(t.fields('匯率')).toHaveLength(0);
    await t.add('來源連結');
    expect(document.activeElement).toBe(t.input('來源連結'));
    expect(t.el.textContent).not.toContain('加上來源連結');
    await t.add('這項商品自己的匯率與進位');
    expect(document.activeElement).toBe(t.input('匯率'));
    // One that is filled in is there from the start.
    TestBed.resetTestingModule();
    const product = plain();
    product.sourceUrl = 'https://shop.example/hk';
    const filled = await setup({ product });
    expect(filled.fields('來源連結').map((i) => i.value)).toEqual(['https://shop.example/hk']);
  });

  it('a product somebody ordered cannot be deleted, and says why', async () => {
    const t = await setup({ product: withSpecs() });
    const remove = t.button('刪除這項商品');
    expect(remove.disabled).toBe(true);
    expect(t.el.querySelector(`#${remove.getAttribute('aria-describedby')}`)?.textContent).toBe(
      '已訂 2，不能刪除',
    );
  });

  it('a new product shows no spec list, only 數量上限 and 每人限購, and sends one unnamed spec', async () => {
    const t = await setup();
    expect(t.el.querySelector('h3')?.textContent).toBe('新增商品');
    expect(t.fields('規格名稱')).toHaveLength(0);
    expect(t.el.querySelector('[data-testid="default-spec"]')).not.toBeNull();
    t.type(t.input('商品名稱'), '白色戀人');
    t.type(t.input('原始價格（JPY）'), '1490');
    t.type(t.input('數量上限'), '3');
    await t.click('新增');
    expect(t.sent().specs).toEqual([expect.objectContaining({ id: '', name: '', maxQuantity: 3 })]);
    expect(t.close).toHaveBeenCalledWith('saved');
  });

  it('an invalid form says so, keeps the dialog open and sends nothing', async () => {
    const t = await setup();
    await t.click('新增');
    expect(t.el.textContent).toContain('有欄位需要修改');
    expect(t.el.textContent).toContain('請填寫商品名稱');
    expect(t.data.save).not.toHaveBeenCalled();
    expect(t.close).not.toHaveBeenCalled();
  });

  it('refuses an http source link on the product and sends an https one', async () => {
    const t = await setup();
    t.type(t.input('商品名稱'), '白色戀人');
    t.type(t.input('原始價格（JPY）'), '1490');
    await t.add('來源連結');
    t.type(t.input('來源連結'), 'http://shop.example/a');
    await t.click('新增');
    expect(t.el.textContent).toContain('請填 https:// 開頭的網址');
    expect(t.data.save).not.toHaveBeenCalled();
    t.type(t.input('來源連結'), 'https://shop.example/a');
    await t.click('新增');
    expect(t.sent().sourceUrl).toBe('https://shop.example/a');
  });

  it('refuses an http source link on a spec', async () => {
    const s = await setup({ product: withSpecs() });
    await s.add('來源連結', '[data-testid="spec-row"]');
    const links = s.fields('來源連結');
    s.type(links[links.length - 1], 'http://shop.example/m');
    await s.click('儲存');
    expect(s.el.textContent).toContain('請填 https:// 開頭的網址');
    expect(s.data.save).not.toHaveBeenCalled();
  });

  it('editing a product without variants keeps the default spec ID', async () => {
    const t = await setup({ product: plain() });
    expect(t.el.querySelector('h3')?.textContent).toBe('編輯商品');
    t.type(t.input('原始價格（JPY）'), '1590');
    await t.click('儲存');
    expect(t.sent().priceOriginal).toBe('1590');
    expect(t.sent().specs).toEqual([expect.objectContaining({ id: 'sp-default', name: '' })]);
  });

  it('新增規格 turns it into two named specs; the first keeps the default ID', async () => {
    const t = await setup({ product: plain() });
    await t.click('新增規格');
    expect(t.fields('規格名稱')).toHaveLength(2);
    expect(t.el.querySelector('[data-testid="default-spec"]')).toBeNull();
    t.type(t.input('規格名稱', 0), 'S');
    t.type(t.input('規格名稱', 1), 'M');
    await t.click('儲存');
    expect(t.sent().specs.map((s) => [s.id, s.name])).toEqual([
      ['sp-default', 'S'],
      ['', 'M'],
    ]);
  });

  it('focusSpecId scrolls to that spec and selects its name', async () => {
    const scroll = vi.fn();
    const original = Element.prototype.scrollIntoView;
    onTestFinished(() => {
      Element.prototype.scrollIntoView = original;
    });
    Element.prototype.scrollIntoView = scroll;
    const t = await setup({ product: withSpecs(), focusSpecId: 'sp-m' });
    const name = t.input('規格名稱', 1);
    expect(document.activeElement).toBe(name);
    expect([name.selectionStart, name.selectionEnd]).toEqual([0, name.value.length]);
    expect(name.value).toBe('黑 M');
    expect(scroll).toHaveBeenCalled();
  });

  it('without a known focusSpecId no spec name is focused', async () => {
    const t = await setup({ product: withSpecs() });
    expect(document.activeElement).not.toBe(t.input('規格名稱', 1));
  });

  it('an unknown focusSpecId focuses nothing', async () => {
    const t = await setup({ product: withSpecs(), focusSpecId: 'nope' });
    expect(t.el.contains(document.activeElement)).toBe(false);
  });

  it('a spec somebody ordered cannot be removed; one nobody ordered can', async () => {
    const t = await setup({ product: withSpecs() });
    expect(t.el.textContent).toContain('已訂 2，不能移除');
    expect(t.el.querySelector('[aria-label="移除規格：黑 S"]')).toBeNull();
    must(t.el.querySelector<HTMLButtonElement>('[aria-label="移除規格：黑 M"]')).click();
    await t.settle();
    expect(t.fields('規格名稱')).toHaveLength(1);
    await t.click('儲存');
    expect(t.sent().specs.map((s) => s.id)).toEqual(['sp-s']);
  });

  it('shows repeated spec names as an error', async () => {
    const t = await setup({ product: withSpecs() });
    t.type(t.input('規格名稱', 1), '黑 S');
    await t.settle();
    expect(t.el.textContent).toContain('規格名稱不能重複');
  });

  it('套用規格模板 changes the dialog content, then fills the names in', async () => {
    const t = await setup({ product: plain() });
    await t.click('套用規格模板');
    expect(t.el.querySelector('h3')?.textContent).toBe('套用規格模板');
    expect(t.button('套用').disabled).toBe(true);
    must(t.el.querySelector<HTMLInputElement>('input[type="radio"]')).click();
    await t.settle();
    await t.click('套用');
    expect(t.fields('規格名稱').map((i) => i.value)).toEqual(['S', 'M', 'L']);
    await t.click('儲存');
    expect(t.sent().specs.map((s) => s.id)).toEqual(['sp-default', '', '']);
  });

  it('can open on the template list', async () => {
    const t = await setup({ startWithTemplate: true });
    expect(t.el.querySelector('h3')?.textContent).toBe('套用規格模板');
    expect(t.el.textContent).toContain('衣服尺寸');
  });

  it('刪除 asks inside the same dialog, then removes', async () => {
    const t = await setup({ product: plain() });
    await t.click('刪除這項商品');
    expect(t.el.querySelector('h3')?.textContent).toBe('刪除這項商品？');
    await t.click('刪除');
    expect(t.data.remove).toHaveBeenCalled();
    expect(t.close).toHaveBeenCalledWith('deleted');
  });

  it('a failed save shows the reason and keeps the input', async () => {
    const t = await setup({
      product: plain(),
      save: async () => {
        throw new Error('數量上限不能少於已訂的 5');
      },
    });
    await t.click('儲存');
    expect(t.el.textContent).toContain('數量上限不能少於已訂的 5');
    expect(t.close).not.toHaveBeenCalled();
    expect(t.input('商品名稱').value).toBe('白色戀人');
  });

  it('uploads a product image and sends it by key', async () => {
    const t = await setup({ product: plain() });
    const file = must(t.el.querySelector<HTMLInputElement>('input[type="file"]'));
    Object.defineProperty(file, 'files', { value: [new File(['x'], 'a.jpg')] });
    file.dispatchEvent(new Event('change'));
    await t.settle();
    expect(t.data.upload).toHaveBeenCalledWith(expect.any(File), ImagePurpose.PRODUCT);
    expect(t.el.querySelector<HTMLImageElement>('ui-image-pick img')?.src).toBe(
      'https://img/new.jpg',
    );
    await t.click('儲存');
    expect(t.sent().imageKey).toBe('k/new.jpg');
  });

  it('whole-order pricing hides the product rate and rounding (PR-11)', async () => {
    const t = await setup({ wholeOrder: true });
    expect(t.el.textContent).not.toContain('這項商品自己的匯率與進位');
    const other = await (async () => {
      TestBed.resetTestingModule();
      return setup();
    })();
    expect(other.el.textContent?.replace(/\s+/g, '')).toContain('加上這項商品自己的匯率與進位');
  });

  it('各規格自訂價格 shows a price per spec and sends it; 所有規格同價 hides and clears them', async () => {
    const t = await setup({ product: withSpecs() });
    expect(t.fields('價格（JPY）')).toHaveLength(0);
    const radio = (text: string) =>
      must(
        Array.from(
          t.el.querySelectorAll<HTMLButtonElement>('[aria-label="規格的價格"] button'),
        ).find((c) => c.textContent?.trim() === text),
      );
    radio('各規格自訂價格').click();
    await t.settle();
    expect(t.fields('價格（JPY）')).toHaveLength(2);
    expect(t.input('價格（JPY）', 0).placeholder).toBe('1290');
    t.type(t.input('價格（JPY）', 1), '1590');
    await t.click('儲存');
    expect(t.sent().specs.map((s) => [s.id, s.priceOriginal])).toEqual([
      ['sp-s', ''],
      ['sp-m', '1590'],
    ]);

    radio('所有規格同價').click();
    await t.settle();
    expect(t.fields('價格（JPY）')).toHaveLength(0);
  });
});
