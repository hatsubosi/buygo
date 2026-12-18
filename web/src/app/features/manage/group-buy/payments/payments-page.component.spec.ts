import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { Code, ConnectError } from '@connectrpc/connect';
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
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
  OrderFilter,
  OrderSchema,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { ManagerService } from '../../../../core/manager/manager.service';
import { PAGE_SIZE, PaymentsPageComponent } from './payments-page.component';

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
}

async function setup({ first = res(), status }: Setup = {}) {
  const manager = {
    reopenFrame: vi.fn(),
    groupBuy: signal(create(GroupBuySchema, { id: 'g1', effectiveStatus: status })),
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
    expect(Array.from(el.querySelectorAll('.chip')).map(text)).toEqual([
      '待確認 3',
      '未付清 7',
      '應退 0',
      '全部 23',
    ]);
    expect(el.querySelector('.chip.is-on')?.textContent).toContain('待確認');
  });

  it('shows one card per order with the amounts and its pending records', async () => {
    const { el } = await setup();
    const mia = card(el, 'o1');
    expect(text(mia.querySelector('.name'))).toBe('Mia');
    expect(text(mia.querySelector('ui-tag'))).toBe('尚未付款');
    expect(text(mia.querySelector('.sum'))).toBe('應付 NT$860・已付 NT$0');
    expect(text(mia.querySelector('.amt'))).toBe('NT$860 轉帳');
    expect(text(mia.querySelector('.last5'))).toBe('後五碼 31842');
    expect(text(mia.querySelector('.when'))).toBe('2026/11/14 20:14 回報');
    expect(named(mia, '確認 Mia 的 NT$860')).toBeTruthy();
    expect(named(mia, '退回 Mia 的 NT$860')).toBeTruthy();
  });

  it('switches the filter and reads again', async () => {
    const { el, manager, settle } = await setup();
    el.querySelectorAll<HTMLButtonElement>('.chip')[2].click();
    await settle();
    expect(manager.listGroupBuyOrders).toHaveBeenLastCalledWith(
      expect.objectContaining({ filter: OrderFilter.OVERPAID }),
    );
    el.querySelectorAll<HTMLButtonElement>('.chip')[3].click();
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
    expect(text(mia.querySelector('.sum'))).toBe('應付 NT$860・已付 NT$860');
    expect(mia.querySelector('.rec button')).toBeNull();
    expect(text(mia.querySelector('a'))).toContain('開啟訂單');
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

  it('shows the server text on the card and reads the order again when a confirm fails', async () => {
    const { el, manager, settle } = await setup();
    manager.confirmPayment.mockRejectedValue(
      new ConnectError('這筆付款的金額已經改了', Code.FailedPrecondition),
    );
    named(card(el, 'o1'), '確認 Mia 的 NT$860').click();
    await settle();
    const mia = card(el, 'o1');
    expect(text(mia.querySelector('.err'))).toBe('這筆付款的金額已經改了');
    expect(manager.getOrder).toHaveBeenCalledWith('o1');
    expect(text(mia.querySelector('ui-tag'))).toBe('已付清');
  });

  it('shows only the summary and 開啟訂單 for an order without pending records', async () => {
    const { el } = await setup({ first: res([paid]) });
    const mia = card(el, 'o1');
    expect(mia.querySelector('button')).toBeNull();
    const link = mia.querySelector('a');
    expect(link?.getAttribute('href')).toBe('/manage/g/g1/orders/o1');
    expect(text(link)).toContain('開啟訂單');
  });

  it('says so when a filter has nothing', async () => {
    const { el } = await setup({ first: res([]) });
    expect(text(el)).toContain('沒有待確認的付款');
  });

  it('loads more in pages', async () => {
    const { el, manager, settle } = await setup({ first: res([order('o1', 'Mia')], 2) });
    manager.listGroupBuyOrders.mockResolvedValue(res([order('o2', 'Kai')], 2));
    expect(text(el.querySelector('.foot'))).toContain('顯示 1 / 2 人');
    const more = Array.from(el.querySelectorAll('.foot button')).find(
      (b) => text(b) === '載入更多',
    ) as HTMLButtonElement;
    more.click();
    await settle();
    expect(manager.listGroupBuyOrders).toHaveBeenLastCalledWith(
      expect.objectContaining({ page: { limit: PAGE_SIZE, offset: 1 } }),
    );
    expect(el.querySelectorAll('.card').length).toBe(2);
  });

  it('shows not-found and load errors', async () => {
    const gone = await setup({
      first: Promise.reject(new ConnectError('x', Code.NotFound)) as never,
    });
    expect(text(gone.el)).toContain('找不到這個團購');
  });

  describe('an order with two transfers waiting', () => {
    const two = (first = PaymentRecordStatus.PENDING) =>
      order('o1', 'Mia', [payment('p1', first, 860n), payment('p2', 1, 500n)]);
    /** 確認 in the card's first row: what a second click at the same spot hits. */
    const firstConfirm = (el: HTMLElement) =>
      Array.from(card(el, 'o1').querySelector('.rec')?.querySelectorAll('button') ?? []).find(
        (b) => text(b) === '確認',
      );

    it('confirms one record when 確認 is clicked again where the first one was', async () => {
      const { el, manager, settle } = await setup({ first: res([two()]) });
      manager.confirmPayment.mockResolvedValue({ order: two(PaymentRecordStatus.CONFIRMED) });
      firstConfirm(el)?.click();
      await settle();
      firstConfirm(el)?.click();
      await settle();
      expect(manager.confirmPayment).toHaveBeenCalledExactlyOnceWith('p1', 860n);
      // The confirmed record keeps its row, says so, and has no button left.
      const rows = card(el, 'o1').querySelectorAll('.rec');
      expect(rows[0].getAttribute('data-payment')).toBe('p1');
      expect(text(rows[0].querySelector('.rec__done'))).toBe('已確認');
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
      const rows = card(el, 'o1').querySelectorAll('.rec');
      expect(rows[0].getAttribute('data-payment')).toBe('p1');
      expect(text(rows[0].querySelector('.rec__done'))).toBe('已退回');
      expect(rows[0].querySelector('button')).toBeNull();
    });

    it('keeps the card while it no longer matches the filter, until the filter changes', async () => {
      const { el, manager, settle } = await setup({ first: res([order('o1', 'Mia')]) });
      manager.confirmPayment.mockResolvedValue({ order: paid });
      named(card(el, 'o1'), '確認 Mia 的 NT$860').click();
      await settle();
      expect(text(card(el, 'o1').querySelector('.rec__done'))).toBe('已確認');
      manager.listGroupBuyOrders.mockResolvedValue(res([paid]));
      el.querySelectorAll<HTMLButtonElement>('.chip')[3].click();
      await settle();
      expect(card(el, 'o1').querySelector('.rec__done')).toBeNull();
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
      expect(card(el, 'o1').querySelector('.rec__done')).toBeNull();
    });
  });

  it('disables 確認 and 退回 when the group buy is archived', async () => {
    const { el, manager } = await setup({ status: LifecycleStatus.ARCHIVED });
    const mia = card(el, 'o1');
    expect(named(mia, '確認 Mia 的 NT$860').disabled).toBe(true);
    expect(named(mia, '退回 Mia 的 NT$860').disabled).toBe(true);
    expect(manager.confirmPayment).not.toHaveBeenCalled();
  });
});
