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

async function setup(
  gb = groupBuy(),
  costs = [ABSORBED, PREVIEW, CONFIRMED],
  products: { bundle?: { bundles: object[] } }[] = [],
) {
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
    getGroupBuy: vi.fn().mockResolvedValue({ groupBuy: gb, products }),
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

/** The sheet of one cost. */
const row = (el: HTMLElement, id: string) => el.querySelector(`[data-cost="${id}"]`) as HTMLElement;

/** The four choices of how a cost is shared. */
const hows = (el: HTMLElement, id: string) =>
  Array.from(
    row(el, id).querySelectorAll<HTMLButtonElement>('[role="group"] button[aria-pressed]'),
  );
const chosen = (el: HTMLElement, id: string) =>
  hows(el, id)
    .filter((b) => b.getAttribute('aria-pressed') === 'true')
    .map(text);
/** The buttons of a cost other than the choice of how to share. */
const acts = (el: HTMLElement, id: string) =>
  Array.from(row(el, id).querySelectorAll('button:not([aria-pressed])')).map(text);

afterEach(() => {
  document.querySelectorAll('.cdk-overlay-container > *').forEach((n) => n.remove());
});

/** The element a test relies on; fails the test where there is none. */
function must<T>(found: T | null | undefined): T {
  if (found === null || found === undefined) throw new Error('not found');
  return found;
}

describe('CostsPageComponent', () => {
  it('offers 編輯 (with 刪除 inside) until a share is confirmed, then only 取消分攤 (CO-05)', async () => {
    const { el, settle } = await setup();
    expect(acts(el, 'c-abs')).toEqual(['編輯']);
    expect(acts(el, 'c-pre')).toEqual(['確定分攤', '編輯']);
    expect(acts(el, 'c-con')).toEqual(['取消分攤']);
    // 刪除 is inside 編輯, so a confirmed cost has no way to it.
    button(row(el, 'c-abs'), '編輯').click();
    await settle();
    expect(button(overlay(), '刪除這筆費用').disabled).toBe(false);
    expect(text(row(el, 'c-abs'))).toContain('¥1,800');
    expect(text(row(el, 'c-abs'))).toContain('主辦人吸收');
    expect(text(row(el, 'c-pre'))).toContain('預估中');
    expect(text(row(el, 'c-con'))).toContain('已確定分攤');
    // A confirmed cost's sharing cannot change.
    expect(hows(el, 'c-con').map((b) => b.disabled)).toEqual([true, true, true, true]);
    expect(hows(el, 'c-abs').map((b) => b.disabled)).toEqual([false, false, false, false]);
    expect(text(el)).toContain('自取 0、店到店 60');
  });

  it('reads confirmed shares from ListCosts and estimates from PreviewCostShare only', async () => {
    const { el, manager } = await setup();
    expect(manager.previewCostShare).toHaveBeenCalledTimes(1);
    expect(manager.previewCostShare).toHaveBeenCalledWith('c-pre');
    const confirmed = el.querySelector('[data-confirmed="c-con"]');
    expect(text(confirmed?.querySelector('caption'))).toBe('關稅 NT$1,950 的分攤');
    const cells = (tr: Element) => Array.from(tr.children).map(text).join(' ');
    expect(Array.from(confirmed?.querySelectorAll('tbody tr') ?? []).map(cells)).toEqual([
      '小明 85',
      '阿華 1,866',
    ]);
    // The total is confirmed_shares_total, not the cost.
    expect(text(confirmed?.querySelector('[data-testid="confirmed-total"]'))).toBe('1,951');
    const preview = el.querySelector('[data-preview="c-pre"]');
    expect(text(preview?.querySelector('caption'))).toBe('國際運費 NT$3,200 的預估分攤');
    expect(text(preview?.querySelector('tfoot th'))).toBe('2 人合計');
    expect(text(row(el, 'c-pre'))).toContain('預估中');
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

  it('locks the pricing mode once a bundle was opened, and says why (BD-04)', async () => {
    const { el } = await setup(groupBuy(), [], [{ bundle: { bundles: [{}] } }]);
    const mode = must(el.querySelector<HTMLSelectElement>('[data-testid="pricing-mode"]'));
    expect(mode.disabled).toBe(true);
    const why = mode.getAttribute('aria-describedby');
    expect(text(el.querySelector(`#${why}`))).toBe('已經開過套，不能改計價方式與幣別');
    TestBed.resetTestingModule();
    const unopened = await setup(groupBuy(), [], [{ bundle: { bundles: [] } }]);
    expect(
      unopened.el.querySelector<HTMLSelectElement>('[data-testid="pricing-mode"]')?.disabled,
    ).toBe(false);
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

  it('sends full-width rates as plain ASCII text', async () => {
    const { el, groupBuys, settle } = await setup();
    type(el, '[data-testid="pricing-rate"]', '０．２１５');
    type(el, '[data-testid="pricing-actual"]', '０．２２');
    await settle();
    button(el, '儲存').click();
    await settle();
    const settings = groupBuys.updateGroupBuy.mock.calls[0][1];
    expect(settings).toMatchObject({ exchangeRate: '0.215', actualExchangeRate: '0.22' });
  });

  it('does not see the saved rate typed again in full-width as an unsaved change', async () => {
    const { el, settle } = await setup(groupBuy({ orderCount: 3 }));
    const reprice = button(el, '以目前匯率重新計價所有訂單') as HTMLButtonElement;
    type(el, '[data-testid="pricing-rate"]', '０．２０５');
    await settle();
    expect(reprice.disabled).toBe(false);
    expect(el.querySelector('[data-testid="save-first"]')).toBeNull();
  });

  it('refuses a rate with a comma and sends nothing', async () => {
    const { el, groupBuys, settle } = await setup();
    type(el, '[data-testid="pricing-rate"]', '0,215');
    await settle();
    button(el, '儲存').click();
    await settle();
    expect(groupBuys.updateGroupBuy).not.toHaveBeenCalled();
    expect(text(el)).toContain('匯率最多六位小數，要大於 0');
  });

  it('shows how each cost is shared, 不分攤 first', async () => {
    const { el } = await setup();
    expect(hows(el, 'c-abs').map(text)).toEqual([
      '不分攤',
      '按商品金額比例',
      '按人頭平分',
      '按件數',
    ]);
    expect(chosen(el, 'c-abs')).toEqual(['不分攤']);
    expect(chosen(el, 'c-pre')).toEqual(['按商品金額比例']);
    expect(text(row(el, 'c-abs'))).toContain('新增的費用預設不分攤，不影響任何人的應付金額。');
    expect(text(row(el, 'c-pre'))).not.toContain('新增的費用預設不分攤');
  });

  it('saves the choice of how to share at once and then previews the estimate', async () => {
    const { el, manager, settle } = await setup();
    manager.updateCost.mockResolvedValue({
      cost: create(CostSchema, { ...ABSORBED, shared: true }),
    });
    manager.previewCostShare.mockClear();
    button(row(el, 'c-abs'), '按商品金額比例').click();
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

  it('saves another way of sharing, and 不分攤 keeps the way for later', async () => {
    const { el, manager, settle } = await setup();
    manager.updateCost.mockResolvedValue({
      cost: create(CostSchema, { ...PREVIEW, splitMethod: SplitMethod.PER_HEAD }),
    });
    button(row(el, 'c-pre'), '按人頭平分').click();
    await settle();
    expect(manager.updateCost).toHaveBeenLastCalledWith(
      'c-pre',
      expect.objectContaining({ shared: true, splitMethod: SplitMethod.PER_HEAD }),
    );
    expect(chosen(el, 'c-pre')).toEqual(['按人頭平分']);
    manager.updateCost.mockResolvedValue({
      cost: create(CostSchema, { ...PREVIEW, shared: false, splitMethod: SplitMethod.PER_HEAD }),
    });
    button(row(el, 'c-pre'), '不分攤').click();
    await settle();
    expect(manager.updateCost).toHaveBeenLastCalledWith(
      'c-pre',
      expect.objectContaining({ shared: false, splitMethod: SplitMethod.PER_HEAD }),
    );
    expect(chosen(el, 'c-pre')).toEqual(['不分攤']);
    expect(el.querySelector('[data-preview="c-pre"]')).toBeNull();
  });

  it('puts the switch back and says why when saving it fails', async () => {
    const { el, manager, settle } = await setup();
    manager.updateCost.mockRejectedValue(new ConnectError('不能改', Code.FailedPrecondition));
    button(row(el, 'c-abs'), '按件數').click();
    await settle();
    expect(chosen(el, 'c-abs')).toEqual(['不分攤']);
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
    // 刪除 is inside 編輯: the form closes and the question comes before anything is deleted.
    button(row(el, 'c-abs'), '編輯').click();
    await settle();
    button(overlay(), '刪除這筆費用').click();
    await settle();
    expect(manager.deleteCost).not.toHaveBeenCalled();
    expect(text(overlay())).toContain('刪除「海外運送」？');
    button(overlay(), '刪除').click();
    await settle();
    expect(manager.deleteCost).toHaveBeenCalledWith('c-abs');
  });

  it('picks how a cost is shared in the form with the same four-way switch as the list', async () => {
    const { el, manager, settle } = await setup();
    const how = () => overlay().querySelector('ui-segmented') as HTMLElement;
    const pressed = () =>
      Array.from(how().querySelectorAll('button'))
        .filter((b) => b.getAttribute('aria-pressed') === 'true')
        .map(text);
    button(el, '新增費用').click();
    await settle();
    expect(Array.from(how().querySelectorAll('button')).map(text)).toEqual([
      '不分攤',
      '按商品金額比例',
      '按人頭平分',
      '按件數',
    ]);
    // A new cost is not shared (CO-01); the check box and the select are gone.
    expect(pressed()).toEqual(['不分攤']);
    expect(overlay().querySelector('input[type="checkbox"]')).toBeNull();
    expect(overlay().querySelector('[data-testid="cost-split"]')).toBeNull();
    const kind = overlay().querySelector<HTMLSelectElement>('[data-testid="cost-kind"]');
    if (!kind) throw new Error('no kind');
    kind.selectedIndex = 3;
    kind.dispatchEvent(new Event('change'));
    type(overlay(), '[data-testid="cost-name"]', '關稅');
    type(overlay(), '[data-testid="cost-amount"]', '1950');
    button(how(), '按人頭平分').click();
    await settle();
    expect(pressed()).toEqual(['按人頭平分']);
    button(overlay(), '新增').click();
    await settle();
    expect(manager.addCost).toHaveBeenCalledWith({
      groupBuyId: 'g1',
      cost: expect.objectContaining({ shared: true, splitMethod: SplitMethod.PER_HEAD }),
    });

    // Editing shows the saved way; 不分攤 turns sharing off and keeps the way it had.
    manager.updateCost.mockResolvedValue({ cost: PREVIEW });
    button(row(el, 'c-pre'), '編輯').click();
    await settle();
    expect(pressed()).toEqual(['按商品金額比例']);
    button(how(), '不分攤').click();
    await settle();
    button(overlay(), '儲存').click();
    await settle();
    expect(manager.updateCost).toHaveBeenCalledWith(
      'c-pre',
      expect.objectContaining({ shared: false, splitMethod: SplitMethod.BY_AMOUNT }),
    );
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

  it('shows the proxy fee totals of a re-price and names the change column for what it is', async () => {
    const { el, manager, settle } = await setup();
    manager.repriceOrders.mockResolvedValue({
      rows: [create(RepriceRowSchema, { orderId: 'o1', payableChange: 112n })],
      oldGoodsTotal: 5566n,
      newGoodsTotal: 5566n,
      oldProxyFeeTotal: 164n,
      newProxyFeeTotal: 276n,
    });
    button(el, '以目前匯率重新計價所有訂單').click();
    await settle();
    expect(text(overlay().querySelector('[data-testid="reprice-fees"]'))).toBe('164 → 276');
    expect(overlay().querySelector('.stats')?.textContent).toContain('代購費合計');
    const heads = [...overlay().querySelectorAll('thead th')].map((h) => text(h));
    expect(heads).toContain('應付變動');
    expect(heads).not.toContain('商品金額變動');
    expect(text(overlay().querySelector('td[data-label="應付變動"]'))).toBe('+112');
  });

  it.each([
    [0n, 280n, '0 → 280'],
    [280n, 0n, '280 → 0'],
  ])('shows the fee totals when one side is nothing (%s → %s)', async (before, after, shown) => {
    const { el, manager, settle } = await setup();
    manager.repriceOrders.mockResolvedValue({
      rows: [create(RepriceRowSchema, { orderId: 'o1' })],
      oldGoodsTotal: 5566n,
      newGoodsTotal: 5566n,
      oldProxyFeeTotal: before,
      newProxyFeeTotal: after,
    });
    button(el, '以目前匯率重新計價所有訂單').click();
    await settle();
    expect(text(overlay().querySelector('[data-testid="reprice-fees"]'))).toBe(shown);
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

  it('gives the profit in one line at the top, which leads to the profit sheet', async () => {
    const { el } = await setup();
    const peek = el.querySelector<HTMLButtonElement>('[data-testid="profit-peek"]');
    expect(text(peek)).toBe('獲利試算NT$340收入 23,050，成本 22,710。有 1 筆費用還在預估看明細');
    const sheet = el.querySelector<HTMLElement>('ui-sheet.profit');
    if (!sheet) throw new Error('no profit sheet');
    sheet.scrollIntoView = vi.fn();
    peek?.click();
    expect(sheet.scrollIntoView).toHaveBeenCalled();
    expect(document.activeElement).toBe(sheet);
  });

  it('says nothing about estimates in that line when no cost is waiting', async () => {
    const { el } = await setup(groupBuy(), [ABSORBED, CONFIRMED]);
    expect(text(el.querySelector('[data-testid="profit-peek"]'))).toBe(
      '獲利試算NT$340收入 23,050，成本 22,710。看明細',
    );
  });

  it('keeps pricing folded with what is set now, and opens it when a rate is refused', async () => {
    const { el, settle } = await setup();
    const fold = Array.from(el.querySelectorAll('details')).find((d) =>
      text(d.querySelector('summary')).startsWith('計價與匯率'),
    );
    if (!fold) throw new Error('no pricing fold');
    expect(text(fold.querySelector('summary'))).toBe(
      '計價與匯率逐項定價。報價匯率 0.205，還沒填實際結匯匯率',
    );
    expect(fold.open).toBe(false);
    type(el, '[data-testid="pricing-rate"]', '0');
    await settle();
    button(el, '儲存').click();
    await settle();
    expect(fold.open).toBe(true);
  });

  it('has no re-pricing under whole-order pricing (A-10)', async () => {
    const { el } = await setup(groupBuy({ mode: PricingMode.WHOLE_ORDER }));
    expect(text(el)).not.toContain('以目前匯率重新計價所有訂單');
  });

  // CO-10: bills come in after archiving; pricing and rates are settings and stay shut.
  it('keeps costs open on an archived group buy, and locks pricing', async () => {
    const { el } = await setup(groupBuy({ status: LifecycleStatus.ARCHIVED }));
    expect(text(el)).toContain('團購已封存，匯率與計價不能再改。費用與分攤仍然可以改。');
    expect(button(el, '新增費用').disabled).toBe(false);
    expect(acts(el, 'c-abs')).toEqual(['編輯']);
    expect(acts(el, 'c-pre')).toEqual(['確定分攤', '編輯']);
    expect(acts(el, 'c-con')).toEqual(['取消分攤']);
    expect(hows(el, 'c-abs').every((b) => !b.disabled)).toBe(true);
    expect(button(el, '確定分攤').disabled).toBe(false);
    expect(el.querySelector<HTMLInputElement>('[data-testid="pricing-rate"]')?.disabled).toBe(true);
    expect(button(el, '以目前匯率重新計價所有訂單').disabled).toBe(true);
  });
});
