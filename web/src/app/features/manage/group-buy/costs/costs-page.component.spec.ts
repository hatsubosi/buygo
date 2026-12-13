import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { timestampNow } from '@bufbuild/protobuf/wkt';
import { Code, ConnectError } from '@connectrpc/connect';
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  ContactPlatform,
  LifecycleStatus,
  OrganizerContactVisibility,
  OrganizerContactsSchema,
  UserRefSchema,
} from '../../../../core/api/gen/buygo/v1/common_pb';
import {
  CostKind,
  CostSchema,
  CostShareSchema,
  GetProfitSummaryResponseSchema,
  GroupBuySchema,
  GroupBuySettingsSchema,
  PickupOptionSchema,
  PickupType,
  PricingMode,
  RepriceRowSchema,
  SplitMethod,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { GroupBuyService } from '../../../../core/groupbuy/groupbuy.service';
import { ManagerService } from '../../../../core/manager/manager.service';
import { UiToastService } from '../../../../shared/ui/toast/toast.service';
import { CostsPageComponent } from './costs-page.component';

const share = (name: string, amount: bigint) =>
  create(CostShareSchema, { user: create(UserRefSchema, { displayName: name }), amount });

const ABSORBED = create(CostSchema, {
  id: 'c-abs',
  kind: CostKind.OVERSEAS_SHIPPING,
  name: '海外運送',
  amount: '1800',
  currency: 'JPY',
  amountTwd: 360n,
});
const PREVIEW = create(CostSchema, {
  id: 'c-pre',
  kind: CostKind.INTERNATIONAL_SHIPPING,
  name: '國際運費',
  amount: '3200',
  currency: 'TWD',
  shared: true,
  splitMethod: SplitMethod.BY_AMOUNT,
  amountTwd: 3200n,
});
const CONFIRMED = create(CostSchema, {
  id: 'c-con',
  kind: CostKind.CUSTOMS,
  name: '關稅',
  amount: '1950',
  currency: 'TWD',
  shared: true,
  splitMethod: SplitMethod.BY_AMOUNT,
  shareConfirmedAt: timestampNow(),
  amountTwd: 1950n,
  confirmedShares: [share('小明', 85n), share('阿華', 1866n)],
  confirmedSharesTotal: 1951n,
});

function groupBuy(
  extra: { orderCount?: number; mode?: PricingMode; status?: LifecycleStatus } = {},
) {
  return create(GroupBuySchema, {
    id: 'g1',
    effectiveStatus: extra.status ?? LifecycleStatus.CLOSED,
    orderCount: extra.orderCount ?? 0,
    settings: create(GroupBuySettingsSchema, {
      title: '大阪',
      sourceCurrency: 'JPY',
      exchangeRate: '0.205',
      actualExchangeRate: '',
      pricingMode: extra.mode ?? PricingMode.PER_ITEM,
      noticeText: '注意',
      organizerContacts: create(OrganizerContactsSchema, {
        visibility: OrganizerContactVisibility.EVERYONE,
        contacts: [{ label: '小安', platform: ContactPlatform.LINE, handle: 'an_buygo' }],
      }),
      pickupOptions: [
        create(PickupOptionSchema, { type: PickupType.SELF, fee: 0n }),
        create(PickupOptionSchema, { type: PickupType.STORE, fee: 60n }),
      ],
    }),
  });
}

async function setup(gb = groupBuy(), costs = [ABSORBED, PREVIEW, CONFIRMED]) {
  const manager = {
    reopenFrame: vi.fn(),
    groupBuy: signal(gb),
    showGroupBuy: vi.fn(),
    listCosts: vi.fn().mockResolvedValue({ costs }),
    previewCostShare: vi.fn().mockResolvedValue({
      amountTwd: 3200n,
      shares: [share('小明', 140n), share('阿華', 3061n)],
      sharesTotal: 3201n,
    }),
    getProfitSummary: vi.fn().mockResolvedValue(
      create(GetProfitSummaryResponseSchema, {
        goodsRevenue: 21100n,
        revenue: 23050n,
        goodsCost: 17200n,
        cost: 22710n,
        profit: 340n,
        rateUsed: '0.205',
        usedQuoteRate: true,
      }),
    ),
    addCost: vi.fn().mockResolvedValue({ cost: ABSORBED }),
    updateCost: vi.fn(),
    deleteCost: vi.fn().mockResolvedValue({}),
    confirmCostShare: vi.fn().mockResolvedValue({ cost: CONFIRMED, shares: [] }),
    unconfirmCostShare: vi.fn().mockResolvedValue({ cost: PREVIEW }),
    repriceOrders: vi.fn(),
  };
  const groupBuys = {
    getGroupBuy: vi.fn().mockResolvedValue({ groupBuy: gb, products: [] }),
    updateGroupBuy: vi
      .fn()
      .mockImplementation((_id, settings) =>
        Promise.resolve(create(GroupBuySchema, { ...gb, settings })),
      ),
  };
  const toast = { show: vi.fn() };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: ManagerService, useValue: manager },
      { provide: GroupBuyService, useValue: groupBuys },
      { provide: UiToastService, useValue: toast },
      {
        provide: ActivatedRoute,
        useValue: { snapshot: { pathFromRoot: [{ paramMap: convertToParamMap({ id: 'g1' }) }] } },
      },
    ],
  });
  const fixture = TestBed.createComponent(CostsPageComponent);
  const el = fixture.nativeElement as HTMLElement;
  const settle = async () => {
    fixture.detectChanges();
    await fixture.whenStable();
    await new Promise((r) => setTimeout(r));
    fixture.detectChanges();
  };
  await settle();
  return { fixture, el, manager, groupBuys, toast, settle };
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

const row = (el: HTMLElement, id: string) =>
  el.querySelector(`tr[data-cost="${id}"]`) as HTMLElement;

afterEach(() => {
  document.querySelectorAll('.cdk-overlay-container > *').forEach((n) => n.remove());
});

describe('CostsPageComponent', () => {
  it('offers 編輯 and 刪除 until a share is confirmed, then only 取消分攤 (CO-05)', async () => {
    const { el } = await setup();
    const acts = (id: string) =>
      Array.from(row(el, id).querySelectorAll('.acts button')).map((b) => text(b));
    expect(acts('c-abs')).toEqual(['編輯', '刪除']);
    expect(acts('c-pre')).toEqual(['編輯', '刪除']);
    expect(acts('c-con')).toEqual(['取消分攤']);
    expect(text(row(el, 'c-abs'))).toContain('¥1,800');
    expect(text(row(el, 'c-abs'))).toContain('主辦人吸收');
    expect(text(row(el, 'c-pre'))).toContain('預估中');
    expect(text(row(el, 'c-con'))).toContain('已確定分攤');
    // A confirmed cost's switch and method cannot change.
    expect(row(el, 'c-con').querySelector<HTMLInputElement>('input')?.disabled).toBe(true);
    expect(row(el, 'c-con').querySelector<HTMLSelectElement>('select')?.disabled).toBe(true);
    expect(text(el)).toContain('自取 0、店到店 60');
  });

  it('reads confirmed shares from ListCosts and estimates from PreviewCostShare only', async () => {
    const { el, manager } = await setup();
    expect(manager.previewCostShare).toHaveBeenCalledTimes(1);
    expect(manager.previewCostShare).toHaveBeenCalledWith('c-pre');
    const confirmed = el.querySelector('[data-confirmed="c-con"]');
    expect(text(confirmed?.querySelector('h2'))).toBe('關稅 NT$1,950 的分攤');
    const cells = (tr: Element) => Array.from(tr.children).map(text).join(' ');
    expect(Array.from(confirmed?.querySelectorAll('tbody tr') ?? []).map(cells)).toEqual([
      '小明 85',
      '阿華 1,866',
    ]);
    // The total is confirmed_shares_total, not the cost.
    expect(text(confirmed?.querySelector('[data-testid="confirmed-total"]'))).toBe('1,951');
    const preview = el.querySelector('[data-preview="c-pre"]');
    expect(text(preview?.querySelector('h2'))).toBe('國際運費 NT$3,200 的預估分攤');
    expect(text(preview)).toContain('預估中');
    expect(text(preview?.querySelector('[data-testid="preview-total"]'))).toBe('約 3,201');
    expect(el.querySelector('[data-preview="c-abs"]')).toBeNull();
  });

  it('shows the profit with the rate it used', async () => {
    const { el } = await setup();
    expect(text(el.querySelector('[data-testid="profit"]'))).toBe('NT$340');
    expect(text(el)).toContain('商品（依 0.205）');
    expect(text(el.querySelector('[data-testid="rate-note"]'))).toBe(
      '還沒填實際結匯匯率，暫用報價匯率',
    );
  });

  it('saves the whole settings with only the three pricing fields replaced', async () => {
    const { el, groupBuys, settle } = await setup();
    type(el, '[data-testid="pricing-rate"]', '0.21');
    type(el, '[data-testid="pricing-actual"]', '0.2');
    await settle();
    button(el, '儲存').click();
    await settle();
    const [id, settings] = groupBuys.updateGroupBuy.mock.calls[0];
    expect(id).toBe('g1');
    expect(settings).toMatchObject({
      title: '大阪',
      noticeText: '注意',
      sourceCurrency: 'JPY',
      pricingMode: PricingMode.PER_ITEM,
      exchangeRate: '0.21',
      actualExchangeRate: '0.2',
    });
    expect(settings.pickupOptions).toHaveLength(2);
  });

  it('sends the organizer contacts back as they were, so saving the pricing keeps them', async () => {
    const { el, groupBuys, settle } = await setup();
    type(el, '[data-testid="pricing-rate"]', '0.21');
    await settle();
    button(el, '儲存').click();
    await settle();
    const settings = groupBuys.updateGroupBuy.mock.calls[0][1];
    expect(settings.organizerContacts?.visibility).toBe(OrganizerContactVisibility.EVERYONE);
    expect(
      settings.organizerContacts?.contacts.map(
        (c: { label: string; platform: ContactPlatform; handle: string }) => [
          c.label,
          c.platform,
          c.handle,
        ],
      ),
    ).toEqual([['小安', ContactPlatform.LINE, 'an_buygo']]);
  });

  it('locks the pricing mode once anyone has ordered (GB-17)', async () => {
    const { el } = await setup(groupBuy({ orderCount: 3 }));
    expect(el.querySelector<HTMLSelectElement>('[data-testid="pricing-mode"]')?.disabled).toBe(
      true,
    );
    expect(text(el)).toContain('已經有人下單，計價方式不能改');
  });

  it('shows the server message when switching to whole-order pricing is refused (PR-12)', async () => {
    const { el, groupBuys, settle } = await setup();
    groupBuys.updateGroupBuy.mockRejectedValue(
      new ConnectError('這些商品有自己的匯率或進位：HEATTECH', Code.FailedPrecondition),
    );
    const mode = el.querySelector<HTMLSelectElement>('[data-testid="pricing-mode"]');
    if (!mode) throw new Error('no mode');
    expect(mode.disabled).toBe(false);
    expect(text(el)).not.toContain('已經有人下單');
    mode.selectedIndex = 1;
    mode.dispatchEvent(new Event('change'));
    await settle();
    button(el, '儲存').click();
    await settle();
    expect(text(el.querySelector('.pricing [role="alert"]'))).toContain('HEATTECH');
  });

  it('refuses a bad rate before sending', async () => {
    const { el, groupBuys, settle } = await setup();
    type(el, '[data-testid="pricing-rate"]', '0');
    await settle();
    button(el, '儲存').click();
    await settle();
    expect(groupBuys.updateGroupBuy).not.toHaveBeenCalled();
    expect(text(el)).toContain('匯率最多六位小數，要大於 0');
  });

  it('saves the 分攤 switch at once and then previews the estimate', async () => {
    const { el, manager, settle } = await setup();
    manager.updateCost.mockResolvedValue({
      cost: create(CostSchema, { ...ABSORBED, shared: true }),
    });
    manager.previewCostShare.mockClear();
    row(el, 'c-abs').querySelector<HTMLInputElement>('input[type="checkbox"]')?.click();
    await settle();
    expect(manager.updateCost).toHaveBeenCalledWith('c-abs', {
      kind: CostKind.OVERSEAS_SHIPPING,
      name: '海外運送',
      amount: '1800',
      currency: 'JPY',
      shared: true,
      splitMethod: SplitMethod.BY_AMOUNT,
    });
    expect(manager.previewCostShare).toHaveBeenCalledWith('c-abs');
    expect(el.querySelector('[data-preview="c-abs"]')).not.toBeNull();
  });

  it('puts the switch back and says why when saving it fails', async () => {
    const { el, manager, settle } = await setup();
    manager.updateCost.mockRejectedValue(new ConnectError('不能改', Code.FailedPrecondition));
    const box = row(el, 'c-abs').querySelector<HTMLInputElement>('input[type="checkbox"]');
    box?.click();
    await settle();
    expect(box?.checked).toBe(false);
    expect(text(el)).toContain('「海外運送」：不能改');
  });

  it('asks once more before 確定分攤', async () => {
    const { el, manager, toast, settle } = await setup();
    button(el.querySelector('[data-preview="c-pre"]') as HTMLElement, '確定分攤').click();
    await settle();
    expect(text(overlay())).toContain('確定「國際運費」的分攤？');
    expect(manager.confirmCostShare).not.toHaveBeenCalled();
    button(overlay(), '確定分攤').click();
    await settle();
    expect(manager.confirmCostShare).toHaveBeenCalledWith('c-pre');
    expect(toast.show).toHaveBeenCalledWith('已確定「國際運費」的分攤');
    expect(manager.listCosts).toHaveBeenCalledTimes(2);
  });

  it('cancels a confirmed share after asking', async () => {
    const { el, manager, settle } = await setup();
    button(row(el, 'c-con'), '取消分攤').click();
    await settle();
    button(overlay(), '取消分攤').click();
    await settle();
    expect(manager.unconfirmCostShare).toHaveBeenCalledWith('c-con');
  });

  it('adds a cost from the dialog and deletes one after asking', async () => {
    const { el, manager, settle } = await setup();
    button(el, '新增費用').click();
    await settle();
    const kind = overlay().querySelector<HTMLSelectElement>('[data-testid="cost-kind"]');
    if (!kind) throw new Error('no kind');
    kind.selectedIndex = 3; // 請選擇, 海外運送, 國際運費, 關稅
    kind.dispatchEvent(new Event('change'));
    type(overlay(), '[data-testid="cost-name"]', '關稅');
    type(overlay(), '[data-testid="cost-amount"]', '1950');
    await settle();
    button(overlay(), '新增').click();
    await settle();
    expect(manager.addCost).toHaveBeenCalledWith({
      groupBuyId: 'g1',
      cost: {
        kind: CostKind.CUSTOMS,
        name: '關稅',
        amount: '1950',
        currency: 'TWD',
        shared: false,
        splitMethod: SplitMethod.BY_AMOUNT,
      },
    });
    button(row(el, 'c-abs'), '刪除').click();
    await settle();
    button(overlay(), '刪除').click();
    await settle();
    expect(manager.deleteCost).toHaveBeenCalledWith('c-abs');
  });

  it('edits a cost with the same form, prefilled', async () => {
    const { el, manager, settle } = await setup();
    manager.updateCost.mockResolvedValue({ cost: PREVIEW });
    button(row(el, 'c-pre'), '編輯').click();
    await settle();
    expect(overlay().querySelector<HTMLInputElement>('[data-testid="cost-name"]')?.value).toBe(
      '國際運費',
    );
    type(overlay(), '[data-testid="cost-amount"]', '3300');
    await settle();
    button(overlay(), '儲存').click();
    await settle();
    expect(manager.updateCost).toHaveBeenCalledWith(
      'c-pre',
      expect.objectContaining({ amount: '3300', shared: true }),
    );
  });

  it('previews re-pricing first and applies it only on 確認', async () => {
    const { el, manager, settle } = await setup();
    manager.repriceOrders.mockResolvedValue({
      rows: [
        create(RepriceRowSchema, { orderId: 'o1', newDifference: 45n, pendingAmount: 860n }),
        create(RepriceRowSchema, { orderId: 'o2', newDifference: -60n }),
      ],
      oldGoodsTotal: 21100n,
      newGoodsTotal: 20150n,
    });
    button(el, '以目前匯率重新計價所有訂單').click();
    await settle();
    expect(manager.repriceOrders).toHaveBeenCalledWith('g1', true);
    expect(text(overlay().querySelector('[data-testid="reprice-totals"]'))).toBe('21,100 → 20,150');
    expect(text(overlay())).toContain('把所有訂單改用報價匯率 0.205');
    expect(text(overlay().querySelector('.ui-dialog__eyebrow'))).toBe('大阪・重新計價預覽');
    expect(text(overlay())).toContain('另有 860 待確認');
    overlay().querySelector<HTMLButtonElement>('[data-testid="reprice-apply"]')?.click();
    await settle();
    expect(manager.repriceOrders).toHaveBeenLastCalledWith('g1', false);
  });

  it('does not re-price with a rate that is typed but not saved', async () => {
    // With orders the pricing mode is locked: a disabled field is not a change.
    const { el, manager, settle } = await setup(groupBuy({ orderCount: 3 }));
    const reprice = button(el, '以目前匯率重新計價所有訂單') as HTMLButtonElement;
    expect(reprice.disabled).toBe(false);
    expect(el.querySelector('[data-testid="save-first"]')).toBeNull();
    type(el, '[data-testid="pricing-rate"]', '0.21');
    await settle();
    expect(reprice.disabled).toBe(true);
    expect(text(el.querySelector('[data-testid="save-first"]'))).toBe('先儲存匯率再重新計價');
    reprice.click();
    expect(manager.repriceOrders).not.toHaveBeenCalled();
    type(el, '[data-testid="pricing-rate"]', '0.205');
    await settle();
    expect(reprice.disabled).toBe(false);
  });

  it('has no re-pricing under whole-order pricing (A-10)', async () => {
    const { el } = await setup(groupBuy({ mode: PricingMode.WHOLE_ORDER }));
    expect(text(el)).not.toContain('以目前匯率重新計價所有訂單');
  });

  it('is read-only on an archived group buy', async () => {
    const { el } = await setup(groupBuy({ status: LifecycleStatus.ARCHIVED }));
    expect(text(el)).toContain('團購已封存，費用與計價只能查看。');
    expect(button(el, '新增費用').disabled).toBe(true);
    expect(el.querySelectorAll('.acts button')).toHaveLength(0);
    expect(el.querySelector<HTMLInputElement>('[data-testid="pricing-rate"]')?.disabled).toBe(true);
    expect(button(el, '確定分攤').disabled).toBe(true);
  });
});
