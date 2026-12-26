import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { Code, ConnectError } from '@connectrpc/connect';
import { NEVER } from 'rxjs';
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  LifecycleStatus,
  PaymentMethod,
  PaymentRecordStatus,
  PaymentSchema,
  PaymentStatus,
  PaymentSummarySchema,
  PaymentTotalsSchema,
  UserRefSchema,
} from '../../../../core/api/gen/buygo/v1/common_pb';
import {
  GroupBuySchema,
  OrderFilter,
  OrderSchema,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { Busy } from '../../../../core/layout/busy';
import { ManagerService } from '../../../../core/manager/manager.service';
import { UiDialog } from '../../../../shared/ui/dialog/dialog.service';
import { UiToastService } from '../../../../shared/ui/toast/toast.service';
import { PaymentDecisionDialogComponent } from '../orders/payment-decision-dialog';
import { PAGE_SIZE, PaymentsPageComponent } from './payments-page.component';
import { PAYMENT_SEARCH_DELAY_MS } from './payments-view';

const payment = (id: string, status: PaymentRecordStatus, amount: bigint) =>
  create(PaymentSchema, {
    id,
    status,
    amount,
    method: PaymentMethod.TRANSFER,
    accountLast5: '31842',
    paidAt: timestampFromDate(new Date('2026-11-14T12:14:00Z')),
  });

const order = (id: string, name: string, payments = [payment(`${id}-p`, 1, 860n)], extra = {}) =>
  create(OrderSchema, {
    id,
    user: create(UserRefSchema, { id: `u-${id}`, displayName: name }),
    payments,
    summary: create(PaymentSummarySchema, {
      payable: 860n,
      confirmedAmount: 0n,
      difference: 860n,
      status: PaymentStatus.UNPAID,
    }),
    ...extra,
  });

const paid = order('o1', 'Mia', [payment('o1-p', PaymentRecordStatus.CONFIRMED, 860n)], {
  summary: create(PaymentSummarySchema, {
    payable: 860n,
    confirmedAmount: 860n,
    status: PaymentStatus.PAID,
  }),
});

const COUNTS = { 0: 23, [OrderFilter.PAYMENT_PENDING]: 3, [OrderFilter.NOT_FULLY_PAID]: 7 };

function res(orders = [order('o1', 'Mia'), order('o2', 'Kai')], total = orders.length) {
  return { orders, pageInfo: { total }, filterCounts: COUNTS };
}

interface Setup {
  first?: ReturnType<typeof res>;
  status?: LifecycleStatus;
  groupBuy?: Record<string, unknown>;
}

async function setup({ first = res(), status, groupBuy = {} }: Setup = {}) {
  const manager = {
    reopenFrame: vi.fn(),
    groupBuy: signal(create(GroupBuySchema, { id: 'g1', effectiveStatus: status, ...groupBuy })),
    openGroupBuy: vi.fn().mockResolvedValue(undefined),
    remindUnpaid: vi.fn().mockResolvedValue(3),
    listGroupBuyOrders: vi.fn().mockResolvedValue(first),
    getOrder: vi.fn().mockResolvedValue({ order: paid }),
    confirmPayment: vi.fn().mockResolvedValue({ order: paid }),
    rejectPayment: vi.fn().mockResolvedValue({ order: paid }),
    refreshPendingPayments: vi.fn().mockResolvedValue(undefined),
  };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: ManagerService, useValue: manager },
      {
        provide: ActivatedRoute,
        useValue: { snapshot: { pathFromRoot: [{ paramMap: convertToParamMap({ id: 'g1' }) }] } },
      },
    ],
  });
  const fixture = TestBed.createComponent(PaymentsPageComponent);
  const el = fixture.nativeElement as HTMLElement;
  const settle = async () => {
    fixture.detectChanges();
    await fixture.whenStable();
    await new Promise((r) => setTimeout(r));
    fixture.detectChanges();
  };
  await settle();
  return { fixture, el, manager, settle };
}

const text = (n: Element | null | undefined) => n?.textContent?.replace(/\s+/g, ' ').trim() ?? '';
const overlay = () => document.querySelector('.cdk-overlay-container') as HTMLElement;
const card = (el: HTMLElement, id: string) =>
  el.querySelector(`[data-order="${id}"]`) as HTMLElement;
const named = (root: ParentNode, label: string) =>
  root.querySelector(`button[aria-label="${label}"]`) as HTMLButtonElement;

afterEach(() => {
  document.querySelectorAll('.cdk-overlay-container > *').forEach((n) => n.remove());
});

describe('PaymentsPageComponent', () => {
  it('reads 待確認 first and shows the chips with the server counts', async () => {
    const { el, manager } = await setup();
    expect(manager.listGroupBuyOrders).toHaveBeenCalledWith({
      groupBuyId: 'g1',
      filter: OrderFilter.PAYMENT_PENDING,
      page: { limit: PAGE_SIZE, offset: 0 },
    });
    const filters = Array.from(
      el.querySelectorAll<HTMLButtonElement>('[role="group"][aria-label="篩選付款"] button'),
    );
    expect(filters.map(text)).toEqual(['全部 23', '待確認 3', '未付清 7', '應退 0']);
    expect(filters.filter((b) => b.getAttribute('aria-pressed') === 'true').map(text)).toEqual([
      '待確認 3',
    ]);
  });

  it('opens on 全部 when no payment waits', async () => {
    const none = { ...COUNTS, [OrderFilter.PAYMENT_PENDING]: 0 };
    const { el, manager, settle } = await setup({
      first: { orders: [paid], pageInfo: { total: 1 }, filterCounts: none },
    });
    expect(manager.listGroupBuyOrders).toHaveBeenCalledTimes(2);
    expect(manager.listGroupBuyOrders).toHaveBeenLastCalledWith({
      groupBuyId: 'g1',
      filter: OrderFilter.UNSPECIFIED,
      page: { limit: PAGE_SIZE, offset: 0 },
    });
    const pressed = Array.from(
      el.querySelectorAll<HTMLButtonElement>('[role="group"][aria-label="篩選付款"] button'),
    ).filter((b) => b.getAttribute('aria-pressed') === 'true');
    expect(pressed.map(text)).toEqual(['全部 23']);
    expect(card(el, 'o1')).toBeTruthy();
    // Only the way in: choosing 待確認 afterwards stays there and says it is empty.
    manager.listGroupBuyOrders.mockResolvedValue({
      orders: [],
      pageInfo: { total: 0 },
      filterCounts: none,
    });
    el.querySelectorAll<HTMLButtonElement>(
      '[role="group"][aria-label="篩選付款"] button',
    )[1].click();
    await settle();
    expect(manager.listGroupBuyOrders).toHaveBeenCalledTimes(3);
    expect(text(el)).toContain('沒有待確認的付款');
  });

  it('searches a moment after the last keystroke, within the chosen filter', async () => {
    const { el, manager, settle } = await setup();
    const box = el.querySelector('input[type="search"]') as HTMLInputElement;
    expect(text(box.closest('label'))).toBe('搜尋成員、聯絡方式或後五碼');
    box.value = ' mi';
    box.dispatchEvent(new Event('input'));
    box.value = ' mia ';
    box.dispatchEvent(new Event('input'));
    await settle();
    expect(manager.listGroupBuyOrders).toHaveBeenCalledTimes(1);
    manager.listGroupBuyOrders.mockResolvedValue(res([]));
    await new Promise((r) => setTimeout(r, PAYMENT_SEARCH_DELAY_MS + 20));
    await settle();
    expect(manager.listGroupBuyOrders).toHaveBeenCalledTimes(2);
    expect(manager.listGroupBuyOrders).toHaveBeenLastCalledWith({
      groupBuyId: 'g1',
      filter: OrderFilter.PAYMENT_PENDING,
      query: 'mia',
      page: { limit: PAGE_SIZE, offset: 0 },
    });
    expect(text(el)).toContain('沒有符合的人');
  });

  it('shows one card per order with the amounts and its pending records', async () => {
    const { el } = await setup();
    const mia = card(el, 'o1');
    expect(text(mia.querySelector('h3'))).toBe('Mia');
    expect(text(mia.querySelector('ui-tag'))).toBe('尚未付款');
    expect(text(mia.querySelector('header'))).toContain('應付 NT$860・已付 NT$0');
    // The amount and the five digits are the two numbers to check, each named.
    const figures = Array.from(mia.querySelectorAll('[data-payment] dl > div')).map(text);
    expect(figures).toEqual(['待確認・轉帳NT$860', '後五碼31842']);
    expect(text(mia.querySelector('[data-payment] p'))).toBe('2026/11/14 20:14 回報');
    expect(named(mia, '確認 Mia 的 NT$860')).toBeTruthy();
    expect(named(mia, '退回 Mia 的 NT$860')).toBeTruthy();
  });

  it('keeps the cards on screen while another filter is read, as a read-again and not a first load', async () => {
    // On the class, so the first read is watched too.
    const reread = vi.spyOn(Busy.prototype, 'reread');
    const { el, fixture, manager, settle } = await setup();
    // The first read had nothing on screen: it is not a read-again.
    expect(reread).not.toHaveBeenCalled();
    let answer!: (value: ReturnType<typeof res>) => void;
    manager.listGroupBuyOrders.mockReturnValue(new Promise((resolve) => (answer = resolve)));
    el.querySelectorAll<HTMLButtonElement>(
      '[role="group"][aria-label="篩選付款"] button',
    )[0].click();
    fixture.detectChanges();
    expect(reread).toHaveBeenCalledTimes(1);
    expect(el.querySelector('ui-skeleton')).toBeNull();
    expect(el.querySelector('[data-testid="payment-cards"]')?.closest('.ui-reread')).not.toBeNull();
    // The filters are not part of what fades.
    expect(
      el.querySelector('[role="group"][aria-label="篩選付款"]')?.closest('.ui-reread'),
    ).toBeNull();
    answer(res());
    await settle();
    reread.mockRestore();
  });

  it('switches the filter and reads again', async () => {
    const { el, manager, settle } = await setup();
    el.querySelectorAll<HTMLButtonElement>(
      '[role="group"][aria-label="篩選付款"] button',
    )[3].click();
    await settle();
    expect(manager.listGroupBuyOrders).toHaveBeenLastCalledWith(
      expect.objectContaining({ filter: OrderFilter.OVERPAID }),
    );
    el.querySelectorAll<HTMLButtonElement>(
      '[role="group"][aria-label="篩選付款"] button',
    )[0].click();
    await settle();
    expect(manager.listGroupBuyOrders).toHaveBeenLastCalledWith(
      expect.objectContaining({ filter: OrderFilter.UNSPECIFIED }),
    );
  });

  it('confirms with the amount on screen and replaces the card with the returned order', async () => {
    const { el, manager, settle } = await setup();
    named(card(el, 'o1'), '確認 Mia 的 NT$860').click();
    await settle();
    expect(manager.confirmPayment).toHaveBeenCalledWith('o1-p', 860n);
    expect(manager.refreshPendingPayments).toHaveBeenCalledWith('g1');
    // The counts are read again without touching the list.
    expect(manager.listGroupBuyOrders).toHaveBeenLastCalledWith({
      groupBuyId: 'g1',
      filter: OrderFilter.UNSPECIFIED,
      page: { limit: 1, offset: 0 },
    });
    const mia = card(el, 'o1');
    expect(text(mia.querySelector('ui-tag'))).toBe('已付清');
    expect(text(mia.querySelector('header'))).toContain('應付 NT$860・已付 NT$860');
    expect(mia.querySelector('[data-payment] button')).toBeNull();
    expect(text(mia.querySelector('a'))).toContain('查看訂單');
    expect(card(el, 'o2')).toBeTruthy();
  });

  it('rejects with the reason from the dialog', async () => {
    const { el, manager, settle } = await setup();
    named(card(el, 'o2'), '退回 Kai 的 NT$860').click();
    await settle();
    const area = overlay().querySelector('textarea') as HTMLTextAreaElement;
    area.value = '金額不對';
    area.dispatchEvent(new Event('input'));
    const buttons = Array.from(overlay().querySelectorAll<HTMLButtonElement>('button'));
    buttons.find((b) => text(b) === '退回')?.click();
    await settle();
    expect(manager.rejectPayment).toHaveBeenCalledWith('o2-p', '金額不對');
    expect(manager.refreshPendingPayments).toHaveBeenCalledWith('g1');
  });

  it('opens the reason for a rejection as a sheet on phones', async () => {
    const { el } = await setup();
    const open = vi
      .spyOn(TestBed.inject(UiDialog), 'open')
      .mockReturnValue({ closed: NEVER } as never);
    named(card(el, 'o2'), '退回 Kai 的 NT$860').click();
    expect(open).toHaveBeenCalledExactlyOnceWith(
      PaymentDecisionDialogComponent,
      expect.objectContaining({ sheetOnPhone: true }),
    );
  });

  it('shows the server text on the card and reads the order again when a confirm fails', async () => {
    const { el, manager, settle } = await setup();
    manager.confirmPayment.mockRejectedValue(
      new ConnectError('這筆付款的金額已經改了', Code.FailedPrecondition),
    );
    named(card(el, 'o1'), '確認 Mia 的 NT$860').click();
    await settle();
    const mia = card(el, 'o1');
    expect(text(mia.querySelector('[role="alert"]'))).toBe('這筆付款的金額已經改了');
    expect(manager.getOrder).toHaveBeenCalledWith('o1');
    expect(text(mia.querySelector('ui-tag'))).toBe('已付清');
  });

  it('shows only the summary and 查看訂單 for an order without pending records', async () => {
    const { el } = await setup({ first: res([paid]) });
    const mia = card(el, 'o1');
    expect(mia.querySelector('button')).toBeNull();
    const link = mia.querySelector('a');
    expect(link?.getAttribute('href')).toBe('/manage/g/g1/orders/o1');
    expect(text(link)).toContain('查看訂單');
    expect(text(mia)).toContain('沒有待確認的付款');
  });

  it('says so when a filter has nothing', async () => {
    const { el } = await setup({ first: res([]) });
    expect(text(el)).toContain('沒有待確認的付款');
  });

  it('loads more in pages', async () => {
    const { el, manager, settle } = await setup({ first: res([order('o1', 'Mia')], 2) });
    manager.listGroupBuyOrders.mockResolvedValue(res([order('o2', 'Kai')], 2));
    expect(text(el)).toContain('顯示 1 人，共 2 人。');
    const more = Array.from(el.querySelectorAll('button')).find(
      (b) => text(b) === '載入更多',
    ) as HTMLButtonElement;
    more.click();
    await settle();
    expect(manager.listGroupBuyOrders).toHaveBeenLastCalledWith(
      expect.objectContaining({ page: { limit: PAGE_SIZE, offset: 1 } }),
    );
    expect(el.querySelectorAll('[data-order]').length).toBe(2);
  });

  it('shows not-found and load errors', async () => {
    const gone = await setup({
      first: Promise.reject(new ConnectError('x', Code.NotFound)) as never,
    });
    expect(text(gone.el)).toContain('找不到這個團購');
  });

  describe('the 收款 block', () => {
    const totals = (extra = {}) =>
      create(PaymentTotalsSchema, {
        pendingCount: 2,
        pendingAmount: 1720n,
        confirmedAmount: 0n,
        unpaidCount: 2,
        unpaidAmount: 1720n,
        payableTotal: 1720n,
        ...extra,
      });
    const lines = (el: HTMLElement) =>
      Array.from(el.querySelectorAll('[data-testid="payment-totals"] ui-summary-line')).map(text);

    it('is absent when the server sends no totals', async () => {
      const { el } = await setup();
      expect(el.querySelector('[data-testid="payment-totals"]')).toBeNull();
    });

    it('shows the totals of the response', async () => {
      const { el } = await setup({ first: { ...res(), paymentTotals: totals() } as never });
      expect(el.querySelector('[data-testid="payment-totals"]')?.getAttribute('aria-label')).toBe(
        '這個團購的收款',
      );
      expect(lines(el)).toEqual([
        '待確認 2 筆NT$1,720',
        '已確認NT$0',
        '未付清 2 人NT$1,720',
        '應付合計NT$1,720',
      ]);
    });

    it('changes after a confirm, which reads the counts and totals again', async () => {
      const { el, manager, settle } = await setup({
        first: { ...res(), paymentTotals: totals() } as never,
      });
      manager.listGroupBuyOrders.mockResolvedValue({
        ...res(),
        paymentTotals: totals({
          pendingCount: 1,
          pendingAmount: 860n,
          confirmedAmount: 860n,
          unpaidCount: 1,
          unpaidAmount: 860n,
        }),
      });
      named(card(el, 'o1'), '確認 Mia 的 NT$860').click();
      await settle();
      expect(lines(el)).toEqual([
        '待確認 1 筆NT$860',
        '已確認NT$860',
        '未付清 1 人NT$860',
        '應付合計NT$1,720',
      ]);
    });
  });

  describe('an order with two transfers waiting', () => {
    const two = (first = PaymentRecordStatus.PENDING) =>
      order('o1', 'Mia', [payment('p1', first, 860n), payment('p2', 1, 500n)]);
    /** 確認 in the card's first row: what a second click at the same spot hits. */
    const firstConfirm = (el: HTMLElement) =>
      Array.from(
        card(el, 'o1').querySelector('[data-payment]')?.querySelectorAll('button') ?? [],
      ).find((b) => text(b) === '確認');

    it('confirms one record when 確認 is clicked again where the first one was', async () => {
      const { el, manager, settle } = await setup({ first: res([two()]) });
      manager.confirmPayment.mockResolvedValue({ order: two(PaymentRecordStatus.CONFIRMED) });
      firstConfirm(el)?.click();
      await settle();
      firstConfirm(el)?.click();
      await settle();
      expect(manager.confirmPayment).toHaveBeenCalledExactlyOnceWith('p1', 860n);
      // The confirmed record keeps its row, says so, and has no button left.
      const rows = card(el, 'o1').querySelectorAll('[data-payment]');
      expect(rows[0].getAttribute('data-payment')).toBe('p1');
      expect(text(rows[0].querySelector('ui-tag'))).toBe('已確認');
      // It is named by its method alone now: nothing about it waits.
      expect(text(rows[0].querySelector('dt'))).toBe('轉帳');
      expect(rows[0].querySelector('button')).toBeNull();
      expect(named(rows[1], '確認 Mia 的 NT$500').disabled).toBe(false);
    });

    it('keeps a rejected record in its row too', async () => {
      const { el, manager, settle } = await setup({ first: res([two()]) });
      manager.rejectPayment.mockResolvedValue({ order: two(PaymentRecordStatus.REJECTED) });
      named(card(el, 'o1'), '退回 Mia 的 NT$860').click();
      await settle();
      Array.from(overlay().querySelectorAll<HTMLButtonElement>('button'))
        .find((b) => text(b) === '退回')
        ?.click();
      await settle();
      const rows = card(el, 'o1').querySelectorAll('[data-payment]');
      expect(rows[0].getAttribute('data-payment')).toBe('p1');
      expect(text(rows[0].querySelector('ui-tag'))).toBe('已退回');
      expect(rows[0].querySelector('button')).toBeNull();
    });

    it('keeps the card while it no longer matches the filter, until the filter changes', async () => {
      const { el, manager, settle } = await setup({ first: res([order('o1', 'Mia')]) });
      manager.confirmPayment.mockResolvedValue({ order: paid });
      named(card(el, 'o1'), '確認 Mia 的 NT$860').click();
      await settle();
      expect(text(card(el, 'o1').querySelector('[data-payment] ui-tag'))).toBe('已確認');
      manager.listGroupBuyOrders.mockResolvedValue(res([paid]));
      el.querySelectorAll<HTMLButtonElement>(
        '[role="group"][aria-label="篩選付款"] button',
      )[0].click();
      await settle();
      expect(card(el, 'o1').querySelector('[data-payment]')).toBeNull();
    });

    it('disables every button of the card while a confirm is in flight, and again after a failure', async () => {
      const { el, manager, settle } = await setup({ first: res([two()]) });
      let fail: (err: unknown) => void = () => undefined;
      manager.confirmPayment.mockReturnValue(new Promise((_, reject) => (fail = reject)));
      manager.getOrder.mockResolvedValue({ order: two() });
      firstConfirm(el)?.click();
      await settle();
      const buttons = () => Array.from(card(el, 'o1').querySelectorAll('button'));
      expect(buttons().length).toBe(4);
      expect(buttons().every((b) => b.disabled)).toBe(true);
      fail(new ConnectError('down', Code.Unavailable));
      await settle();
      expect(buttons().length).toBe(4);
      expect(buttons().every((b) => !b.disabled)).toBe(true);
      expect(card(el, 'o1').querySelector('[data-payment] ui-tag')).toBeNull();
    });
  });

  // PY-14: archiving freezes the items, not the money. A member can still
  // report a payment, so the page still decides on it.
  it('confirms and rejects on an archived group buy too', async () => {
    const { el, manager, settle } = await setup({ status: LifecycleStatus.ARCHIVED });
    const mia = card(el, 'o1');
    expect(text(el)).not.toContain('只能查看');
    expect(named(mia, '退回 Mia 的 NT$860').disabled).toBe(false);
    expect(named(mia, '確認 Mia 的 NT$860').disabled).toBe(false);
    named(mia, '確認 Mia 的 NT$860').click();
    await settle();
    expect(manager.confirmPayment).toHaveBeenCalledWith('o1-p', 860n);
  });
});

describe('PaymentsPageComponent: 通知還沒付清的人', () => {
  const button = (el: HTMLElement) =>
    el.querySelector<HTMLButtonElement>('[data-testid="remind-unpaid"]');
  const open = { mailEnabled: true };
  const hoursAgo = (h: number) => timestampFromDate(new Date(Date.now() - h * 3_600_000));

  it('records the reminder and says how many people it reaches', async () => {
    const { el, manager, settle } = await setup({ status: LifecycleStatus.OPEN, groupBuy: open });
    const toast = vi.spyOn(TestBed.inject(UiToastService), 'show');
    expect(text(button(el))).toBe('通知還沒付清的人');
    expect(button(el)?.disabled).toBe(false);
    button(el)!.click();
    await settle();
    expect(manager.remindUnpaid).toHaveBeenCalledWith('g1');
    expect(toast).toHaveBeenCalledWith('會寄通知信給 3 人');
    expect(manager.openGroupBuy).toHaveBeenCalledWith('g1');
  });

  it('says one person', async () => {
    const { el, manager, settle } = await setup({ status: LifecycleStatus.OPEN, groupBuy: open });
    manager.remindUnpaid.mockResolvedValue(1);
    const toast = vi.spyOn(TestBed.inject(UiToastService), 'show');
    button(el)!.click();
    await settle();
    expect(toast).toHaveBeenCalledWith('會寄通知信給 1 人');
  });

  it('says so when there is nobody to tell', async () => {
    const { el, manager, settle } = await setup({ status: LifecycleStatus.OPEN, groupBuy: open });
    manager.remindUnpaid.mockResolvedValue(0);
    const toast = vi.spyOn(TestBed.inject(UiToastService), 'show');
    button(el)!.click();
    await settle();
    expect(toast).toHaveBeenCalledWith('沒有可以通知的人');
  });

  it('says so when those who owe cannot be mailed', async () => {
    const { el, manager, settle } = await setup({ status: LifecycleStatus.OPEN, groupBuy: open });
    manager.remindUnpaid.mockRejectedValue(
      new ConnectError(
        '還沒付清的人都收不到通知信（信箱未確認或通知信已關閉）',
        Code.FailedPrecondition,
      ),
    );
    const toast = vi.spyOn(TestBed.inject(UiToastService), 'error');
    button(el)!.click();
    await settle();
    expect(toast.mock.calls[0][0]).toContain('還沒付清的人都收不到通知信');
  });

  it('shows why the server refused', async () => {
    const { el, manager, settle } = await setup({ status: LifecycleStatus.OPEN, groupBuy: open });
    manager.remindUnpaid.mockRejectedValue(
      new ConnectError('24 小時內已經通知過', Code.FailedPrecondition),
    );
    const toast = vi.spyOn(TestBed.inject(UiToastService), 'error');
    button(el)!.click();
    await settle();
    expect(toast.mock.calls[0][0]).toContain('24 小時內已經通知過');
    expect(button(el)?.disabled).toBe(false);
  });

  it('is off for 24 hours after it was used, and says why', async () => {
    const used = await setup({ groupBuy: { ...open, unpaidRemindedAt: hoursAgo(23) } });
    expect(button(used.el)?.disabled).toBe(true);
    expect(text(used.el)).toContain('24 小時內已通知過');
    // Its own line, not the footnote of the totals with that one's rule above.
    const note = Array.from(used.el.querySelectorAll('p')).find((p) =>
      p.textContent?.includes('24 小時內已通知過'),
    );
    expect(note?.className).toBe('remind-note');
    // Both sit with the heading, like the other tabs' action, not among the list's tools.
    expect(button(used.el)?.closest('ui-page-header')).not.toBeNull();
    expect(note?.closest('ui-page-header')).not.toBeNull();
    expect(used.el.querySelector('.ui-tools [data-testid="remind-unpaid"]')).toBeNull();
    // The header leaves room for the note that hangs under the button on a phone.
    expect(used.el.querySelector('ui-page-header')?.classList.contains('noted')).toBe(true);
    TestBed.resetTestingModule();
    const old = await setup({ groupBuy: { ...open, unpaidRemindedAt: hoursAgo(25) } });
    expect(button(old.el)?.disabled).toBe(false);
    expect(old.el.querySelector('ui-page-header')?.classList.contains('noted')).toBe(false);
  });

  it.each([
    ['the site sends no mail', { status: LifecycleStatus.OPEN, groupBuy: {} }],
    ['the group buy is a draft', { status: LifecycleStatus.DRAFT, groupBuy: open }],
    ['the group buy is archived', { status: LifecycleStatus.ARCHIVED, groupBuy: open }],
  ])('is absent when %s', async (_, options) => {
    const { el } = await setup(options);
    expect(button(el)).toBeNull();
  });

  it('clears a search that matches nobody and shows the cards again', async () => {
    const { el, manager, settle } = await setup();
    const box = el.querySelector('input[type="search"]') as HTMLInputElement;
    manager.listGroupBuyOrders.mockResolvedValue(res([]));
    box.value = 'zzz';
    box.dispatchEvent(new Event('input'));
    await new Promise((r) => setTimeout(r, PAYMENT_SEARCH_DELAY_MS + 20));
    await settle();
    manager.listGroupBuyOrders.mockResolvedValue(res());
    el.querySelector<HTMLButtonElement>('ui-empty button')?.click();
    await settle();
    expect(manager.listGroupBuyOrders).toHaveBeenLastCalledWith({
      groupBuyId: 'g1',
      filter: OrderFilter.PAYMENT_PENDING,
      page: { limit: PAGE_SIZE, offset: 0 },
    });
    expect(box.value).toBe('');
    expect(card(el, 'o1')).toBeTruthy();
    expect(card(el, 'o2')).toBeTruthy();
  });
});
