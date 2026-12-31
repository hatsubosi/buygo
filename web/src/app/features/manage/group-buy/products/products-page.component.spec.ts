import { signal } from '@angular/core';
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
  OrderItemStatus,
  OrderSchema,
  PricingMode,
  ProductInputSchema,
  ProductSchema,
  ProductSpecSchema,
  ProxyFeeKind,
  RoundingMethod,
  type GroupBuy,
  type Order,
  type Product,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { ImagePurpose } from '../../../../core/api/gen/buygo/v1/upload_pb';
import { Busy } from '../../../../core/layout/busy';
import { ManagerService } from '../../../../core/manager/manager.service';
import { GroupBuyService } from '../../../../core/groupbuy/groupbuy.service';
import { ImageUploadService } from '../../../../core/upload/image-upload.service';
import { ImageError } from '../../../../core/upload/shrink-image';
import { UiConfirmDialog, type UiConfirmData } from '../../../../shared/ui/dialog/confirm-dialog';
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
  /** What members proposed and is not listed yet. */
  proposed?: Product[];
  /** Spec summary rows: a spec with no quantities has no order line. */
  summary?: { specId: string; quantities: unknown[] }[];
  orders?: Order[];
  /** Proposals waiting for review, as the frame read it. */
  waiting?: number;
  /** What the confirm dialog answers. */
  confirmed?: boolean;
}

async function setup(o: Options = {}) {
  const groupBuys = {
    getGroupBuy: o.getError
      ? vi.fn().mockRejectedValue(o.getError)
      : vi.fn().mockResolvedValue({
          groupBuy: o.gb ?? groupBuy(),
          products: o.products ?? PRODUCTS,
          proposedProducts: o.proposed ?? [],
        }),
    convertProposedProduct: vi.fn().mockResolvedValue(undefined),
    listVips: vi.fn().mockResolvedValue([]),
    addProduct: vi.fn().mockResolvedValue(PRODUCTS[0]),
    updateProduct: vi.fn().mockResolvedValue(PRODUCTS[0]),
    deleteProduct: vi.fn().mockResolvedValue(undefined),
    listSpecTemplates: vi.fn().mockResolvedValue([]),
  };
  const uploads = { upload: vi.fn() };
  const opened: { options: { data: ProductEditorData; fullOnPhone?: boolean } }[] = [];
  const confirms: UiConfirmData[] = [];
  const dialog = {
    open: vi.fn((c: unknown, options: { data: ProductEditorData; fullOnPhone?: boolean }) => {
      if (c === UiConfirmDialog) {
        confirms.push(options.data as unknown as UiConfirmData);
        return { closed: of(o.confirmed ?? false) };
      }
      opened.push({ options });
      return { closed: of(o.result) };
    }),
  };
  const toast = { show: vi.fn(), error: vi.fn() };
  const manager = {
    showGroupBuy: vi.fn(),
    reopenFrame: vi.fn(),
    pendingProposalCount: signal<number | null>(o.waiting ?? 0),
    getSpecSummary: vi.fn().mockResolvedValue({ rows: o.summary ?? [] }),
    listGroupBuyOrders: vi
      .fn()
      .mockResolvedValue({ orders: o.orders ?? [], pageInfo: { total: o.orders?.length ?? 0 } }),
  };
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
  return {
    confirms,
    fixture,
    el,
    groupBuys,
    manager,
    uploads,
    dialog,
    toast,
    opened,
    data,
    settle,
    button,
  };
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
    // The text for the organizer's agent is on the page, with this group buy filled in.
    const block = must(t.el.querySelector<HTMLElement>('[data-testid="agent-prompt"]'));
    // It scrolls, so the keyboard has to reach it.
    expect(block.tabIndex).toBe(0);
    expect(block.getAttribute('aria-label')).toBe('貼給 AI agent 的說明');
    const prompt = block.textContent ?? '';
    expect(prompt).toContain(`說明文件：${location.origin}/docs/api/README.md`);
    expect(prompt).toContain('ID 是 g1，原始價格的幣別是 JPY。');
  });

  it('複製說明 copies the text shown for the agent', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
    try {
      const t = await setup();
      must(t.button('複製說明')).click();
      await t.settle();
      const shown = must(t.el.querySelector('[data-testid="agent-prompt"]')).textContent;
      expect(shown).toContain('ID 是 g1');
      expect(writeText).toHaveBeenCalledWith(shown);
      expect(t.toast.show).toHaveBeenCalledWith('已複製');
    } finally {
      Reflect.deleteProperty(navigator, 'clipboard');
    }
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
    // The text for an agent is about adding products, so it is not shown either.
    expect(t.el.querySelector('[data-testid="agent-prompt"]')).toBeNull();
    expect(t.button('複製說明')).toBeUndefined();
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

/** ¥12,650 at 0.215, rounded up: NT$2,720, with 3% of fee 82 a piece. */
const OWN = create(ProductSchema, {
  id: 'px',
  name: '限定玩偶',
  priceOriginal: '12650',
  priceFinal: 2720n,
  memberProposed: true,
  proposer: { id: 'u-wang', displayName: '王小明' },
  specs: [{ id: 'sx', isDefault: true, orderedQuantity: 2 }],
});

function proxyGroupBuy(mode = PricingMode.PER_ITEM) {
  return groupBuy({
    settings: create(GroupBuySettingsSchema, {
      sourceCurrency: 'JPY',
      exchangeRate: '0.215',
      pricingMode: mode,
      rounding: { method: RoundingMethod.CEIL, digit: 0 },
      proxy: { proposalsOpen: true, feeKind: ProxyFeeKind.PERCENT, feePercent: '3' },
    }),
  });
}

const theirs = (o: { wholeOrder?: boolean } = {}) =>
  create(OrderSchema, {
    id: 'o1',
    user: { id: 'u-wang' },
    // Design example 2: 3000 listed and 2 × 12650 proposed; the fee is 164.
    proxyFee: 164n,
    items: [
      { specId: 'sp-default', quantity: 1, status: OrderItemStatus.UNORDERED },
      {
        specId: 'sx',
        quantity: 2,
        status: OrderItemStatus.UNORDERED,
        memberProposed: true,
        unitProxyFee: o.wholeOrder ? undefined : 82n,
      },
    ],
  });

describe('ProductsPageComponent with a bundle product', () => {
  const box = create(ProductSchema, {
    id: 'box',
    name: '公仔盒',
    priceOriginal: '12000',
    priceFinal: 2640n,
    bundle: { priceTotal: 2640n },
    specs: ['A 款', 'B 款'].map((name, i) => ({
      id: `b${i}`,
      name,
      priceOriginal: '1000',
      priceFinal: 220n,
      bundleQuantity: 6,
      perPersonLimit: i === 0 ? undefined : 2,
    })),
  });
  const cells = (tr: Element | null | undefined) =>
    [...(tr?.children ?? [])].map((c) => c.textContent?.replace(/\s+/g, ' ').trim());

  it('shows the price of one bundle, and each sub-item its own with no cap', async () => {
    const t = await setup({ products: [box] });
    const table = '[data-testid="products-table"] ';
    const product = t.el.querySelector(`${table}[data-testid="product-row"]`);
    expect(cells(product)[0]).toContain('公仔盒（2 款子項目） 套組');
    expect(cells(product).slice(1, 3)).toEqual(['¥12,000', '一套 NT$2,640']);
    expect(product?.querySelector('ui-tag')?.textContent?.trim()).toBe('套組');
    const pieces = [...t.el.querySelectorAll(`${table}[data-testid="spec-row"]`)].map(cells);
    expect(pieces).toEqual([
      ['A 款', '¥1,000', 'NT$220', '0', '', '不限'],
      ['B 款', '¥1,000', 'NT$220', '0', '', '2'],
    ]);
    const phone = [...t.el.querySelectorAll('[data-testid="products-list"] .s .limits')];
    expect(phone.map((s) => s.textContent?.trim())).toEqual(['已訂 0', '已訂 0，每人限購 2']);
  });
});

describe('ProductsPageComponent with proposed products', () => {
  const review = (el: HTMLElement) => el.querySelector('a.review');
  const act = (el: HTMLElement, label: string) =>
    el.querySelector<HTMLButtonElement>(`[aria-label="${label}"]`);

  it('leads to the review page with the number waiting', async () => {
    const t = await setup({ gb: proxyGroupBuy(), waiting: 3 });
    expect(review(t.el)?.textContent?.trim()).toBe('成員提出的商品：3 筆待審核');
    expect(review(t.el)?.getAttribute('href')).toBe('/manage/g/g1/products/proposals');
    TestBed.resetTestingModule();
    const none = await setup({ gb: proxyGroupBuy() });
    expect(review(none.el)?.textContent).toContain('沒有待審核的');
    TestBed.resetTestingModule();
    const plain = await setup();
    expect(review(plain.el)).toBeNull();
  });

  it('lists them in a part of their own, with who proposed each', async () => {
    const t = await setup({ gb: proxyGroupBuy(), proposed: [OWN] });
    const row = must(t.el.querySelector('[data-proposed="px"]'));
    expect(row.textContent).toContain('限定玩偶');
    expect(row.textContent).toContain('王小明 提出 · ¥12,650 · NT$2,720 · 已訂 2');
    // Not among the listed ones.
    expect(t.el.querySelector('[data-testid="products-table"]')?.textContent).not.toContain(
      '限定玩偶',
    );
  });

  it.each([
    ['no line', [{ specId: 'sx', quantities: [] }], true],
    ['a line, a failed one too', [{ specId: 'sx', quantities: [{}] }], false],
    ['nothing known', [], false],
  ])('offers 刪除 only with %s', async (_, summary, offered) => {
    const t = await setup({ gb: proxyGroupBuy(), proposed: [OWN], summary });
    expect(!!act(t.el, '刪除 限定玩偶')).toBe(offered);
    expect(act(t.el, '修改 限定玩偶')).not.toBeNull();
  });

  it('修改 opens the editor on it', async () => {
    const t = await setup({ gb: proxyGroupBuy(), proposed: [OWN] });
    must(act(t.el, '修改 限定玩偶')).click();
    expect(t.opened[0].options.data.product?.id).toBe('px');
  });

  it.each([
    ['per item', PricingMode.PER_ITEM, false],
    ['whole order', PricingMode.WHOLE_ORDER, true],
  ])('names the fee that converting drops (%s), then converts', async (_, mode, wholeOrder) => {
    const t = await setup({
      gb: proxyGroupBuy(mode),
      proposed: [OWN],
      orders: [theirs({ wholeOrder })],
      confirmed: true,
    });
    must(act(t.el, '把 限定玩偶 轉成上架商品')).click();
    await t.settle();
    expect(t.confirms[0].title).toBe('轉成上架商品？');
    expect(t.confirms[0].body).toBe(
      '轉成之後大家都看得到「限定玩偶」與來源連結，也都能訂。「王小明」這一筆的代購費 NT$164 會拿掉；他已經付清的話會變成應退。不能轉回來。',
    );
    expect(t.groupBuys.convertProposedProduct).not.toHaveBeenCalled();
    await t.confirms[0].run();
    expect(t.groupBuys.convertProposedProduct).toHaveBeenCalledWith('px');
    expect(t.toast.show).toHaveBeenCalledWith('已轉成上架商品');
  });

  it('says nothing of a fee when none goes', async () => {
    const t = await setup({ gb: proxyGroupBuy(), proposed: [OWN], orders: [] });
    must(act(t.el, '把 限定玩偶 轉成上架商品')).click();
    await t.settle();
    expect(t.confirms[0].body).toBe(
      '轉成之後大家都看得到「限定玩偶」與來源連結，也都能訂。不能轉回來。',
    );
  });

  it('does not ask while the order cannot be read', async () => {
    const t = await setup({ gb: proxyGroupBuy(), proposed: [OWN] });
    t.manager.listGroupBuyOrders.mockRejectedValue(new ConnectError('x', Code.Unavailable));
    must(act(t.el, '把 限定玩偶 轉成上架商品')).click();
    await t.settle();
    expect(t.confirms).toEqual([]);
    expect(t.toast.error).toHaveBeenCalledWith('連不上伺服器，請再試一次');
  });

  it('counts a proposal accepted since the page was read at its own price', async () => {
    // ¥10,000 more of the same member's, accepted while the page was open.
    const later = create(ProductSchema, {
      id: 'py',
      name: '後來接受的',
      priceOriginal: '10000',
      memberProposed: true,
      proposer: { id: 'u-wang', displayName: '王小明' },
      specs: [{ id: 'sy', isDefault: true, orderedQuantity: 1 }],
    });
    // 35,300 × 0.215 up is 7,590, 3% up 228; without OWN: 2,150 and 65.
    const order = create(OrderSchema, {
      id: 'o1',
      user: { id: 'u-wang' },
      proxyFee: 228n,
      items: [
        { specId: 'sx', quantity: 2, status: OrderItemStatus.UNORDERED, memberProposed: true },
        { specId: 'sy', quantity: 1, status: OrderItemStatus.UNORDERED, memberProposed: true },
      ],
    });
    const gb = proxyGroupBuy(PricingMode.WHOLE_ORDER);
    const t = await setup({ gb, proposed: [OWN], orders: [order] });
    t.groupBuys.getGroupBuy.mockResolvedValue({
      groupBuy: gb,
      products: PRODUCTS,
      proposedProducts: [OWN, later],
    });
    must(act(t.el, '把 限定玩偶 轉成上架商品')).click();
    await t.settle();
    expect(t.confirms[0].body).toContain('「王小明」這一筆的代購費 NT$163 會拿掉');
  });
});

describe('ProductsPageComponent with proposed products, who and when', () => {
  const act = (el: HTMLElement, label: string) =>
    el.querySelector<HTMLButtonElement>(`[aria-label="${label}"]`);
  const ASK = '把 限定玩偶 轉成上架商品';
  const convert = async (t: Awaited<ReturnType<typeof setup>>) => {
    must(act(t.el, ASK)).click();
    await t.settle();
    return t.confirms[0]?.body;
  };

  it('has no 修改, 轉成上架商品 or 刪除 once archived', async () => {
    const summary = [{ specId: 'sx', quantities: [] }];
    const open = await setup({ gb: proxyGroupBuy(), proposed: [OWN], summary });
    expect(act(open.el, '刪除 限定玩偶')).not.toBeNull();
    TestBed.resetTestingModule();
    const gb = create(GroupBuySchema, {
      ...proxyGroupBuy(),
      effectiveStatus: LifecycleStatus.ARCHIVED,
    });
    const t = await setup({ gb, proposed: [OWN], summary });
    expect(t.el.querySelector('[data-proposed="px"]')).not.toBeNull();
    for (const label of ['修改 限定玩偶', ASK, '刪除 限定玩偶']) {
      expect(act(t.el, label)).toBeNull();
    }
  });

  it('shows nothing to somebody who cannot manage it', async () => {
    const t = await setup({ gb: groupBuy({ canManage: false }), proposed: [OWN] });
    expect(t.el.querySelector('[data-proposed]')).toBeNull();
    expect(t.el.textContent).toContain('找不到');
  });

  it('keeps the review row while some wait, with the switch off', async () => {
    const t = await setup({ waiting: 2 });
    expect(t.el.querySelector('a.review')?.textContent).toContain('2 筆待審核');
  });

  it('finds the proposer’s order beyond the first page', async () => {
    const t = await setup({ gb: proxyGroupBuy(), proposed: [OWN] });
    const others = Array.from({ length: 100 }, (_, i) =>
      create(OrderSchema, { id: `x${i}`, user: { id: `u${i}` } }),
    );
    t.manager.listGroupBuyOrders.mockImplementation(async (req: { page: { offset: number } }) => ({
      orders: req.page.offset === 0 ? others : [theirs()],
      pageInfo: { total: 101 },
    }));
    expect(await convert(t)).toContain('NT$164');
  });

  it.each([
    // Per item the fee is on the line, whoever it is.
    ['per item', PricingMode.PER_ITEM, '164'],
    // Whole order: 3% of what the other proposed product comes to at the VIP
    // rate 0.2 (2,000 → 60) stays; at 0.215 it would be 65.
    ['whole order', PricingMode.WHOLE_ORDER, '168'],
  ])('reads a VIP proposer’s rate for the dropped fee (%s)', async (_, mode, fee) => {
    const other = create(ProductSchema, {
      id: 'py',
      name: '另一個',
      priceOriginal: '10000',
      memberProposed: true,
      specs: [{ id: 'sy', isDefault: true, orderedQuantity: 1 }],
    });
    const whole = mode === PricingMode.WHOLE_ORDER;
    const order = create(OrderSchema, {
      id: 'o1',
      user: { id: 'u-wang' },
      proxyFee: 228n,
      items: [
        {
          specId: 'sx',
          quantity: 2,
          status: OrderItemStatus.UNORDERED,
          memberProposed: true,
          unitProxyFee: whole ? undefined : 82n,
        },
        { specId: 'sy', quantity: 1, status: OrderItemStatus.UNORDERED, memberProposed: true },
      ],
    });
    const gb = create(GroupBuySchema, { ...proxyGroupBuy(mode), vipExchangeRate: '0.2' });
    const t = await setup({ gb, proposed: [OWN, other], orders: [order] });
    t.groupBuys.listVips.mockResolvedValue([{ id: 'u-wang' }]);
    expect(await convert(t)).toContain(`代購費 NT$${fee} 會拿掉`);
    expect(t.groupBuys.listVips).toHaveBeenCalledWith('g1');
  });

  // Rate 0.215 up, fee 3% up. The order holds 2 × ¥12,650 to be converted and
  // 1 × ¥10,000 also proposed. At a VIP rate of 0.2 it is ¥35,300 → NT$7,060,
  // fee 212, of which the other line keeps 60 (at 0.215 it would keep 65).
  const bought = () =>
    create(OrderSchema, {
      id: 'o1',
      user: { id: 'u-wang' },
      proxyFee: 212n,
      items: [
        { specId: 'sx', quantity: 2, status: OrderItemStatus.UNORDERED, memberProposed: true },
        { specId: 'sy', quantity: 1, status: OrderItemStatus.UNORDERED, memberProposed: true },
      ],
    });
  const other = create(ProductSchema, {
    id: 'py',
    name: '另一個',
    priceOriginal: '10000',
    memberProposed: true,
    specs: [{ id: 'sy', isDefault: true, orderedQuantity: 1 }],
  });

  it('figures the fee with a VIP rate first set after the page was read', async () => {
    const atLoad = proxyGroupBuy(PricingMode.WHOLE_ORDER);
    const t = await setup({ gb: atLoad, proposed: [OWN, other], orders: [bought()] });
    t.groupBuys.getGroupBuy.mockResolvedValue({
      groupBuy: create(GroupBuySchema, { ...atLoad, vipExchangeRate: '0.2' }),
      products: PRODUCTS,
      proposedProducts: [OWN, other],
    });
    t.groupBuys.listVips.mockResolvedValue([{ id: 'u-wang' }]);
    // With the group buy as the page read it: 212 − 65 = 147.
    expect(await convert(t)).toContain('代購費 NT$152 會拿掉');
  });

  it('counts a spec the product got since the page was read', async () => {
    const gb = proxyGroupBuy();
    const order = create(OrderSchema, {
      id: 'o1',
      user: { id: 'u-wang' },
      items: [
        { specId: 'sx', quantity: 2, unitProxyFee: 82n },
        { specId: 'sx2', quantity: 1, unitProxyFee: 82n },
      ],
    });
    const t = await setup({ gb, proposed: [OWN], orders: [order] });
    t.groupBuys.getGroupBuy.mockResolvedValue({
      groupBuy: gb,
      products: PRODUCTS,
      proposedProducts: [
        create(ProductSchema, {
          ...OWN,
          specs: [...OWN.specs, create(ProductSpecSchema, { id: 'sx2', orderedQuantity: 1 })],
        }),
      ],
    });
    expect(await convert(t)).toContain('代購費 NT$246 會拿掉');
  });

  it('asks once when 轉成上架商品 is pressed again before it has read', async () => {
    const t = await setup({ gb: proxyGroupBuy(), proposed: [OWN], orders: [theirs()] });
    must(act(t.el, ASK)).click();
    must(act(t.el, ASK)).click();
    await t.settle();
    expect(t.manager.listGroupBuyOrders).toHaveBeenCalledTimes(1);
    expect(t.confirms).toHaveLength(1);
  });

  // The order of the whole-order specs above: 2 × ¥12,650 to convert and
  // 1 × ¥10,000 also proposed. At 0.215 it is NT$7,590, fee 228; other line 65.
  const atQuoteRate = () => create(OrderSchema, { ...bought(), proxyFee: 228n });

  it('names no fee when the product has left the list by the time it asks', async () => {
    const gb = proxyGroupBuy(PricingMode.WHOLE_ORDER);
    const t = await setup({ gb, proposed: [OWN, other], orders: [atQuoteRate()] });
    t.groupBuys.getGroupBuy.mockResolvedValue({
      groupBuy: gb,
      products: PRODUCTS,
      proposedProducts: [other],
    });
    expect(await convert(t)).not.toContain('代購費');
  });

  it('prices a proposer who is not a VIP at the quote rate, though others are', async () => {
    const gb = create(GroupBuySchema, {
      ...proxyGroupBuy(PricingMode.WHOLE_ORDER),
      vipExchangeRate: '0.2',
    });
    const t = await setup({ gb, proposed: [OWN, other], orders: [atQuoteRate()] });
    t.groupBuys.listVips.mockResolvedValue([{ id: 'u-someone' }]);
    expect(await convert(t)).toContain('代購費 NT$163 會拿掉');
  });

  it('takes a spec’s own original price over the product’s', async () => {
    const priced = create(ProductSchema, {
      ...other,
      priceOriginal: '1000',
      specs: [create(ProductSpecSchema, { id: 'sy', priceOriginal: '10000', orderedQuantity: 1 })],
    });
    const gb = proxyGroupBuy(PricingMode.WHOLE_ORDER);
    const t = await setup({ gb, proposed: [OWN, priced], orders: [atQuoteRate()] });
    // With the product's ¥1,000 the other line would keep 7, not 65.
    expect(await convert(t)).toContain('代購費 NT$163 會拿掉');
  });

  it('reads the proposed products only after the order has arrived', async () => {
    const t = await setup({ gb: proxyGroupBuy(), proposed: [OWN] });
    let answer: (res: unknown) => void = () => undefined;
    t.manager.listGroupBuyOrders.mockReturnValue(new Promise((r) => (answer = r)));
    const reads = t.groupBuys.getGroupBuy.mock.calls.length;
    must(act(t.el, ASK)).click();
    await t.settle();
    // One accepted while the order is on its way would be missing from an earlier read.
    expect(t.groupBuys.getGroupBuy).toHaveBeenCalledTimes(reads);
    answer({ orders: [theirs()], pageInfo: { total: 1 } });
    await t.settle();
    expect(t.groupBuys.getGroupBuy).toHaveBeenCalledTimes(reads + 1);
  });

  it('asks about a second product after the first was cancelled', async () => {
    const second = create(ProductSchema, { ...other, proposer: OWN.proposer });
    const t = await setup({ gb: proxyGroupBuy(), proposed: [OWN, second] });
    await convert(t);
    must(act(t.el, '把 另一個 轉成上架商品')).click();
    await t.settle();
    expect(t.confirms).toHaveLength(2);
  });

  it('names no fee when what the others come to is too large to convert', async () => {
    const huge = create(ProductSchema, { ...other, priceOriginal: '9000000000' });
    const gb = proxyGroupBuy(PricingMode.WHOLE_ORDER);
    must(gb.settings).exchangeRate = '0.01';
    // 3% of 253 + 180,000,000 up is 5,400,008; converting OWN takes NT$8 off.
    const order = create(OrderSchema, {
      id: 'o1',
      user: { id: 'u-wang' },
      proxyFee: 5_400_008n,
      items: [
        { specId: 'sx', quantity: 2, status: OrderItemStatus.UNORDERED, memberProposed: true },
        { specId: 'sy', quantity: 2, status: OrderItemStatus.UNORDERED, memberProposed: true },
      ],
    });
    const t = await setup({ gb, proposed: [OWN, huge], orders: [order] });
    expect(await convert(t)).not.toContain('代購費');
  });
});
