import { Code, ConnectError } from '@connectrpc/connect';
import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter, Router } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  ContactPlatform,
  ContactSchema,
  LifecycleStatus,
  PaymentMethod,
  PaymentRecordStatus,
  PaymentSchema,
  PaymentStatus,
  PaymentSummarySchema,
  UserRefSchema,
} from '../../../../core/api/gen/buygo/v1/common_pb';
import {
  GroupBuySchema,
  GroupBuySettingsSchema,
  OrderAdjustmentSchema,
  OrderItemSchema,
  OrderItemStatus as S,
  OrderSchema,
  PickupInfoMode,
  PickupOptionSchema,
  PickupSchema,
  PickupType,
  ProductSchema,
  TrackingNumberSchema,
  ProductSpecSchema,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { GroupBuyService } from '../../../../core/groupbuy/groupbuy.service';
import { ManagerService } from '../../../../core/manager/manager.service';
import { FavoritesService } from '../../../../core/user/favorites.service';
import { UiToastService } from '../../../../shared/ui/toast/toast.service';
import { FailItemDialogComponent } from './fail-item-dialog';
import { PaymentDecisionDialogComponent } from './payment-decision-dialog';
import { AdjustOrderPageComponent } from './adjust-order-page.component';
import type { AddProductsData } from './add-products-dialog';
import { UiDialog } from '../../../../shared/ui/dialog/dialog.service';
import { NEVER, of } from 'rxjs';

const GB = create(GroupBuySchema, {
  id: 'g1',
  effectiveStatus: LifecycleStatus.CLOSED,
  settings: create(GroupBuySettingsSchema, {
    noticeText: '請先閱讀',
    // Members may pay either way; a transfer is what their own form starts on.
    payment: { transferEnabled: true, cashEnabled: true },
    pickupOptions: [
      create(PickupOptionSchema, { type: PickupType.SELF, note: '面交' }),
      create(PickupOptionSchema, {
        type: PickupType.STORE,
        infoMode: PickupInfoMode.EXTERNAL_LINK,
        externalUrl: 'https://store.example/all',
      }),
    ],
  }),
});

const PRODUCTS = [
  create(ProductSchema, {
    id: 'p1',
    name: '白色戀人',
    specs: [create(ProductSpecSchema, { id: 'c', isDefault: true, priceFinal: 320n })],
  }),
  create(ProductSchema, {
    id: 'p2',
    name: 'HEATTECH',
    specs: [
      create(ProductSpecSchema, { id: 'm', name: '黑 M', priceFinal: 390n, perPersonLimit: 2 }),
    ],
  }),
];

/** What 小明 (u1) and 阿華 (u2) proposed. */
const PROPOSED = ['u1', 'u2'].map((owner) =>
  create(ProductSchema, {
    id: `by-${owner}`,
    name: `限定玩偶 ${owner}`,
    proposer: create(UserRefSchema, { id: owner }),
    memberProposed: true,
    specs: [create(ProductSpecSchema, { id: `spec-${owner}`, isDefault: true, priceFinal: 180n })],
  }),
);

const item = (id: string, specId: string, quantity: number, status: S) =>
  create(OrderItemSchema, {
    id,
    specId,
    quantity,
    status,
    unitPrice: 320n,
    productName: specId === 'c' ? '白色戀人' : 'HEATTECH',
  });

const pay = (id: string, status: PaymentRecordStatus, amount = 980n) =>
  create(PaymentSchema, {
    id,
    method: PaymentMethod.TRANSFER,
    accountLast5: '48213',
    amount,
    status,
    paidAt: timestampFromDate(new Date('2026-11-05T13:14:00Z')),
  });

function makeOrder(extra = {}) {
  return create(OrderSchema, {
    id: 'o1',
    user: create(UserRefSchema, { id: 'u1', displayName: '小明' }),
    contact: create(ContactSchema, { platform: ContactPlatform.LINE, handle: 'ming' }),
    pickup: create(PickupSchema, { type: PickupType.SELF }),
    items: [
      item('i1', 'c', 2, S.ARRIVED_DOMESTIC),
      item('i2', 'm', 1, S.UNORDERED),
      item('i3', 'c', 1, S.DELIVERED),
    ],
    adjustments: [create(OrderAdjustmentSchema, { id: 'a1', label: '包材', amount: 20n })],
    payments: [
      pay('p-pend', PaymentRecordStatus.PENDING),
      pay('p-conf', PaymentRecordStatus.CONFIRMED),
      pay('p-rej', PaymentRecordStatus.REJECTED),
    ],
    goodsAmount: 1350n,
    summary: create(PaymentSummarySchema, {
      payable: 1370n,
      confirmedAmount: 980n,
      difference: 390n,
      status: PaymentStatus.PARTIAL,
    }),
    ...extra,
  });
}

interface Setup {
  orderId?: string | null;
  order?: ReturnType<typeof makeOrder>;
  status?: LifecycleStatus;
  readError?: ConnectError;
  /** The group buy has a VIP rate and these user IDs are on its list. */
  vips?: string[];
  vipError?: ConnectError;
  /** Listed beside PRODUCTS. */
  moreProducts?: typeof PRODUCTS;
}

async function setup(o: Setup = {}) {
  const { orderId = 'o1', order = makeOrder(), status, readError, vips, vipError } = o;
  const base = status ? create(GroupBuySchema, { ...GB, effectiveStatus: status }) : GB;
  const gb = vips ? create(GroupBuySchema, { ...base, vipExchangeRate: '0.18' }) : base;
  const products = [...PRODUCTS, ...(o.moreProducts ?? [])].map((p) =>
    create(ProductSchema, {
      ...p,
      specs: p.specs.map((s) =>
        create(ProductSpecSchema, { ...s, vipPriceFinal: vips ? s.priceFinal - 20n : undefined }),
      ),
    }),
  );
  const reply = { order };
  const manager = {
    frameFailure: signal(''),
    reopenFrame: vi.fn(),
    groupBuy: signal(gb),
    getOrder: vi.fn().mockResolvedValue(reply),
    adjustOrder: vi.fn().mockResolvedValue({ order, overLimitSpecIds: [] }),
    failOrderItem: vi.fn().mockResolvedValue(reply),
    setOrderPickup: vi.fn().mockResolvedValue(reply),
    addOrderAdjustment: vi.fn().mockResolvedValue(reply),
    updateOrderAdjustment: vi.fn().mockResolvedValue(reply),
    deleteOrderAdjustment: vi.fn().mockResolvedValue(reply),
    addTrackingNumber: vi.fn().mockResolvedValue({
      trackingNumbers: [create(TrackingNumberSchema, { id: 't1', number: 'TW777', note: '黑貓' })],
    }),
    updateTrackingNumber: vi.fn().mockResolvedValue({ trackingNumbers: [] }),
    deleteTrackingNumber: vi.fn().mockResolvedValue({ trackingNumbers: [] }),
    addOrderPayment: vi.fn().mockResolvedValue(reply),
    confirmPayment: vi.fn().mockResolvedValue(reply),
    rejectPayment: vi.fn().mockResolvedValue(reply),
    refreshPendingPayments: vi.fn().mockResolvedValue(undefined),
    listGroupBuyOrders: vi.fn().mockResolvedValue({ orders: [], pageInfo: { total: 0 } }),
  };
  const groupBuys = {
    getGroupBuy: vi.fn().mockResolvedValue({ groupBuy: gb, products, proposedProducts: PROPOSED }),
    listVips: vi.fn().mockResolvedValue((vips ?? []).map((id) => ({ id }))),
  };
  if (readError) groupBuys.getGroupBuy.mockRejectedValue(readError);
  if (vipError) groupBuys.listVips.mockRejectedValue(vipError);
  const favorites = { lookupUser: vi.fn() };
  const toast = { show: vi.fn() };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: ManagerService, useValue: manager },
      { provide: GroupBuyService, useValue: groupBuys },
      { provide: FavoritesService, useValue: favorites },
      { provide: UiToastService, useValue: toast },
      {
        provide: ActivatedRoute,
        useValue: {
          snapshot: {
            paramMap: convertToParamMap(orderId ? { orderId } : {}),
            pathFromRoot: [{ paramMap: convertToParamMap({ id: 'g1' }) }],
          },
        },
      },
    ],
  });
  const router = TestBed.inject(Router);
  const navigate = vi.spyOn(router, 'navigate').mockResolvedValue(true);
  const fixture = TestBed.createComponent(AdjustOrderPageComponent);
  const el = fixture.nativeElement as HTMLElement;
  const settle = async () => {
    fixture.detectChanges();
    await fixture.whenStable();
    await new Promise((r) => setTimeout(r));
    fixture.detectChanges();
  };
  await settle();
  return { fixture, el, manager, favorites, groupBuys, toast, navigate, settle };
}

const text = (n: Element | null | undefined) => n?.textContent?.replace(/\s+/g, ' ').trim() ?? '';
const overlay = () => document.querySelector('.cdk-overlay-container') as HTMLElement;

function button(root: ParentNode, label: string): HTMLButtonElement {
  const b = Array.from(root.querySelectorAll<HTMLButtonElement>('button')).find(
    (x) => text(x) === label,
  );
  if (!b) throw new Error(`no button 「${label}」`);
  return b;
}

function type(root: ParentNode, selector: string, value: string): void {
  const input = root.querySelector<HTMLInputElement | HTMLSelectElement>(selector);
  if (!input) throw new Error(`no ${selector}`);
  input.value = value;
  input.dispatchEvent(new Event(input.tagName === 'SELECT' ? 'change' : 'input'));
}

afterEach(() => {
  document.querySelectorAll('.cdk-overlay-container > *').forEach((n) => n.remove());
});

/** The element a test relies on; fails the test where there is none. */
function must<T>(found: T | null | undefined): T {
  if (found === null || found === undefined) throw new Error('not found');
  return found;
}

describe('AdjustOrderPageComponent', () => {
  it('shows ordered items with 標為失敗, the unordered ones, the amounts and payments', async () => {
    const { el } = await setup();
    expect(text(el.querySelector('h2'))).toBe('調整小明的訂單');
    expect(text(el.querySelector('ui-page-header'))).toContain('LINE・ming・自取');
    expect(text(el.querySelector('ui-page-header'))).toContain('對方尚未同意注意事項');
    // Delivered items cannot fail; unordered ones are in the draft, not here.
    expect(el.querySelector('[data-item="i1"]')?.textContent).toContain('標為失敗');
    expect(el.querySelector('[data-item="i3"]')?.textContent).not.toContain('標為失敗');
    expect(el.querySelector('[data-item="i2"]')).toBeNull();
    expect(text(el.querySelector('[data-spec="m"] [data-testid="spec-name"]'))).toBe(
      'HEATTECH・黑 M',
    );
    expect(text(el.querySelector('[data-testid="payable"]'))).toBe('NT$1,370');
    expect(text(el.querySelector('[data-testid="difference"]'))).toBe('應補 NT$390');
    expect(text(el.querySelector('[data-testid="balance"]'))).toBe('部分付款應補 NT$390');
    // Every amount carries NT$ (goods 1,350, shipping, the 包材 share).
    const amounts = Array.from(el.querySelectorAll('[data-testid="amount-lines"] dd')).map(text);
    expect(amounts.length).toBeGreaterThan(2);
    for (const a of amounts) expect(a).toMatch(/^-?NT\$[\d,]+$/);
    // A placed row: 「NT$320 × 2」 and the subtotal on the right.
    expect(text(el.querySelector('[data-item="i1"] [data-testid="item-sub"]'))).toContain(
      'NT$320 × 2',
    );
    expect(text(el.querySelector('[data-item="i1"] [data-testid="subtotal"]'))).toBe('NT$640');
    // 50: the adjustments section's subtitle and placeholders.
    expect(text(el.querySelector('[data-testid="adjustments"] header'))).toBe(
      '加減項只針對這個人的追加或折讓',
    );
    expect(el.querySelector('[data-testid="adj-label"]')?.getAttribute('placeholder')).toBe(
      '例如：加購防撞包裝',
    );
    expect(el.querySelector('[data-testid="adj-amount"]')?.getAttribute('placeholder')).toBe('0');
    // One primary button on the page, 儲存, and failing is a danger.
    expect(Array.from(el.querySelectorAll('.ui-btn--primary')).map(text)).toEqual(['儲存']);
    expect(button(el, '標為失敗').classList).toContain('ui-btn--danger');
    // PY-07: pending → 退回/確認 (the payments board's order), confirmed → 退回, rejected → 確認.
    const acts = (id: string) =>
      Array.from(el.querySelectorAll(`[data-payment="${id}"] button`)).map(text);
    expect(acts('p-pend')).toEqual(['退回', '確認']);
    expect(acts('p-conf')).toEqual(['退回']);
    expect(acts('p-rej')).toEqual(['確認']);
  });

  it('names the store in the header, and says when all is paid', async () => {
    const settled = makeOrder({
      pickup: create(PickupSchema, {
        type: PickupType.STORE,
        storeBrand: '7-ELEVEN',
        storeName: '松江門市',
      }),
      adjustments: [],
      summary: create(PaymentSummarySchema, {
        payable: 1370n,
        confirmedAmount: 1370n,
        difference: 0n,
        status: PaymentStatus.PAID,
      }),
    });
    const { el } = await setup({ order: settled });
    expect(text(el.querySelector('ui-page-header'))).toContain(
      'LINE・ming・店到店・7-ELEVEN 松江門市',
    );
    expect(text(el.querySelector('[data-testid="balance"]'))).toBe('差額已付清');
    // A store without its recipient: GB-22 cleared it.
    expect(text(el.querySelector('[data-testid="recipient-cleared"]'))).toBe(
      '收件資料已清掉（封存滿 90 天）',
    );
    expect(text(el.querySelector('[data-testid="adjustments"]'))).toContain('還沒有加減項。');
  });

  it('saves only changed specs as totals and leaves the unchanged contact out', async () => {
    const { el, manager, settle } = await setup();
    const save = el.querySelector<HTMLButtonElement>('[data-testid="save-order"]');
    expect(save?.disabled).toBe(true);
    // m: 1 unordered → 3; 3 is past the limit of 2, which warns but still saves.
    const plus = el.querySelectorAll<HTMLButtonElement>('[data-spec="m"] ui-stepper button');
    plus[plus.length - 1].click();
    plus[plus.length - 1].click();
    await settle();
    expect(text(el.querySelector('[data-spec="m"]'))).toContain(
      '每人限購 2，這次會超過（仍可儲存）',
    );
    save?.click();
    await settle();
    expect(manager.adjustOrder).toHaveBeenCalledWith({
      groupBuyId: 'g1',
      userId: 'u1',
      items: [expect.objectContaining({ specId: 'm', quantity: 3 })],
      contact: undefined,
    });
  });

  it('stops a typed quantity at 100,000, here and in 加入其他商品', async () => {
    const { el, manager, settle } = await setup();
    const field = el.querySelector<HTMLInputElement>('[data-spec="m"] ui-stepper input');
    if (!field) throw new Error('no stepper');
    field.value = '250000';
    field.dispatchEvent(new Event('change'));
    await settle();
    expect(field.value).toBe('100000');
    const plus = el.querySelectorAll<HTMLButtonElement>('[data-spec="m"] ui-stepper button');
    expect(plus[plus.length - 1].disabled).toBe(true);
    el.querySelector<HTMLButtonElement>('[data-testid="save-order"]')?.click();
    await settle();
    expect(manager.adjustOrder.mock.calls[0][0].items).toEqual([
      expect.objectContaining({ specId: 'm', quantity: 100_000 }),
    ]);

    // 已有 3 of c: at most 99,997 more.
    button(el, '加入其他商品').click();
    await settle();
    const added = overlay().querySelector<HTMLInputElement>('[data-spec="c"] ui-stepper input');
    if (!added) throw new Error('no stepper in the dialog');
    added.value = '200000';
    added.dispatchEvent(new Event('change'));
    await settle();
    expect(added.value).toBe('99997');
  });

  it('sends the contact when it changed', async () => {
    const { el, manager, settle } = await setup();
    type(el, '[data-testid="contact-handle"]', 'ming2');
    await settle();
    el.querySelector<HTMLButtonElement>('[data-testid="save-order"]')?.click();
    await settle();
    expect(manager.adjustOrder).toHaveBeenCalledWith(
      expect.objectContaining({
        items: [],
        contact: { platform: ContactPlatform.LINE, handle: 'ming2', note: '' },
      }),
    );
  });

  it('adds products from 加入其他商品 to the unordered items until 儲存', async () => {
    const { el, manager, settle } = await setup();
    button(el, '加入其他商品').click();
    await settle();
    const spec = overlay().querySelector('[data-spec="c"]');
    expect(text(spec)).toContain('已有 3');
    const plus = spec?.querySelectorAll<HTMLButtonElement>('ui-stepper button');
    plus?.[plus.length - 1].click();
    await settle();
    button(overlay(), '加入 1 件').click();
    await settle();
    expect(text(el.querySelector('[data-spec="c"] [data-testid="spec-name"]'))).toContain(
      '白色戀人',
    );
    expect(manager.adjustOrder).not.toHaveBeenCalled();
    el.querySelector<HTMLButtonElement>('[data-testid="save-order"]')?.click();
    await settle();
    // c: 2 arrived + 1 delivered are kept, plus 1 new = 4.
    expect(manager.adjustOrder.mock.calls[0][0].items).toEqual([
      expect.objectContaining({ specId: 'c', quantity: 4 }),
    ]);
  });

  it('fails all of an item by default, or fewer', async () => {
    const { el, manager, settle } = await setup();
    button(el.querySelector('[data-item="i1"]') as HTMLElement, '標為失敗').click();
    await settle();
    expect(text(overlay())).toContain('失敗不能復原，這些數量不再算錢');
    const confirm = button(overlay(), '標記 2 件失敗');
    expect(confirm.classList).toContain('ui-btn--danger');
    overlay().querySelector<HTMLButtonElement>('ui-stepper button')?.click();
    await settle();
    button(overlay(), '標記 1 件失敗').click();
    await settle();
    expect(manager.failOrderItem).toHaveBeenCalledWith('i1', 1);
  });

  it('opens 標為失敗 and a rejection as sheets on phones, a confirmation centred', async () => {
    const { el } = await setup();
    const open = vi
      .spyOn(TestBed.inject(UiDialog), 'open')
      .mockReturnValue({ closed: NEVER } as never);
    const press = (scope: string, label: string) =>
      button(el.querySelector(scope) as HTMLElement, label).click();
    press('[data-item="i1"]', '標為失敗');
    expect(open).toHaveBeenLastCalledWith(
      FailItemDialogComponent,
      expect.objectContaining({ sheetOnPhone: true }),
    );
    press('[data-payment="p-conf"]', '退回');
    expect(open).toHaveBeenLastCalledWith(
      PaymentDecisionDialogComponent,
      expect.objectContaining({ sheetOnPhone: true }),
    );
    press('[data-payment="p-pend"]', '確認');
    expect(open).toHaveBeenLastCalledWith(
      PaymentDecisionDialogComponent,
      expect.objectContaining({ sheetOnPhone: false }),
    );
  });

  it('adds a negative adjustment, then edits one with the same form', async () => {
    const { el, manager, settle } = await setup();
    type(el, '[data-testid="adj-label"]', '老客戶折讓');
    type(el, '[data-testid="adj-amount"]', '-50');
    await settle();
    button(el, '新增').click();
    await settle();
    expect(manager.addOrderAdjustment).toHaveBeenCalledWith({
      orderId: 'o1',
      label: '老客戶折讓',
      amount: -50n,
    });
    button(el.querySelector('[data-adjustment="a1"]') as HTMLElement, '編輯').click();
    await settle();
    expect(el.querySelector<HTMLInputElement>('[data-testid="adj-amount"]')?.value).toBe('20');
    type(el, '[data-testid="adj-amount"]', '30');
    await settle();
    button(el, '儲存修改').click();
    await settle();
    expect(manager.updateOrderAdjustment).toHaveBeenCalledWith('a1', '包材', 30n);
  });

  it('deletes an adjustment from inside its edit, after asking', async () => {
    const { el, manager, settle } = await setup();
    const row = el.querySelector('[data-adjustment="a1"]') as HTMLElement;
    // The row itself only offers 編輯.
    expect(Array.from(row.querySelectorAll('button')).map(text)).toEqual(['編輯']);
    expect(text(el.querySelector('[data-testid="adjustment-form"]'))).not.toContain('刪除');
    button(row, '編輯').click();
    await settle();
    button(el, '刪除這個加減項').click();
    await settle();
    expect(manager.deleteOrderAdjustment).not.toHaveBeenCalled();
    expect(text(overlay())).toContain('刪除這個加減項？');
    button(overlay(), '刪除').click();
    await settle();
    expect(manager.deleteOrderAdjustment).toHaveBeenCalledWith('a1');
  });

  it('says there are unsaved changes in the save bar only once something changed', async () => {
    const { el, settle } = await setup();
    const bar = el.querySelector('[role="group"][aria-label="儲存訂單"]') as HTMLElement;
    expect(text(bar)).not.toContain('有還沒儲存的變更');
    expect(button(bar, '還原').disabled).toBe(true);
    const plus = el.querySelectorAll<HTMLButtonElement>('[data-spec="m"] ui-stepper button');
    plus[plus.length - 1].click();
    await settle();
    expect(text(bar)).toContain('有還沒儲存的變更');
    expect(el.querySelector('[data-spec="m"]')?.classList).toContain('is-lit');
    button(bar, '還原').click();
    await settle();
    expect(text(bar)).not.toContain('有還沒儲存的變更');
    expect(el.querySelector('[data-spec="m"]')?.classList).not.toContain('is-lit');
  });

  it('reads a full-width adjustment amount, and refuses a misplaced comma', async () => {
    const { el, manager, settle } = await setup();
    type(el, '[data-testid="adj-label"]', '老客戶折讓');
    type(el, '[data-testid="adj-amount"]', '－１，０００');
    await settle();
    button(el, '新增').click();
    await settle();
    expect(manager.addOrderAdjustment).toHaveBeenCalledWith({
      orderId: 'o1',
      label: '老客戶折讓',
      amount: -1000n,
    });
    manager.addOrderAdjustment.mockClear();
    type(el, '[data-testid="adj-label"]', '老客戶折讓');
    type(el, '[data-testid="adj-amount"]', '1,,0');
    await settle();
    button(el, '新增').click();
    await settle();
    expect(text(el.querySelector('[data-testid="adjustment-form"]'))).toContain(
      '金額要是整數，折讓填負數',
    );
    expect(manager.addOrderAdjustment).not.toHaveBeenCalled();
  });

  it('refuses an adjustment of 0', async () => {
    const { el, manager, settle } = await setup();
    type(el, '[data-testid="adj-label"]', '包材');
    type(el, '[data-testid="adj-amount"]', '0');
    await settle();
    button(el, '新增').click();
    await settle();
    expect(text(el.querySelector('[data-testid="adjustment-form"]'))).toContain('金額不能是 0');
    expect(manager.addOrderAdjustment).not.toHaveBeenCalled();
  });

  it('asks once more before rejecting a confirmed payment, with a reason', async () => {
    const { el, manager, settle } = await setup();
    button(el.querySelector('[data-payment="p-conf"]') as HTMLElement, '退回').click();
    await settle();
    expect(text(overlay())).toContain('退回這筆付款？');
    const reason = overlay().querySelector<HTMLTextAreaElement>('textarea');
    if (!reason) throw new Error('no reason');
    reason.value = '帳號對不上';
    reason.dispatchEvent(new Event('input'));
    button(overlay(), '退回').click();
    await settle();
    expect(manager.rejectPayment).toHaveBeenCalledWith('p-conf', '帳號對不上');
    expect(manager.refreshPendingPayments).toHaveBeenCalledWith('g1');
  });

  it('confirms a rejected payment with its amount', async () => {
    const { el, manager, settle } = await setup();
    button(el.querySelector('[data-payment="p-rej"]') as HTMLElement, '確認').click();
    await settle();
    button(overlay(), '確認付款').click();
    await settle();
    expect(manager.confirmPayment).toHaveBeenCalledWith('p-rej', 980n);
  });

  it('records a refund as a negative amount', async () => {
    const { el, manager, settle } = await setup();
    button(el, '記一筆收款').click();
    await settle();
    // Cash, though the group buy takes transfers too.
    const method = overlay().querySelector<HTMLSelectElement>('[data-testid="pay-method"]');
    expect(text(method?.selectedOptions[0])).toBe('現金');
    expect(text(overlay())).not.toContain('帳號後五碼');
    type(overlay(), '[data-testid="pay-amount"]', '100');
    const refund = overlay().querySelector<HTMLInputElement>('[data-testid="pay-refund"]');
    refund?.click();
    await settle();
    button(overlay(), '記下退款').click();
    await settle();
    expect(manager.addOrderPayment).toHaveBeenCalledWith(
      expect.objectContaining({
        orderId: 'o1',
        payment: expect.objectContaining({ method: PaymentMethod.CASH, amount: -100n }),
      }),
    );
  });

  it('sends an empty individual store link to clear it', async () => {
    const order = makeOrder({
      pickup: create(PickupSchema, { type: PickupType.STORE }),
      pickupExternalUrl: 'https://store.example/ming',
    });
    const { el, manager, settle } = await setup({ order });
    button(el, '改取貨方式').click();
    await settle();
    const url = overlay().querySelector<HTMLInputElement>('[data-testid="pickup-url"]');
    expect(url?.value).toBe('https://store.example/ming');
    type(overlay(), '[data-testid="pickup-url"]', '');
    await settle();
    button(
      overlay().querySelector('ui-dialog-frame [uiDialogFooter], .ui-dialog__footer') ?? overlay(),
      '改取貨方式',
    ).click();
    await settle();
    expect(manager.setOrderPickup).toHaveBeenCalledWith(
      expect.objectContaining({ orderId: 'o1', pickupExternalUrl: '' }),
    );
  });

  it('refuses an http individual store link and sends an https one', async () => {
    const order = makeOrder({ pickup: create(PickupSchema, { type: PickupType.STORE }) });
    const { el, manager, settle } = await setup({ order });
    button(el, '改取貨方式').click();
    await settle();
    const confirm = () => {
      button(
        overlay().querySelector('ui-dialog-frame [uiDialogFooter], .ui-dialog__footer') ??
          overlay(),
        '改取貨方式',
      ).click();
    };
    type(overlay(), '[data-testid="pickup-url"]', 'http://store.example/ming');
    await settle();
    confirm();
    await settle();
    expect(overlay().textContent).toContain('請填 https:// 開頭的網址');
    expect(manager.setOrderPickup).not.toHaveBeenCalled();
    type(overlay(), '[data-testid="pickup-url"]', 'https://store.example/ming');
    await settle();
    confirm();
    await settle();
    expect(manager.setOrderPickup).toHaveBeenCalledWith(
      expect.objectContaining({ orderId: 'o1', pickupExternalUrl: 'https://store.example/ming' }),
    );
  });

  // Archiving freezes the items, not the money or the pickup (AJ-06, PK-06, PY-14).
  it('freezes the items of an archived group buy, not the money or the pickup', async () => {
    const { el, manager, settle } = await setup({ status: LifecycleStatus.ARCHIVED });
    expect(text(el)).toContain(
      '團購已封存，訂單內容不能再改。取貨方式、加減項、追蹤號碼與付款仍然可以改。',
    );
    expect(button(el, '加入其他商品').disabled).toBe(true);
    expect(el.querySelector<HTMLButtonElement>('[data-testid="save-order"]')?.disabled).toBe(true);
    expect(el.querySelector('[data-item="i1"]')?.textContent).not.toContain('標為失敗');
    expect(button(el, '改取貨方式').disabled).toBe(false);
    expect(button(el, '記一筆收款').disabled).toBe(false);
    expect(el.querySelector('[data-testid="adjustment-form"]')).not.toBeNull();
    expect(
      el.querySelector<HTMLButtonElement>('[data-testid="tracking-numbers"] button[data-act="add"]')
        ?.disabled,
    ).toBe(false);
    button(el.querySelector('[data-payment="p-rej"]') as HTMLElement, '確認').click();
    await settle();
    button(overlay(), '確認付款').click();
    await settle();
    expect(manager.confirmPayment).toHaveBeenCalledWith('p-rej', 980n);
  });

  it('records a domestic tracking number of this order on its own, also when archived', async () => {
    const { el, manager, settle } = await setup({ status: LifecycleStatus.ARCHIVED });
    const block = el.querySelector('[data-testid="tracking-numbers"]') as HTMLElement;
    expect(block.querySelector('[data-testid="tracking-empty"]')?.textContent).toContain(
      '還沒有追蹤號碼。',
    );
    (block.querySelector('button[data-act="add"]') as HTMLButtonElement).click();
    await settle();
    type(block, '[data-testid="tracking-number"]', 'TW777');
    type(block, '[data-testid="tracking-note"]', '黑貓');
    button(block.querySelector('form') as HTMLFormElement, '新增').click();
    await settle();
    expect(manager.addTrackingNumber).toHaveBeenCalledWith({
      target: { case: 'orderId', value: 'o1' },
      number: 'TW777',
      note: '黑貓',
    });
    // The page holds the new list; nothing else was saved.
    expect(text(block.querySelector('[data-tracking="t1"]'))).toContain('TW777');
    expect(text(block.querySelector('h3'))).toBe('國內寄出的追蹤號碼');
    expect(manager.adjustOrder).not.toHaveBeenCalled();
  });

  it('lists the numbers the order came with, and has no tracking block on /orders/new', async () => {
    const { el } = await setup({
      order: makeOrder({
        trackingNumbers: [create(TrackingNumberSchema, { id: 't5', number: 'A1' })],
      }),
    });
    expect(text(el.querySelector('[data-tracking="t5"]'))).toContain('A1');
    TestBed.resetTestingModule();
    const fresh = await setup({ orderId: null });
    expect(fresh.el.querySelector('[data-testid="tracking-numbers"]')).toBeNull();
  });

  describe('/orders/new', () => {
    it('keeps 查詢 level with the field when an error shows under it', async () => {
      const { el } = await setup({ orderId: null });
      const row = el.querySelector('.lookup__row') as HTMLElement;
      // From the top, so a line under the input does not move the button.
      expect(getComputedStyle(row).alignItems).toBe('flex-start');
      expect(getComputedStyle(button(el, '查詢')).marginTop).toBe('27.6px');
      expect(getComputedStyle(row).getPropertyValue('--ui-field-name-wrap').trim()).toBe('nowrap');
      expect(getComputedStyle(row.querySelector('ui-field') as HTMLElement).minWidth).toBe('0px');
    });

    it('asks for the ID when 查詢 is pressed on an empty field, and looks nothing up', async () => {
      const { el, favorites, settle } = await setup({ orderId: null });
      button(el, '查詢').click();
      await settle();
      expect(el.querySelector('.ui-field__error')?.textContent).toContain('請貼上使用者 ID');
      expect(favorites.lookupUser).not.toHaveBeenCalled();
    });

    it('opens the order of someone who already has one', async () => {
      const { el, manager, favorites, toast, navigate, settle } = await setup({ orderId: null });
      expect(text(el)).toContain('請對方在個人頁複製使用者 ID 給你');
      favorites.lookupUser.mockResolvedValue(
        create(UserRefSchema, { id: 'u1', displayName: '小明' }),
      );
      // The order is on the second page.
      manager.listGroupBuyOrders
        .mockResolvedValueOnce({
          orders: [makeOrder({ id: 'x', user: { id: 'u9' } })],
          pageInfo: { total: 2 },
        })
        .mockResolvedValueOnce({ orders: [makeOrder()], pageInfo: { total: 2 } });
      type(el, '[data-testid="lookup-id"]', ' U1 ');
      button(el, '查詢').click();
      await settle();
      expect(favorites.lookupUser).toHaveBeenCalledWith('u1');
      expect(manager.listGroupBuyOrders).toHaveBeenNthCalledWith(
        2,
        expect.objectContaining({ query: '', page: { limit: 100, offset: 100 } }),
      );
      expect(toast.show).toHaveBeenCalledWith('他已經有訂單，已幫你打開');
      expect(navigate).toHaveBeenCalledWith(['/manage/g', 'g1', 'orders', 'o1'], {
        replaceUrl: true,
      });
    });

    it('creates an order for someone without one, with the contact required', async () => {
      const { el, manager, favorites, navigate, settle } = await setup({ orderId: null });
      favorites.lookupUser.mockResolvedValue(
        create(UserRefSchema, {
          id: 'u2',
          displayName: '阿華',
          avatarUrl: 'https://img.example/a.png',
        }),
      );
      type(el, '[data-testid="lookup-id"]', 'u2');
      button(el, '查詢').click();
      await settle();
      expect(text(el.querySelector('h2'))).toBe('替阿華建單');
      expect(el.querySelector('ui-page-header img')?.getAttribute('src')).toBe(
        'https://img.example/a.png',
      );
      expect(text(el.querySelector('ui-page-header'))).toContain('對方尚未同意注意事項');
      const save = el.querySelector<HTMLButtonElement>('[data-testid="save-order"]');
      save?.click();
      await settle();
      expect(manager.adjustOrder).not.toHaveBeenCalled();
      expect(text(el)).toContain('請先填好聯絡方式');
      type(el, '[data-testid="contact-platform"]', '1: 1');
      type(el, '[data-testid="contact-handle"]', 'hua');
      manager.adjustOrder.mockResolvedValue({
        order: makeOrder({ id: 'o9' }),
        overLimitSpecIds: [],
      });
      await settle();
      save?.click();
      await settle();
      expect(manager.adjustOrder).toHaveBeenCalledWith({
        groupBuyId: 'g1',
        userId: 'u2',
        items: [],
        contact: { platform: ContactPlatform.LINE, handle: 'hua', note: '' },
      });
      expect(navigate).toHaveBeenCalledWith(['/manage/g', 'g1', 'orders', 'o9'], {
        replaceUrl: true,
      });
    });

    it('says the group buy is not there, as there is no order yet', async () => {
      const { el } = await setup({
        orderId: null,
        readError: new ConnectError('not found', Code.NotFound),
      });
      expect(el.querySelector('ui-not-found')?.textContent).toContain('找不到這個團購');
    });

    it('says when the user ID is not found', async () => {
      const { el, favorites, settle } = await setup({ orderId: null });
      favorites.lookupUser.mockResolvedValue(undefined);
      type(el, '[data-testid="lookup-id"]', 'nobody');
      button(el, '查詢').click();
      await settle();
      expect(text(el)).toContain('找不到這位使用者，請確認 ID 是否完整');
    });
  });
});

// VP-03: the manager adjusting an order reads the member's price for what is
// added, and the lines' own prices for what is held.
describe('the prices on the adjust screen', () => {
  const unordered = () =>
    makeOrder({ items: [item('i2', 'm', 1, S.UNORDERED)], user: { id: 'u-mia' } });
  const more = async (t: Awaited<ReturnType<typeof setup>>) => {
    t.el.querySelector<HTMLButtonElement>('[data-spec="m"] button[aria-label^="增加"]')?.click();
    await t.settle();
  };
  const row = (t: Awaited<ReturnType<typeof setup>>) =>
    t.el.querySelector('[data-spec="m"] .un__text .muted')?.textContent;

  it('tags the VIP price only on what will be added', async () => {
    const t = await setup({ order: unordered(), vips: ['u-mia'] });
    expect(row(t)).toBe('NT$320');
    await more(t);
    expect(row(t)).toBe('NT$320，新增 VIP 價 NT$370');
  });

  it('says one price for someone who is not on the list', async () => {
    const t = await setup({ order: unordered(), vips: ['u-other'] });
    await more(t);
    expect(row(t)).toBe('NT$320，新增 NT$390');
    expect(t.el.textContent).not.toContain('VIP');
  });

  for (const [who, listed, vip] of [
    ['a VIP', 'u-mia', true],
    ['anyone else', 'u-other', false],
  ] as const) {
    it(`asks the add-products dialog for ${who}'s prices`, async () => {
      const t = await setup({ order: unordered(), vips: [listed] });
      const open = vi
        .spyOn(TestBed.inject(UiDialog), 'open')
        .mockReturnValue({ closed: of(undefined) } as never);
      Array.from(t.el.querySelectorAll('button'))
        .find((b) => b.textContent?.trim() === '加入其他商品')
        ?.click();
      expect((open.mock.calls[0][1]?.data as AddProductsData).vip).toBe(vip);
    });
  }

  it('shows the load error with a retry when the VIP list cannot be read', async () => {
    const t = await setup({
      order: unordered(),
      vips: ['u-mia'],
      vipError: new ConnectError('down', Code.Unavailable),
    });
    expect(t.el.querySelector('ui-load-error')).not.toBeNull();
    expect(t.el.querySelector('[data-spec="m"]')).toBeNull();
    t.groupBuys.listVips.mockResolvedValue([{ id: 'u-mia' }]);
    Array.from(t.el.querySelectorAll('button'))
      .find((b) => b.textContent?.includes('再試'))
      ?.click();
    await t.settle();
    expect(row(t)).toBe('NT$320');
  });
});

describe('AdjustOrderPageComponent and proposed products', () => {
  async function offered(t: Awaited<ReturnType<typeof setup>>): Promise<string[]> {
    const open = vi
      .spyOn(TestBed.inject(UiDialog), 'open')
      .mockReturnValue({ closed: of(undefined) } as never);
    button(t.el, '加入其他商品').click();
    return (open.mock.calls[0][1]?.data as AddProductsData).products.map((p) => p.id);
  }

  it("offers the order owner's own, so that one taken off can be added back", async () => {
    const t = await setup();
    expect(await offered(t)).toEqual(['p1', 'p2', 'by-u1']);
  });

  it('offers them on a new order once the person is looked up', async () => {
    const t = await setup({ orderId: null });
    t.favorites.lookupUser.mockResolvedValue(
      create(UserRefSchema, { id: 'u2', displayName: '阿華' }),
    );
    type(t.el, '[data-testid="lookup-id"]', 'u2');
    button(t.el, '查詢').click();
    await t.settle();
    expect(await offered(t)).toEqual(['p1', 'p2', 'by-u2']);
  });
});

describe('bundle claims on an adjusted order', () => {
  const claim = (id: string, status: S) =>
    create(OrderItemSchema, {
      id,
      specId: 'a',
      quantity: 1,
      status,
      unitPrice: 220n,
      productName: '公仔',
      specName: 'A 款',
      bundleId: 'b1',
      bundleNumber: 1,
    });
  const claimed = () =>
    makeOrder({
      items: [item('i2', 'm', 1, S.UNORDERED), claim('c1', S.UNORDERED), claim('c2', S.ORDERED)],
    });

  it('lists them read-only, named with their bundle', async () => {
    const t = await setup({ order: claimed() });
    const rows = [...t.el.querySelectorAll('[data-item="c1"], [data-item="c2"]')];
    expect(rows).toHaveLength(2);
    for (const row of rows) {
      expect(row.querySelector('strong')?.textContent?.trim()).toBe('A 款 ×1');
      expect(row.closest('section')?.querySelector('h4')?.textContent).toMatch(/公仔 第 [12] 套/);
      expect(row.querySelector('button, input, ui-stepper')).toBeNull();
    }
    expect(t.el.querySelector('[data-spec="a"]')).toBeNull();
    expect(t.el.querySelector('[data-item="c1"] ui-tag')?.textContent?.trim()).toBe('套組');
  });

  it('points at the bundle block where the two ordinary blocks are empty', async () => {
    const text = (t: { el: HTMLElement }, id: string) =>
      t.el.querySelector(`[data-testid="${id}"]`)?.textContent?.trim();
    const only = await setup({ order: makeOrder({ items: [claim('c1', S.UNORDERED)] }) });
    expect(text(only, 'no-ordered')).toBe('還沒有已下單的明細。套組的在下面「套組的明細」。');
    expect(text(only, 'no-open')).toBe(
      '目前沒有。加入的數量會以現在的時間排下單順序。套組的在下面「套組的明細」。',
    );
    TestBed.resetTestingModule();
    const none = await setup({ order: makeOrder({ items: [] }) });
    expect(text(none, 'no-ordered')).toBe('還沒有已下單的明細。');
    expect(text(none, 'no-open')).toBe('目前沒有。加入的數量會以現在的時間排下單順序。');
  });

  it('offers no 標為失敗 on a claim: a bundle fails as a whole (BD-37)', async () => {
    const t = await setup({ order: claimed() });
    expect(text(t.el.querySelector('[data-item="c2"]'))).not.toContain('標為失敗');
  });

  const boxWith = (settled: boolean) =>
    create(ProductSchema, {
      id: 'box',
      name: '公仔盒',
      bundle: {
        bundles: [{ id: 'b1', number: 1, settled, pieces: [{ specId: 'a', claimed: 2 }] }],
      },
      specs: [{ id: 'a', name: 'A 款', priceFinal: 220n, bundleQuantity: 3 }],
    });
  const inBox = (more: { id: string; fallback?: boolean }[]) =>
    makeOrder({
      items: more.map(({ id, fallback }) =>
        create(OrderItemSchema, {
          ...claim(id, S.UNORDERED),
          productId: 'box',
          bundleFallback: !!fallback,
        }),
      ),
    });

  it('groups the lines of a bundle, two fallen ones of a sub-item apart and marked', async () => {
    const order = inBox([{ id: 'c1' }, { id: 'f1', fallback: true }, { id: 'f2', fallback: true }]);
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => undefined);
    const t = await setup({
      order,
      moreProducts: [boxWith(true)],
      status: LifecycleStatus.OPEN,
    });
    // NG0955 is Angular's warning for two rows under one key.
    expect(warn.mock.calls.flat().join(' ')).not.toContain('NG0955');
    warn.mockRestore();
    const group = must(t.el.querySelector<HTMLElement>('[data-bundle="b1"]'));
    expect(group.querySelector('h4')?.textContent).toBe('公仔 第 1 套');
    expect(
      [...group.querySelectorAll('[data-item]')].map((r) => r.getAttribute('data-item')),
    ).toEqual(['c1', 'f1', 'f2']);
    expect(text(group.querySelector('[data-item="f2"]'))).toContain('歸主人');
    expect(text(group.querySelector('[data-item="c1"]'))).not.toContain('歸主人');
    expect(group.querySelector('ui-stepper')).toBeNull();
    expect(text(group)).toContain('到到貨進度用「移給別人」');
  });

  it('lists the lines of a bundle in the order of the sub-items', async () => {
    const line = (id: string, specId: string) =>
      create(OrderItemSchema, { ...claim(id, S.UNORDERED), productId: 'box', specId });
    const product = create(ProductSchema, {
      id: 'box',
      name: '公仔盒',
      bundle: boxWith(false).bundle,
      specs: ['a', 'b', 'c'].map((id) => ({ id, name: `${id} 款`, priceFinal: 220n })),
    });
    const t = await setup({
      order: makeOrder({ items: [line('c1', 'c'), line('a1', 'a'), line('b1', 'b')] }),
      moreProducts: [product],
      status: LifecycleStatus.OPEN,
    });
    expect(
      [...t.el.querySelectorAll('[data-bundle="b1"] [data-item]')].map((r) =>
        r.getAttribute('data-item'),
      ),
    ).toEqual(['a1', 'b1', 'c1']);
  });

  it('changes a claim before the bundle settles, naming the bundle, up to what is free', async () => {
    const t = await setup({
      order: inBox([{ id: 'c1' }]),
      moreProducts: [boxWith(false)],
      status: LifecycleStatus.OPEN,
    });
    const group = must(t.el.querySelector<HTMLElement>('[data-bundle="b1"]'));
    const buttons = group.querySelectorAll<HTMLButtonElement>('ui-stepper button');
    buttons[buttons.length - 1].click();
    await t.settle();
    expect(buttons[buttons.length - 1].disabled).toBe(true);
    expect(text(group.querySelector('strong'))).toContain('×2');
    must(t.el.querySelector<HTMLButtonElement>('[data-testid="save-order"]')).click();
    await t.settle();
    expect(t.manager.adjustOrder.mock.calls[0][0].items).toEqual([
      expect.objectContaining({ specId: 'a', bundleId: 'b1', quantity: 2 }),
    ]);
  });

  it('leaves bundle products out of 加入其他商品', async () => {
    const box = create(ProductSchema, {
      id: 'box',
      name: '公仔盒',
      bundle: {},
      specs: [{ id: 'a', name: 'A 款', priceFinal: 220n, bundleQuantity: 1 }],
    });
    const t = await setup({ order: claimed(), moreProducts: [box] });
    button(t.el, '加入其他商品').click();
    await t.settle();
    expect(overlay().textContent).toContain('HEATTECH');
    expect(overlay().textContent).not.toContain('公仔盒');
  });

  it('saves a change to the ordinary lines without them', async () => {
    const t = await setup({ order: claimed() });
    const plus = t.el.querySelector<HTMLButtonElement>(
      '[data-spec="m"] button[aria-label^="增加"]',
    );
    plus?.click();
    await t.settle();
    t.el.querySelector<HTMLButtonElement>('[data-testid="save-order"]')?.click();
    await t.settle();
    const sent = t.manager.adjustOrder.mock.calls[0][0].items;
    expect(sent.map((i: { specId: string; quantity: number }) => [i.specId, i.quantity])).toEqual([
      ['m', 2],
    ]);
  });
});
