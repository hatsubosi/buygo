import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { Code, ConnectError } from '@connectrpc/connect';
import { of } from 'rxjs';
import { describe, expect, it, vi } from 'vitest';
import { LifecycleStatus } from '../../../../core/api/gen/buygo/v1/common_pb';
import {
  GroupBuySchema,
  GroupBuySettingsSchema,
  PricingMode,
  ProductInputSchema,
  ProductSchema,
  RoundingMethod,
  type GroupBuy,
  type Product,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { ImagePurpose } from '../../../../core/api/gen/buygo/v1/upload_pb';
import { Busy } from '../../../../core/layout/busy';
import { ManagerService } from '../../../../core/manager/manager.service';
import { GroupBuyService } from '../../../../core/groupbuy/groupbuy.service';
import { ImageUploadService } from '../../../../core/upload/image-upload.service';
import { ImageError } from '../../../../core/upload/shrink-image';
import { UiDialog } from '../../../../shared/ui/dialog/dialog.service';
import { UiToastService } from '../../../../shared/ui/toast/toast.service';
import type { ProductEditorData } from './product-editor';
import { pricingNote, ProductsPageComponent } from './products-page.component';

/** The value, or a failed test when it is missing. */
function must<T>(value: T | null | undefined): T {
  if (value === null || value === undefined) throw new Error('missing');
  return value;
}

function groupBuy(extra: Partial<Omit<GroupBuy, '$typeName'>> = {}): GroupBuy {
  return create(GroupBuySchema, {
    id: 'g1',
    canManage: true,
    status: LifecycleStatus.OPEN,
    effectiveStatus: LifecycleStatus.OPEN,
    settings: create(GroupBuySettingsSchema, {
      title: '冬季代購',
      sourceCurrency: 'JPY',
      exchangeRate: '0.215',
      pricingMode: PricingMode.PER_ITEM,
      rounding: { method: RoundingMethod.ROUND, digit: 1 },
    }),
    ...extra,
  });
}

const PRODUCTS: Product[] = [
  create(ProductSchema, {
    id: 'p1',
    name: '白色戀人',
    priceOriginal: '1490',
    priceFinal: 320n,
    specs: [{ id: 'sp-default', isDefault: true, maxQuantity: 30, orderedQuantity: 20 }],
  }),
  create(ProductSchema, {
    id: 'p2',
    name: 'HEATTECH',
    priceOriginal: '1290',
    priceFinal: 280n,
    specs: [
      { id: 'a', name: '黑 S', orderedQuantity: 1 },
      { id: 'b', name: '黑 M', orderedQuantity: 0 },
    ],
  }),
];

interface Options {
  gb?: GroupBuy;
  products?: Product[];
  getError?: unknown;
  result?: string;
}

async function setup(o: Options = {}) {
  const groupBuys = {
    getGroupBuy: o.getError
      ? vi.fn().mockRejectedValue(o.getError)
      : vi
          .fn()
          .mockResolvedValue({ groupBuy: o.gb ?? groupBuy(), products: o.products ?? PRODUCTS }),
    addProduct: vi.fn().mockResolvedValue(PRODUCTS[0]),
    updateProduct: vi.fn().mockResolvedValue(PRODUCTS[0]),
    deleteProduct: vi.fn().mockResolvedValue(undefined),
    listSpecTemplates: vi.fn().mockResolvedValue([]),
  };
  const uploads = { upload: vi.fn() };
  const opened: { options: { data: ProductEditorData; fullOnPhone?: boolean } }[] = [];
  const dialog = {
    open: vi.fn((_c: unknown, options: { data: ProductEditorData; fullOnPhone?: boolean }) => {
      opened.push({ options });
      return { closed: of(o.result) };
    }),
  };
  const toast = { show: vi.fn(), error: vi.fn() };
  const manager = { showGroupBuy: vi.fn(), reopenFrame: vi.fn() };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: GroupBuyService, useValue: groupBuys },
      { provide: ManagerService, useValue: manager },
      { provide: ImageUploadService, useValue: uploads },
      { provide: UiDialog, useValue: dialog },
      { provide: UiToastService, useValue: toast },
      {
        provide: ActivatedRoute,
        useValue: { snapshot: { paramMap: convertToParamMap({ id: 'g1' }) } },
      },
    ],
  });
  const fixture = TestBed.createComponent(ProductsPageComponent);
  const settle = async () => {
    fixture.detectChanges();
    await fixture.whenStable();
    await new Promise((r) => setTimeout(r));
    fixture.detectChanges();
  };
  await settle();
  const el = fixture.nativeElement as HTMLElement;
  const button = (text: string) =>
    Array.from(el.querySelectorAll('button')).find((b) => b.textContent?.trim() === text);
  const data = () => must(opened.at(-1)).options.data;
  return { fixture, el, groupBuys, manager, uploads, dialog, toast, opened, data, settle, button };
}

describe('ProductsPageComponent', () => {
  it('lists products and specs; a product without variants shows no spec line', async () => {
    const t = await setup();
    // The frame's head shows the group buy the page read.
    expect(t.manager.showGroupBuy.mock.calls[0][0].id).toBe('g1');
    expect(t.el.querySelector('h2')?.textContent?.trim()).toBe('商品');
    expect(t.el.querySelector('ui-page-header')?.textContent).toContain('2 項');
    // The name of a line is the button that opens it (the letter on a missing picture is not read).
    const names = Array.from(t.el.querySelectorAll('tbody th button')).map((b) =>
      b.textContent?.trim(),
    );
    expect(names).toEqual(['白色戀人', 'HEATTECH（2 種規格）', '黑 S', '黑 M']);
    expect(t.el.querySelectorAll('[data-testid="spec-row"]')).toHaveLength(2);
    expect(t.el.textContent).toContain('¥1,490');
    expect(t.el.textContent).toContain('台幣單價 = 原始價格 × 報價匯率 0.215，四捨五入到十位。');
    expect(t.el.querySelector('a[href="/me/tokens"]')).not.toBeNull();
    const docs = must(t.el.querySelector<HTMLAnchorElement>('a[href="/docs/api/README.md"]'));
    expect(docs.textContent?.trim()).toBe('看 API 文件');
  });

  it('keeps the products on screen while the list is read again after the editor closes, as a read-again', async () => {
    // On the class, so the first read is watched too.
    const reread = vi.spyOn(Busy.prototype, 'reread');
    const t = await setup({ result: 'saved' });
    // The first read had nothing on screen: it is not a read-again.
    expect(reread).not.toHaveBeenCalled();
    let answer!: (value: unknown) => void;
    t.groupBuys.getGroupBuy.mockReturnValue(new Promise((resolve) => (answer = resolve)));
    must(t.button('新增商品')).click();
    t.fixture.detectChanges();
    expect(reread).toHaveBeenCalledTimes(1);
    expect(t.el.querySelector('ui-skeleton')).toBeNull();
    expect(t.el.querySelector('[data-testid="spec-row"]')).not.toBeNull();
    expect(
      t.el.querySelector('[data-testid="products-table"]')?.closest('.ui-reread'),
    ).not.toBeNull();
    expect(t.el.querySelector('[data-testid="products-list"]')?.classList).toContain('ui-reread');
    answer({ groupBuy: groupBuy(), products: PRODUCTS });
    await t.settle();
    reread.mockRestore();
  });

  it('a click anywhere on a line opens the editor, once', async () => {
    const t = await setup();
    const row = must(t.el.querySelector<HTMLElement>('[data-testid="spec-row"]'));
    must(row.querySelector<HTMLElement>('td')).click();
    expect(t.opened).toHaveLength(1);
    expect(t.data().product?.id).toBe('p2');
    expect(t.data().focusSpecId).toBe('a');
  });

  it('below the table width lists each product as a block with its specs under it', async () => {
    const t = await setup();
    const list = must(t.el.querySelector<HTMLElement>('[data-testid="products-list"]'));
    const lines = Array.from(list.querySelectorAll('button')).map((b) =>
      b.textContent?.replace(/\s+/g, ' ').trim(),
    );
    expect(lines).toHaveLength(4);
    expect(lines[0]).toContain('編輯：');
    expect(lines[0]).toContain('白色戀人');
    expect(lines[0]).toContain('已訂');
    expect(lines[0]).toContain('¥1,490');
    expect(lines[2]).toMatch(/^編輯：黑 S 已訂 \d+，/);
    list.querySelectorAll('button')[3].click();
    expect(t.data().product?.id).toBe('p2');
    expect(t.data().focusSpecId).toBe('b');
  });

  it('shows the empty state', async () => {
    const t = await setup({ products: [] });
    expect(t.el.textContent).toContain('還沒有商品');
  });

  it('shows not found for a group buy you cannot manage or that does not exist', async () => {
    const t = await setup({ gb: groupBuy({ canManage: false }) });
    expect(t.el.textContent).toContain('找不到這個團購');
    TestBed.resetTestingModule();
    const t2 = await setup({ getError: new ConnectError('gone', Code.NotFound) });
    expect(t2.el.textContent).toContain('找不到這個團購');
  });

  it('shows a load error with the reason and retries', async () => {
    const t = await setup({ getError: new ConnectError('資料庫維護中', Code.Internal) });
    expect(t.el.textContent).toContain('讀取失敗');
    expect(t.el.textContent).toContain('資料庫維護中');
    t.groupBuys.getGroupBuy.mockResolvedValue({ groupBuy: groupBuy(), products: PRODUCTS });
    must(t.button('再試一次')).click();
    await t.settle();
    expect(t.el.querySelector('ui-page-header')?.textContent).toContain('2 項');
  });

  it('新增商品 opens the editor full screen on phones, then adds to this group buy', async () => {
    const t = await setup({ result: 'saved' });
    must(t.button('新增商品')).click();
    await t.settle();
    expect(t.opened[0].options.fullOnPhone).toBe(true);
    expect(t.data().product).toBeUndefined();
    expect(t.data().currency).toBe('JPY');
    expect(t.data().wholeOrder).toBe(false);
    const input = create(ProductInputSchema, { name: 'x' });
    await t.data().save(input);
    expect(t.groupBuys.addProduct).toHaveBeenCalledWith('g1', input);
    expect(t.toast.show).toHaveBeenCalledWith('已儲存');
    expect(t.groupBuys.getGroupBuy).toHaveBeenCalledTimes(2);
  });

  it('用規格模板新增 opens a new product on the template list', async () => {
    const t = await setup();
    must(t.button('用規格模板新增')).click();
    expect(t.data().startWithTemplate).toBe(true);
  });

  it('編輯 on a product line passes no spec to focus', async () => {
    const t = await setup();
    must(t.el.querySelector<HTMLButtonElement>('[aria-label^="編輯：HEATTECH"]')).click();
    expect(t.data().product?.id).toBe('p2');
    expect(t.data().focusSpecId).toBeUndefined();
  });

  it('編輯 on a spec line edits its product; delete goes to DeleteProduct', async () => {
    const t = await setup({ result: 'deleted' });
    must(t.el.querySelector<HTMLButtonElement>('[aria-label="編輯：黑 M"]')).click();
    expect(t.data().product?.id).toBe('p2');
    expect(t.data().focusSpecId).toBe('b');
    const input = create(ProductInputSchema, { name: 'x' });
    await t.data().save(input);
    expect(t.groupBuys.updateProduct).toHaveBeenCalledWith('p2', input);
    await t.data().remove();
    expect(t.groupBuys.deleteProduct).toHaveBeenCalledWith('p2');
    expect(t.toast.show).toHaveBeenCalledWith('已刪除');
  });

  it("turns failures into the server's sentence or a generic one", async () => {
    const t = await setup();
    must(t.button('新增商品')).click();
    t.groupBuys.addProduct.mockRejectedValue(
      new ConnectError('數量上限不能少於已訂的 5', Code.FailedPrecondition),
    );
    await expect(t.data().save(create(ProductInputSchema))).rejects.toThrow(
      '數量上限不能少於已訂的 5',
    );
    t.groupBuys.addProduct.mockRejectedValue(new ConnectError('boom', Code.Internal));
    await expect(t.data().save(create(ProductInputSchema))).rejects.toThrow('操作失敗，請再試一次');
    t.uploads.upload.mockRejectedValue(new ImageError('圖片太大'));
    await expect(t.data().upload(new File([], 'a'), ImagePurpose.SPEC)).rejects.toThrow('圖片太大');
  });

  it('an archived group buy is read-only', async () => {
    const t = await setup({
      gb: groupBuy({ effectiveStatus: LifecycleStatus.ARCHIVED, status: LifecycleStatus.ARCHIVED }),
    });
    expect(t.el.textContent).toContain('團購已封存，商品不能再修改。');
    expect(t.button('新增商品')).toBeUndefined();
    expect(t.el.querySelector('[aria-label^="編輯"]')).toBeNull();
    // Nothing opens from a line either, in the table or in the narrow list.
    expect(t.el.querySelector('tbody button, [data-testid="products-list"] button')).toBeNull();
    must(t.el.querySelector<HTMLElement>('tbody td')).click();
    expect(t.opened).toHaveLength(0);
    expect(t.el.querySelector('a[href="/me/tokens"]')).toBeNull();
  });

  it('whole-order pricing explains the note and tells the editor', async () => {
    const gb = groupBuy();
    if (gb.settings) gb.settings.pricingMode = PricingMode.WHOLE_ORDER;
    expect(pricingNote(gb)).toContain('整單計價');
    const vipGb = create(GroupBuySchema, { ...gb, vipExchangeRate: '0.2' });
    expect(pricingNote(vipGb)).toContain('VIP 的訂單用 VIP 匯率 0.2');
    expect(pricingNote(gb)).not.toContain('VIP');
    const t = await setup({ gb });
    must(t.button('新增商品')).click();
    expect(t.data().wholeOrder).toBe(true);
  });
});
