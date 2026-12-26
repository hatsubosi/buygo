import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter, Router } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { ConnectError, Code } from '@connectrpc/connect';
import { BehaviorSubject, NEVER } from 'rxjs';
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
  OrderFilter,
  OrderItemSchema,
  OrderItemStatus as S,
  OrderSchema,
  PickupSchema,
  PickupType,
  TrackingNumberSchema,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { ManagerService } from '../../../../core/manager/manager.service';
import { UiToastService } from '../../../../shared/ui/toast/toast.service';
import { DeliverPageComponent } from './deliver-page.component';
import { UiDialog } from '../../../../shared/ui/dialog/dialog.service';
import { PaymentDecisionDialogComponent } from './payment-decision-dialog';

const GB = create(GroupBuySchema, {
  id: 'g1',
  effectiveStatus: LifecycleStatus.CLOSED,
  // Members may pay either way; a transfer is what their own form starts on.
  settings: { payment: { transferEnabled: true, cashEnabled: true } },
});

const item = (id: string, name: string, quantity: number, status: S) =>
  create(OrderItemSchema, { id, quantity, status, productName: name, unitPrice: 320n });

function makeOrder(id: string, minute: number, name = id, items?: ReturnType<typeof item>[]) {
  return create(OrderSchema, {
    id,
    user: create(UserRefSchema, { id: `u-${id}`, displayName: name }),
    contact: create(ContactSchema, {
      platform: ContactPlatform.LINE,
      handle: 'xiaoming',
      note: '缺貨可換 12 枚入',
    }),
    pickup: create(PickupSchema, {
      type: PickupType.STORE,
      storeBrand: '7-ELEVEN',
      storeName: '松江門市',
      recipientName: '王小明',
      recipientPhone: '0912-345-678',
    }),
    pickupNote: '週末取貨',
    items: items ?? [
      item(`${id}-dom`, '白色戀人', 2, S.ARRIVED_DOMESTIC),
      item(`${id}-ovs`, 'HEATTECH', 1, S.ARRIVED_OVERSEAS),
      item(`${id}-un`, '未下單的', 1, S.UNORDERED),
    ],
    summary: create(PaymentSummarySchema, {
      status: PaymentStatus.PARTIAL,
      payable: 640n,
      difference: 85n,
    }),
    createdAt: timestampFromDate(new Date(Date.UTC(2026, 10, 1, 0, minute))),
  });
}

const tn = (id: string, number: string, note = '') =>
  create(TrackingNumberSchema, { id, number, note });

interface Setup {
  /** Domestic numbers an order already has, by order ID. */
  tracking?: Record<string, ReturnType<typeof tn>[]>;
  pages?: { orders: ReturnType<typeof makeOrder>[]; total: number }[];
  status?: LifecycleStatus;
}

async function setup({ pages, status, tracking = {} }: Setup = {}) {
  const orders: Record<string, ReturnType<typeof makeOrder>> = {
    a: makeOrder('a', 1, '小明'),
    b: makeOrder('b', 2, 'Mia', [item('b-dom', '白色戀人', 1, S.ARRIVED_DOMESTIC)]),
  };
  for (const [id, list] of Object.entries(tracking)) orders[id].trackingNumbers = list;
  const params = new BehaviorSubject(convertToParamMap({ orderId: 'a' }));
  const manager = {
    frameFailure: signal(''),
    reopenFrame: vi.fn(),
    groupBuy: signal(status ? create(GroupBuySchema, { ...GB, effectiveStatus: status }) : GB),
    getOrder: vi.fn((orderId: string) =>
      orderId in orders
        ? Promise.resolve({ order: orders[orderId] })
        : Promise.reject(new ConnectError('no', Code.NotFound)),
    ),
    markOrderDelivered: vi.fn().mockResolvedValue({}),
    addTrackingNumber: vi.fn().mockResolvedValue({ trackingNumbers: [tn('t9', 'TW999', '黑貓')] }),
    updateTrackingNumber: vi.fn().mockResolvedValue({ trackingNumbers: [] }),
    deleteTrackingNumber: vi.fn().mockResolvedValue({ trackingNumbers: [] }),
    addOrderPayment: vi.fn().mockResolvedValue({}),
    confirmPayment: vi.fn(),
    rejectPayment: vi.fn(),
    refreshPendingPayments: vi.fn().mockResolvedValue(undefined),
    listGroupBuyOrders: vi.fn(),
  };
  const defaultPages = [{ orders: [orders['a'], orders['b']], total: 2 }];
  const queue = pages ?? defaultPages;
  manager.listGroupBuyOrders.mockImplementation((req: { page: { offset: number } }) => {
    const hit = queue.find((_, i) => i * 100 === req.page.offset) ?? queue[queue.length - 1];
    return Promise.resolve({ orders: hit.orders, pageInfo: { total: hit.total } });
  });
  const toast = { show: vi.fn() };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: ManagerService, useValue: manager },
      { provide: UiToastService, useValue: toast },
      {
        provide: ActivatedRoute,
        useValue: {
          paramMap: params.asObservable(),
          snapshot: { pathFromRoot: [{ paramMap: convertToParamMap({ id: 'g1' }) }] },
        },
      },
    ],
  });
  const navigate = vi.spyOn(TestBed.inject(Router), 'navigate').mockResolvedValue(true);
  const fixture = TestBed.createComponent(DeliverPageComponent);
  const el = fixture.nativeElement as HTMLElement;
  const settle = async () => {
    fixture.detectChanges();
    await fixture.whenStable();
    await new Promise((r) => setTimeout(r));
    fixture.detectChanges();
  };
  await settle();
  return { fixture, el, manager, toast, navigate, settle, params, orders };
}

const text = (n: Element | null | undefined) => n?.textContent?.replace(/\s+/g, ' ').trim() ?? '';
const box = (el: HTMLElement, id: string) =>
  el.querySelector<HTMLInputElement>(`[data-item="${id}"] input`) as HTMLInputElement;
/** The page's heading: who it goes to, or that it went. */
const heading = (el: HTMLElement) => text(el.querySelector('h2'));
/** 記一筆收款, there only while something is owed. */
const recordPayment = (el: HTMLElement) =>
  Array.from(el.querySelectorAll<HTMLButtonElement>('button')).find(
    (b) => text(b) === '記一筆收款',
  );
/** What is owed, read from under its own name. */
const due = (el: HTMLElement) => {
  const block = el.querySelector('[data-testid="deliver-due"]');
  return block ? [text(block.querySelector('dt')), text(block.querySelector('dd'))] : null;
};
/** The reports that wait, top to bottom. */
const reports = (el: HTMLElement) => Array.from(el.querySelectorAll('[data-payment]'));
const submitButton = (el: HTMLElement) =>
  el.querySelector<HTMLButtonElement>('[data-testid="deliver-submit"]') as HTMLButtonElement;
const toggle = (el: HTMLElement) =>
  el.querySelector<HTMLButtonElement>('[data-testid="overseas-switch"]') as HTMLButtonElement;

afterEach(() => {
  document.querySelectorAll('.cdk-overlay-container > *').forEach((n) => n.remove());
});

describe('DeliverPageComponent', () => {
  it('shows the person, the items with the ones in Taiwan ticked, the amount due and the next person', async () => {
    const { el } = await setup();
    expect(heading(el)).toBe('交給小明');
    const info = text(el.querySelector('[data-testid="deliver-info"]'));
    expect(info).toContain('店到店・7-ELEVEN 松江門市');
    expect(info).toContain('週末取貨');
    expect(info).toContain('王小明・0912-345-678');
    expect(info).toContain('LINE・xiaoming');
    expect(info).toContain('部分付款・應補 NT$85');
    expect(info).toContain('缺貨可換 12 枚入');
    expect(box(el, 'a-dom').checked).toBe(true);
    // Not in Taiwan yet: listed under its own heading, with no box to tick.
    expect(box(el, 'a-ovs')).toBeNull();
    expect(text(el.querySelector('[data-item="a-ovs"]'))).toContain('還沒到台灣，現在不能交給他');
    expect(text(el)).toContain('還沒國內抵達的 1 件');
    expect(el.querySelector('[data-item="a-un"]')).toBeNull();
    expect(due(el)).toEqual(['應補（向小明收）', 'NT$85']);
    expect(text(submitButton(el))).toBe('標記這 2 件為發送完成');
    expect(text(el.querySelector('[data-testid="deliver-next"]'))).toBe(
      '下一位：Mia（1 件已到國內）',
    );
  });

  it('warns about a report that waits, and does not fill it in again', async () => {
    const { el, orders, params, settle } = await setup();
    orders['a'] = create(OrderSchema, {
      ...orders['a'],
      summary: create(PaymentSummarySchema, { difference: 85n, pendingAmount: 85n }),
      payments: [
        create(PaymentSchema, { id: 'p1', amount: 85n, status: PaymentRecordStatus.PENDING }),
      ],
    });
    params.next(convertToParamMap({ orderId: 'a' }));
    await settle();
    expect(text(el.querySelector('[data-testid="deliver-pending"]'))).toContain(
      '有 1 筆 NT$85 待確認',
    );
    recordPayment(el)?.click();
    await settle();
    expect((document.querySelector('[data-testid="pay-amount"]') as HTMLInputElement).value).toBe(
      '',
    );
  });

  describe('deciding a report that waits', () => {
    async function waiting(difference = 85n, opts: Setup = {}) {
      const t = await setup(opts);
      const before = create(OrderSchema, {
        ...t.orders['a'],
        summary: create(PaymentSummarySchema, { difference, pendingAmount: 85n }),
        payments: [
          create(PaymentSchema, {
            id: 'p1',
            method: PaymentMethod.TRANSFER,
            accountLast5: '40217',
            amount: 85n,
            paidAt: timestampFromDate(new Date('2026-11-14T12:14:00Z')),
            status: PaymentRecordStatus.PENDING,
          }),
        ],
      });
      t.orders['a'] = before;
      t.params.next(convertToParamMap({ orderId: 'a' }));
      await t.settle();
      const after = (status: PaymentRecordStatus) =>
        create(OrderSchema, {
          ...before,
          summary: create(PaymentSummarySchema, { difference: difference - 85n }),
          payments: [{ ...before.payments[0], status }],
        });
      const button = (label: string) =>
        [...t.el.querySelectorAll<HTMLButtonElement>('[data-payment="p1"] button')].find(
          (b) => text(b) === label,
        ) as HTMLButtonElement;
      return { ...t, after, button };
    }

    it('confirms it on an archived group buy too', async () => {
      const { manager, settle, after, button } = await waiting(85n, {
        status: LifecycleStatus.ARCHIVED,
      });
      expect(button('退回').disabled).toBe(false);
      expect(button('確認').disabled).toBe(false);
      manager.confirmPayment.mockResolvedValue({ order: after(PaymentRecordStatus.CONFIRMED) });
      button('確認').click();
      await settle();
      expect(manager.confirmPayment).toHaveBeenCalledExactlyOnceWith('p1', 85n);
    });

    it('confirms it with the amount on screen and keeps the ticks', async () => {
      const { el, manager, toast, settle, after, button } = await waiting();
      box(el, 'a-dom').click();
      await settle();
      const ticked = box(el, 'a-dom').checked;
      manager.confirmPayment.mockResolvedValue({ order: after(PaymentRecordStatus.CONFIRMED) });
      button('確認').click();
      await settle();
      expect(manager.confirmPayment).toHaveBeenCalledExactlyOnceWith('p1', 85n);
      // The record keeps its row until the page is left, with no button where 確認 was.
      expect(text(el.querySelector('[data-payment="p1"] ui-tag'))).toBe('已確認');
      expect(el.querySelector('[data-payment="p1"] button')).toBeNull();
      expect(el.querySelector('[data-testid="deliver-due"]')).toBeNull();
      expect(box(el, 'a-dom').checked).toBe(ticked);
      expect(toast.show).toHaveBeenCalledWith('已確認 NT$85');
      expect(manager.refreshPendingPayments).toHaveBeenCalledWith('g1');
    });

    it('opens the reason for sending it back as a sheet on phones', async () => {
      const { button } = await waiting();
      const open = vi
        .spyOn(TestBed.inject(UiDialog), 'open')
        .mockReturnValue({ closed: NEVER } as never);
      button('退回').click();
      expect(open).toHaveBeenCalledExactlyOnceWith(
        PaymentDecisionDialogComponent,
        expect.objectContaining({ sheetOnPhone: true }),
      );
    });

    it('sends it back with the reason, after asking, and keeps the ticks', async () => {
      const { el, manager, settle, after, button } = await waiting();
      box(el, 'a-dom').click();
      await settle();
      const ticked = box(el, 'a-dom').checked;
      manager.rejectPayment.mockResolvedValue({ order: after(PaymentRecordStatus.REJECTED) });
      button('退回').click();
      await settle();
      expect(manager.rejectPayment).not.toHaveBeenCalled();
      const reason = document.querySelector('[role="dialog"] textarea') as HTMLTextAreaElement;
      reason.value = '沒收到';
      reason.dispatchEvent(new Event('input'));
      const send = [...document.querySelectorAll<HTMLButtonElement>('[role="dialog"] button')].find(
        (b) => text(b) === '退回',
      );
      send?.click();
      await settle();
      expect(manager.rejectPayment).toHaveBeenCalledExactlyOnceWith('p1', '沒收到');
      expect(text(el.querySelector('[data-payment="p1"] ui-tag'))).toBe('已退回');
      expect(el.querySelector('[data-payment="p1"] button')).toBeNull();
      expect(box(el, 'a-dom').checked).toBe(ticked);
      expect(manager.refreshPendingPayments).toHaveBeenCalledWith('g1');
    });

    it('says why confirming failed and reads the order again', async () => {
      const { el, manager, settle, button } = await waiting();
      manager.confirmPayment.mockRejectedValue(new ConnectError('金額改過了', Code.Aborted));
      const reads = manager.getOrder.mock.calls.length;
      button('確認').click();
      await settle();
      expect(text(el.querySelector('[data-testid="payment-error"]'))).not.toBe('');
      expect(manager.getOrder.mock.calls.length).toBe(reads + 1);
    });

    describe('with a second report waiting below it', () => {
      async function two() {
        const t = await waiting();
        const p2 = create(PaymentSchema, {
          id: 'p2',
          method: PaymentMethod.TRANSFER,
          amount: 500n,
          status: PaymentRecordStatus.PENDING,
        });
        const both = (first: PaymentRecordStatus) =>
          create(OrderSchema, {
            ...t.orders['a'],
            payments: [{ ...t.orders['a'].payments[0], status: first }, p2],
          });
        t.orders['a'] = both(PaymentRecordStatus.PENDING);
        t.params.next(convertToParamMap({ orderId: 'a' }));
        await t.settle();
        /** 確認 in the list's first row: what a second click at the same spot hits. */
        const firstConfirm = () =>
          [...(reports(t.el)[0]?.querySelectorAll('button') ?? [])].find((b) => text(b) === '確認');
        return { ...t, both, firstConfirm };
      }

      it('confirms one record when 確認 is clicked again where the first one was', async () => {
        const { el, manager, settle, both, firstConfirm } = await two();
        manager.confirmPayment.mockResolvedValue({ order: both(PaymentRecordStatus.CONFIRMED) });
        firstConfirm()?.click();
        await settle();
        firstConfirm()?.click();
        await settle();
        expect(manager.confirmPayment).toHaveBeenCalledExactlyOnceWith('p1', 85n);
        const rows = reports(el);
        expect(rows[0].getAttribute('data-payment')).toBe('p1');
        expect(text(rows[0].querySelector('ui-tag'))).toBe('已確認');
        expect(rows[1].querySelectorAll('button').length).toBe(2);
      });

      it('disables every button while a confirm is in flight, and again after a failure', async () => {
        const { el, manager, settle, firstConfirm } = await two();
        let fail: (err: unknown) => void = () => undefined;
        manager.confirmPayment.mockReturnValue(new Promise((_, reject) => (fail = reject)));
        firstConfirm()?.click();
        await settle();
        const buttons = () => [...el.querySelectorAll<HTMLButtonElement>('[data-payment] button')];
        expect(buttons().length).toBe(4);
        expect(buttons().every((b) => b.disabled)).toBe(true);
        fail(new ConnectError('down', Code.Unavailable));
        await settle();
        expect(buttons().length).toBe(4);
        expect(buttons().every((b) => !b.disabled)).toBe(true);
      });
    });

    it('lists it even when nothing is owed any more', async () => {
      const { el, button } = await waiting(0n);
      const row = el.querySelector('[data-payment="p1"]');
      expect(Array.from(row?.querySelectorAll('dl > div') ?? []).map(text)).toEqual([
        '待確認・轉帳NT$85',
        '後五碼40217',
      ]);
      expect(text(row)).toContain('2026/11/14 20:14 回報');
      expect(text(el.querySelector('[role="region"][aria-label="付款"] h3'))).toBe('待確認的付款');
      expect(button('確認')).toBeDefined();
      expect(recordPayment(el)).toBeUndefined();
      expect(due(el)).toBeNull();
    });
  });

  it('hides the amount due when nothing is owed', async () => {
    const { el, orders, params, settle } = await setup();
    orders['a'] = create(OrderSchema, {
      ...orders['a'],
      summary: create(PaymentSummarySchema, { difference: 0n }),
    });
    params.next(convertToParamMap({ orderId: 'a' }));
    await settle();
    expect(el.querySelector('[data-testid="deliver-due"]')).toBeNull();
  });

  it('sends only the ticked item IDs', async () => {
    const { el, manager, settle } = await setup();
    submitButton(el).click();
    await settle();
    expect(manager.markOrderDelivered).toHaveBeenCalledWith('a', ['a-dom']);
  });

  it('leaves the placing of its bottom bar to the shared one, the button over the small print', async () => {
    const { el } = await setup();
    const bar = submitButton(el).parentElement as HTMLElement;
    expect(bar.tagName).toBe('FOOTER');
    expect(bar.classList).toContain('ui-bottom-bar--column');
    // In the side column of a wide screen the button still fills the width.
    expect(submitButton(el).classList).toContain('ui-btn--wide');
  });

  it('disables the button with nothing ticked and never calls the server', async () => {
    const { el, fixture, manager, settle } = await setup();
    box(el, 'a-dom').click();
    await settle();
    expect(submitButton(el).disabled).toBe(true);
    expect(text(submitButton(el))).toBe('標記這 0 件為發送完成');
    submitButton(el).click();
    // Even called directly, an empty list (「every item in Taiwan」 to the server) is never sent.
    await fixture.componentInstance['submit']();
    await settle();
    expect(manager.markOrderDelivered).not.toHaveBeenCalled();
  });

  it('lets overseas items be ticked with 海外交付 and unticks them when it goes off', async () => {
    const { el, manager, settle } = await setup();
    expect(text(toggle(el))).toBe('他在海外直接拿貨？');
    toggle(el).click();
    await settle();
    expect(text(toggle(el))).toBe('取消海外交付');
    expect(text(el)).toContain('可以勾選還沒到國內的商品了。');
    expect(box(el, 'a-ovs').disabled).toBe(false);
    expect(box(el, 'a-ovs').checked).toBe(false);
    expect(text(el.querySelector('[data-item="a-ovs"]'))).toContain('海外交付');
    box(el, 'a-ovs').click();
    await settle();
    expect(text(submitButton(el))).toBe('標記這 3 件為發送完成');
    submitButton(el).click();
    await settle();
    expect(manager.markOrderDelivered).toHaveBeenCalledWith('a', ['a-dom', 'a-ovs']);
  });

  it('unticks the overseas items when 海外交付 goes off again', async () => {
    const { el, settle } = await setup();
    toggle(el).click();
    await settle();
    box(el, 'a-ovs').click();
    await settle();
    toggle(el).click();
    await settle();
    expect(box(el, 'a-ovs')).toBeNull();
    toggle(el).click();
    await settle();
    expect(box(el, 'a-ovs').checked).toBe(false);
    expect(text(submitButton(el))).toBe('標記這 2 件為發送完成');
  });

  const done = (el: HTMLElement) => el.querySelector('[data-testid="deliver-done"]');
  const goNext = (el: HTMLElement) =>
    el.querySelector<HTMLAnchorElement>('[data-testid="deliver-go-next"]');

  it('stops after delivering, says who got what and offers the next person', async () => {
    const { el, manager, navigate, params, settle } = await setup();
    submitButton(el).click();
    await settle();
    expect(manager.listGroupBuyOrders).toHaveBeenCalledWith(
      expect.objectContaining({ filter: OrderFilter.DELIVERABLE, query: '' }),
    );
    expect(heading(el)).toBe('已出貨給小明');
    expect(text(done(el))).toContain('2 件已標為發送完成');
    expect(text(goNext(el))).toBe('下一位：Mia（1 件）');
    expect(goNext(el)?.getAttribute('href')).toBe('/manage/g/g1/orders/b/deliver');
    expect(text(done(el))).toContain('回訂單列表');
    expect(submitButton(el)).toBeNull();
    expect(navigate).not.toHaveBeenCalled();
    // Going on starts the page afresh for the next person.
    params.next(convertToParamMap({ orderId: 'b' }));
    await settle();
    expect(done(el)).toBeNull();
    expect(heading(el)).toBe('交給Mia');
  });

  it('takes the first person created later when the current order left the list', async () => {
    const { el, manager, orders, settle } = await setup();
    manager.listGroupBuyOrders.mockResolvedValue({
      orders: [makeOrder('z', 0, '更早'), orders['b']],
      pageInfo: { total: 2 },
    });
    submitButton(el).click();
    await settle();
    expect(goNext(el)?.getAttribute('href')).toBe('/manage/g/g1/orders/b/deliver');
  });

  it('says so when nobody is left', async () => {
    const { el, manager, settle } = await setup();
    manager.listGroupBuyOrders.mockResolvedValue({ orders: [], pageInfo: { total: 0 } });
    submitButton(el).click();
    await settle();
    expect(text(done(el))).toContain('沒有其他有貨可出的人');
    expect(goNext(el)).toBeNull();
    expect(done(el)?.querySelector('a')?.getAttribute('href')).toBe('/manage/g/g1/orders');
  });

  it('claims nothing about the others when their list cannot be read', async () => {
    const { el, manager, settle } = await setup();
    manager.listGroupBuyOrders.mockRejectedValue(new ConnectError('no', Code.Unavailable));
    submitButton(el).click();
    await settle();
    expect(heading(el)).toBe('已出貨給小明');
    expect(text(done(el))).not.toContain('沒有其他有貨可出的人');
    expect(goNext(el)).toBeNull();
  });

  it('reads every page of the list', async () => {
    const first = Array.from({ length: 100 }, (_, i) => makeOrder(`p${i}`, i + 2));
    const { manager, el, settle } = await setup({
      pages: [
        { orders: first, total: 101 },
        { orders: [makeOrder('last', 200, 'Zed')], total: 101 },
      ],
    });
    // The current order a (minute 1) is not in the list: the first later one is p0.
    manager.listGroupBuyOrders.mockClear();
    submitButton(el).click();
    await settle();
    const offsets = manager.listGroupBuyOrders.mock.calls.map(
      (c: { page: { offset: number; limit: number } }[]) => [c[0].page.offset, c[0].page.limit],
    );
    expect(offsets).toEqual([
      [0, 100],
      [100, 100],
    ]);
    expect(goNext(el)?.getAttribute('href')).toBe('/manage/g/g1/orders/p0/deliver');
  });

  it('shows the error and stays when delivering fails, and guards double clicks', async () => {
    const { el, manager, navigate, settle } = await setup();
    manager.markOrderDelivered.mockRejectedValueOnce(new ConnectError('不能出貨', Code.Aborted));
    submitButton(el).click();
    submitButton(el).click();
    await settle();
    expect(manager.markOrderDelivered).toHaveBeenCalledTimes(1);
    expect(text(el.querySelector('[data-testid="deliver-error"]'))).toBe('不能出貨');
    expect(navigate).not.toHaveBeenCalled();
    expect(submitButton(el).disabled).toBe(false);
  });

  it('resets the toggle and the ticks when the route moves to the next person', async () => {
    const { el, params, settle } = await setup();
    toggle(el).click();
    await settle();
    box(el, 'a-ovs').click();
    await settle();
    params.next(convertToParamMap({ orderId: 'b' }));
    await settle();
    expect(heading(el)).toBe('交給Mia');
    // Mia has nothing overseas: nothing to ask.
    expect(toggle(el)).toBeNull();
    params.next(convertToParamMap({ orderId: 'a' }));
    await settle();
    expect(text(toggle(el))).toBe('他在海外直接拿貨？');
    expect(box(el, 'a-ovs')).toBeNull();
    params.next(convertToParamMap({ orderId: 'b' }));
    await settle();
    expect(box(el, 'b-dom').checked).toBe(true);
    expect(text(submitButton(el))).toBe('標記這 1 件為發送完成');
  });

  it('opens 記一筆收款 and shows the order it returns', async () => {
    const { el, manager, orders, settle } = await setup();
    manager.addOrderPayment.mockResolvedValue({
      order: create(OrderSchema, {
        ...orders['a'],
        summary: create(PaymentSummarySchema, { difference: 0n }),
      }),
    });
    recordPayment(el)?.click();
    await settle();
    const dialog = document.querySelector('.cdk-overlay-container') as HTMLElement;
    expect(text(dialog)).toContain('記一筆收款');
    // Cash, though the group buy takes transfers too.
    const method = dialog.querySelector<HTMLSelectElement>('[data-testid="pay-method"]');
    expect(text(method?.selectedOptions[0])).toBe('現金');
    const amount = dialog.querySelector<HTMLInputElement>(
      '[data-testid="pay-amount"]',
    ) as HTMLInputElement;
    amount.value = '85';
    amount.dispatchEvent(new Event('input'));
    const record = Array.from(dialog.querySelectorAll('button')).find(
      (b) => text(b) === '記下收款',
    );
    record?.click();
    await settle();
    await settle();
    expect(manager.addOrderPayment).toHaveBeenCalledWith(
      expect.objectContaining({
        payment: expect.objectContaining({ method: PaymentMethod.CASH, amount: 85n }),
      }),
    );
    expect(el.querySelector('[data-testid="deliver-due"]')).toBeNull();
  });

  // Archiving freezes the items, not the money (PY-14).
  it('hands nothing over on an archived group buy, and still records payments', async () => {
    const { el } = await setup({ status: LifecycleStatus.ARCHIVED });
    expect(text(el)).toContain(
      '團購已封存，不能再出貨。付款仍然可以確認與記錄，追蹤號碼也照樣能記。',
    );
    expect(submitButton(el).disabled).toBe(true);
    expect(toggle(el).disabled).toBe(true);
    expect(box(el, 'a-dom').disabled).toBe(true);
    expect(recordPayment(el)?.disabled).toBe(false);
  });

  describe('tracking numbers', () => {
    const block = (el: HTMLElement) =>
      el.querySelector('[data-testid="tracking-numbers"]') as HTMLElement;
    const addButton = (el: HTMLElement) =>
      block(el).querySelector('button[data-act="add"]') as HTMLButtonElement;
    const buttonIn = (root: ParentNode, label: string) =>
      Array.from(root.querySelectorAll<HTMLButtonElement>('button')).find(
        (b) => text(b) === label,
      ) as HTMLButtonElement;
    const typeIn = (root: ParentNode, selector: string, value: string) => {
      const input = root.querySelector<HTMLInputElement>(selector) as HTMLInputElement;
      input.value = value;
      input.dispatchEvent(new Event('input'));
    };

    it('shows the numbers of the order and saves one on its own, apart from 出貨', async () => {
      const { el, manager, settle } = await setup({
        tracking: { a: [tn('t1', 'TW100', '第 1 箱')] },
      });
      expect(text(block(el).querySelector('h3'))).toBe('國內寄出的追蹤號碼');
      expect(text(block(el).querySelector('[data-tracking="t1"]'))).toContain('TW100');
      (block(el).querySelector('button[data-act="add"]') as HTMLButtonElement).click();
      await settle();
      typeIn(block(el), '[data-testid="tracking-number"]', 'TW999');
      typeIn(block(el), '[data-testid="tracking-note"]', '黑貓');
      buttonIn(block(el).querySelector('form') as HTMLFormElement, '新增').click();
      await settle();
      expect(manager.addTrackingNumber).toHaveBeenCalledWith({
        target: { case: 'orderId', value: 'a' },
        number: 'TW999',
        note: '黑貓',
      });
      expect(text(block(el).querySelector('[data-tracking="t9"]'))).toContain('TW999');
      expect(block(el).querySelector('[data-tracking="t1"]')).toBeNull();
      expect(manager.markOrderDelivered).not.toHaveBeenCalled();
      // The ticks and the button are as they were.
      expect(text(submitButton(el))).toBe('標記這 2 件為發送完成');
    });

    it('is the headed sheet with one quiet line while the order has none', async () => {
      const { el } = await setup();
      expect(text(block(el).querySelector('ui-sheet header h3'))).toBe('國內寄出的追蹤號碼');
      expect(text(block(el).querySelector('[data-testid="tracking-empty"]'))).toBe(
        '還沒有追蹤號碼。',
      );
      expect(addButton(el).closest('header')).not.toBeNull();
    });

    it('shows the next order its own numbers and drops a half-typed form', async () => {
      const { el, params, settle } = await setup({
        tracking: { a: [tn('t1', 'A-ONE')], b: [tn('t2', 'B-ONE'), tn('t3', 'B-TWO')] },
      });
      (block(el).querySelector('button[data-act="add"]') as HTMLButtonElement).click();
      await settle();
      typeIn(block(el), '[data-testid="tracking-number"]', 'HALF');
      params.next(convertToParamMap({ orderId: 'b' }));
      await settle();
      expect(heading(el)).toBe('交給Mia');
      expect(
        Array.from(block(el).querySelectorAll('[data-tracking]')).map((r) =>
          r.getAttribute('data-tracking'),
        ),
      ).toEqual(['t2', 't3']);
      expect(block(el).querySelector('form')).toBeNull();
      expect(text(block(el))).not.toContain('A-ONE');
      expect(text(block(el))).not.toContain('HALF');
    });

    it('stays on the page that says it was delivered, with the numbers just recorded', async () => {
      const { el, manager, settle } = await setup({ tracking: { a: [tn('t1', 'A-ONE')] } });
      submitButton(el).click();
      await settle();
      expect(done(el)).not.toBeNull();
      expect(text(block(el).querySelector('[data-tracking="t1"]'))).toContain('A-ONE');
      (block(el).querySelector('button[data-act="add"]') as HTMLButtonElement).click();
      await settle();
      typeIn(block(el), '[data-testid="tracking-number"]', 'TW999');
      buttonIn(block(el).querySelector('form') as HTMLFormElement, '新增').click();
      await settle();
      expect(manager.addTrackingNumber).toHaveBeenCalledWith(
        expect.objectContaining({ target: { case: 'orderId', value: 'a' } }),
      );
      expect(text(block(el))).toContain('TW999');
    });

    it('can be used when the group buy is archived and nothing is left to hand over', async () => {
      const { el, manager, settle } = await setup({ status: LifecycleStatus.ARCHIVED });
      expect(submitButton(el).disabled).toBe(true);
      expect(addButton(el).disabled).toBe(false);
      addButton(el).click();
      await settle();
      typeIn(block(el), '[data-testid="tracking-number"]', 'TW999');
      buttonIn(block(el).querySelector('form') as HTMLFormElement, '新增').click();
      await settle();
      expect(manager.addTrackingNumber).toHaveBeenCalledTimes(1);
      expect(text(block(el))).toContain('TW999');
    });
  });

  it('shows 找不到這筆訂單 and load errors', async () => {
    const { el, params, manager, settle } = await setup();
    params.next(convertToParamMap({ orderId: 'nope' }));
    await settle();
    expect(text(el)).toContain('找不到這筆訂單');
    manager.getOrder.mockRejectedValueOnce(new ConnectError('壞了', Code.Internal));
    params.next(convertToParamMap({ orderId: 'a' }));
    await settle();
    expect(el.querySelector('ui-load-error')).not.toBeNull();
  });
});
