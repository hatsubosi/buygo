import { Code, ConnectError } from '@connectrpc/connect';
import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import {
  ActivatedRoute,
  convertToParamMap,
  provideRouter,
  Router,
  type UrlTree,
} from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  ContactPlatform,
  ContactSchema,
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
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { Busy } from '../../../../core/layout/busy';
import { ManagerService } from '../../../../core/manager/manager.service';
import { OrdersPageComponent, PAGE_SIZE, SEARCH_DELAY_MS } from './orders-page.component';

const order = (id: string, name: string, status: S, extra = {}) =>
  create(OrderSchema, {
    id,
    user: create(UserRefSchema, { id: `u-${id}`, displayName: name }),
    contact: create(ContactSchema, { platform: ContactPlatform.LINE, handle: `${id}-line` }),
    items: [create(OrderItemSchema, { id: `${id}-i`, specId: 's', quantity: 2, status })],
    summary: create(PaymentSummarySchema, { payable: 980n, status: PaymentStatus.UNPAID }),
    ...extra,
  });

const ORDERS = [
  order('o1', '小明', S.ARRIVED_DOMESTIC, {
    pickup: create(PickupSchema, { type: PickupType.SELF }),
    pickupNote: '面交（限雙北）',
  }),
  order('o2', '阿華', S.ARRIVED_OVERSEAS),
];

function res(orders = ORDERS, total = orders.length) {
  return {
    orders,
    pageInfo: { total },
    filterCounts: { 0: 23, [OrderFilter.DELIVERABLE]: 4, [OrderFilter.NOT_FULLY_PAID]: 7 },
  };
}

async function setup(first = res()) {
  const manager = {
    reopenFrame: vi.fn(),
    groupBuy: signal(create(GroupBuySchema, { id: 'g1' })),
    listGroupBuyOrders: vi.fn().mockResolvedValue(first),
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
  const fixture = TestBed.createComponent(OrdersPageComponent);
  fixture.detectChanges();
  await fixture.whenStable();
  fixture.detectChanges();
  return { fixture, el: fixture.nativeElement as HTMLElement, manager };
}

const text = (n: Element | null | undefined) => n?.textContent?.replace(/\s+/g, ' ').trim() ?? '';

afterEach(() => vi.useRealTimers());

describe('OrdersPageComponent', () => {
  it('shows the chips with the server counts and one row per order', async () => {
    const { el, manager } = await setup();
    expect(manager.listGroupBuyOrders).toHaveBeenCalledWith({
      groupBuyId: 'g1',
      filter: OrderFilter.UNSPECIFIED,
      query: '',
      page: { limit: PAGE_SIZE, offset: 0 },
    });
    expect(
      Array.from(
        el.querySelectorAll<HTMLButtonElement>('[role="group"][aria-label="篩選訂單"] button'),
      ).map(text),
    ).toEqual(['全部 23', '有貨可出 4', '未付清 7', '還沒選取貨方式 0', '待填超商資料 0']);
    const first = el.querySelector('tr[data-order="o1"]');
    expect(text(first?.querySelector('th'))).toBe('小明LINE・o1-line');
    expect(text(first)).toContain('NT$980');
    expect(text(first)).toContain('自取面交（限雙北）');
    expect(first?.querySelector('ui-stations')?.getAttribute('aria-label')).toBe('國內抵達 2');
    expect(el.textContent).toContain('顯示 2 人，共 2 人。');
  });

  it('opens the order from its name, and from anywhere on its row but a button', async () => {
    const { el } = await setup();
    const router = TestBed.inject(Router);
    const navigate = vi.spyOn(router, 'navigate').mockResolvedValue(true);
    const followed = vi.spyOn(router, 'navigateByUrl').mockResolvedValue(true);
    const row = el.querySelector('tr[data-order="o1"]') as HTMLElement;
    // No 調整訂單 button: the name is the link.
    expect(row.querySelector('th a')?.getAttribute('href')).toBe('/manage/g/g1/orders/o1');
    expect(text(row)).not.toContain('調整訂單');
    (row.querySelector('td') as HTMLElement).click();
    expect(navigate).toHaveBeenCalledExactlyOnceWith(['/manage/g', 'g1', 'orders', 'o1']);
    // 出貨 goes its own way.
    row.querySelector<HTMLElement>('a[href$="/deliver"]')?.click();
    expect(followed).toHaveBeenCalledTimes(1);
    expect(router.serializeUrl(followed.mock.calls[0][0] as UrlTree)).toBe(
      '/manage/g/g1/orders/o1/deliver',
    );
    expect(navigate).toHaveBeenCalledTimes(1);
  });

  it('shows each person as one block below the table width, with the same links', async () => {
    const { el } = await setup();
    const list = el.querySelector('[data-testid="orders-list"]') as HTMLElement;
    const blocks = Array.from(list.querySelectorAll('[data-order]'));
    expect(blocks.map((b) => b.getAttribute('data-order'))).toEqual(['o1', 'o2']);
    const [o1, o2] = blocks;
    const top = o1.querySelector('a') as HTMLAnchorElement;
    expect(top.getAttribute('href')).toBe('/manage/g/g1/orders/o1');
    // The link opens the order: it ends in the arrow every list shares.
    expect(blocks.every((b) => b.querySelector('a.top')?.classList.contains('ui-go'))).toBe(true);
    expect(text(top)).toBe('小明 NT$980 LINE・o1-line，自取，2 件');
    expect(o1.querySelector('ui-stations')?.getAttribute('aria-label')).toBe('國內抵達 2');
    expect(text(o1)).toContain('尚未付款');
    expect(o1.querySelector('a[href$="/deliver"]')?.textContent?.trim()).toBe('出貨');
    // Nothing chosen yet is said in the block too.
    expect(text(o2.querySelector('a'))).toContain('還沒選取貨方式');
    expect(o2.querySelector('a[href$="/deliver"]')).toBeNull();
    expect(text(o2)).toContain('沒有已到國內的商品');
  });

  it('offers 出貨 only for orders with goods arrived in Taiwan, and says so for the others', async () => {
    const { el } = await setup();
    const o1 = el.querySelector('tr[data-order="o1"] a[href$="/deliver"]');
    expect(o1?.tagName).toBe('A');
    // 出貨 is not the page's main action: the row itself leads to the order.
    expect(o1?.classList).toContain('ui-btn--secondary');
    expect(o1?.getAttribute('href')).toBe('/manage/g/g1/orders/o1/deliver');
    const o2 = el.querySelector('tr[data-order="o2"]') as HTMLElement;
    expect(o2.querySelector('a[href$="/deliver"], button')).toBeNull();
    expect(text(o2.querySelector('td:last-child'))).toBe('沒有已到國內的商品');
  });

  it('puts a decorative magnifier in the search field, keeping the label', async () => {
    const { el } = await setup();
    const field = el.querySelector('[data-testid="orders-search"]')?.closest('label');
    expect(field?.querySelector('ui-icon[aria-hidden="true"]')).toBeTruthy();
    expect(text(field)).toBe('搜尋成員或聯絡方式');
    expect(el.querySelector('[data-testid="orders-search"]')?.getAttribute('placeholder')).toBe(
      '搜尋成員或聯絡方式',
    );
  });

  it('reads again with the chosen filter and, after a pause, the search', async () => {
    const { el, fixture, manager } = await setup();
    el.querySelectorAll<HTMLButtonElement>(
      '[role="group"][aria-label="篩選訂單"] button',
    )[2].click();
    await fixture.whenStable();
    expect(manager.listGroupBuyOrders).toHaveBeenLastCalledWith(
      expect.objectContaining({ filter: OrderFilter.NOT_FULLY_PAID, query: '' }),
    );
    vi.useFakeTimers();
    const input = el.querySelector<HTMLInputElement>('[data-testid="orders-search"]');
    if (!input) throw new Error('no search');
    input.value = ' 小明 ';
    input.dispatchEvent(new Event('input'));
    vi.advanceTimersByTime(SEARCH_DELAY_MS - 1);
    expect(manager.listGroupBuyOrders).toHaveBeenCalledTimes(2);
    vi.advanceTimersByTime(1);
    expect(manager.listGroupBuyOrders).toHaveBeenCalledTimes(3);
    expect(manager.listGroupBuyOrders).toHaveBeenLastCalledWith(
      expect.objectContaining({ filter: OrderFilter.NOT_FULLY_PAID, query: '小明' }),
    );
  });

  it('keeps the rows on screen while another filter is read, as a read-again and not a first load', async () => {
    // On the class, so the first read is watched too.
    const reread = vi.spyOn(Busy.prototype, 'reread');
    const { el, fixture, manager } = await setup();
    // The first read had nothing on screen: it is not a read-again.
    expect(reread).not.toHaveBeenCalled();
    let answer!: (value: ReturnType<typeof res>) => void;
    manager.listGroupBuyOrders.mockReturnValue(new Promise((resolve) => (answer = resolve)));
    el.querySelectorAll<HTMLButtonElement>(
      '[role="group"][aria-label="篩選訂單"] button',
    )[2].click();
    fixture.detectChanges();
    expect(reread).toHaveBeenCalledTimes(1);
    expect(el.querySelector('ui-skeleton')).toBeNull();
    expect(el.querySelector('tr[data-order="o1"]')).not.toBeNull();
    expect(el.querySelector('[data-testid="orders-table"]')?.closest('.ui-reread')).not.toBeNull();
    expect(el.querySelector('[data-testid="orders-list"]')?.classList).toContain('ui-reread');
    answer(res());
    await fixture.whenStable();
    reread.mockRestore();
  });

  it('reads the next page from where the list ends', async () => {
    const { el, fixture, manager } = await setup(res(ORDERS, 3));
    manager.listGroupBuyOrders.mockResolvedValueOnce(res([order('o3', '小美', S.ORDERED)], 3));
    const more = Array.from(el.querySelectorAll<HTMLButtonElement>('button')).find(
      (b) => text(b) === '載入更多',
    );
    more?.click();
    await fixture.whenStable();
    fixture.detectChanges();
    expect(manager.listGroupBuyOrders).toHaveBeenLastCalledWith(
      expect.objectContaining({ page: { limit: PAGE_SIZE, offset: 2 } }),
    );
    expect(el.querySelectorAll('tbody tr')).toHaveLength(3);
    expect(el.textContent).toContain('顯示 3 人，共 3 人。');
  });

  it('shows no numbers when the list cannot be read, says why, and reads the head again too', async () => {
    const { el, manager, fixture } = await setup();
    const chips = () =>
      Array.from(
        el.querySelectorAll<HTMLButtonElement>('[role="group"][aria-label="篩選訂單"] button'),
      ).map(text);
    const pick = async (n: number) => {
      el.querySelectorAll<HTMLButtonElement>('[role="group"][aria-label="篩選訂單"] button')[
        n
      ].click();
      await fixture.whenStable();
      fixture.detectChanges();
    };
    manager.listGroupBuyOrders.mockRejectedValueOnce(
      new ConnectError('資料庫維護中', Code.ResourceExhausted),
    );
    await pick(1);
    expect(chips()).toEqual(['全部', '有貨可出', '未付清', '還沒選取貨方式', '待填超商資料']);
    expect(text(el.querySelector('h2'))).toBe('訂單');
    expect(text(el.querySelector('ui-load-error'))).toBe('讀取失敗資料庫維護中再試一次');

    el.querySelector<HTMLButtonElement>('ui-load-error button')?.click();
    await fixture.whenStable();
    fixture.detectChanges();
    expect(manager.reopenFrame).toHaveBeenLastCalledWith('g1');
    expect(chips()[0]).toBe('全部 23');
  });

  it('narrows the heading in the header that holds 替別人建單', async () => {
    const { el } = await setup();
    const header = el.querySelector('ui-page-header')!;
    expect(header.querySelector('[uiPageActions]')?.textContent?.trim()).toBe('替別人建單');
    expect(getComputedStyle(header).getPropertyValue('--ui-page-heading-basis').trim()).toBe('3em');
  });

  it('offers no search or filter for a group buy that is not there', async () => {
    const { el, manager, fixture } = await setup();
    manager.listGroupBuyOrders.mockRejectedValueOnce(new ConnectError('x', Code.NotFound));
    el.querySelectorAll<HTMLButtonElement>(
      '[role="group"][aria-label="篩選訂單"] button',
    )[1].click();
    await fixture.whenStable();
    fixture.detectChanges();
    expect(el.querySelector('ui-not-found')).not.toBeNull();
    expect(el.querySelector('[role="group"], input[type="search"], h2')).toBeNull();
    expect(el.textContent).not.toContain('替別人建單');
  });

  it('clears the search and the filter from an empty result', async () => {
    const { el, fixture, manager } = await setup();
    const settle = async () => {
      fixture.detectChanges();
      await fixture.whenStable();
      await new Promise((r) => setTimeout(r));
      fixture.detectChanges();
    };
    manager.listGroupBuyOrders.mockResolvedValue(res([]));
    el.querySelectorAll<HTMLButtonElement>(
      '[role="group"][aria-label="篩選訂單"] button',
    )[2].click();
    await settle();
    const box = el.querySelector('[data-testid="orders-search"]') as HTMLInputElement;
    box.value = 'zzz';
    box.dispatchEvent(new Event('input'));
    await new Promise((r) => setTimeout(r, SEARCH_DELAY_MS + 20));
    await settle();
    expect(text(el.querySelector('ui-empty'))).toBe('沒有符合的訂單清除篩選');
    manager.listGroupBuyOrders.mockResolvedValue(res());
    el.querySelector<HTMLButtonElement>('ui-empty button')?.click();
    await settle();
    expect(manager.listGroupBuyOrders).toHaveBeenLastCalledWith(
      expect.objectContaining({ filter: OrderFilter.UNSPECIFIED, query: '' }),
    );
    expect(box.value).toBe('');
    expect(el.querySelectorAll('tr[data-order]')).toHaveLength(2);
  });

  it('has no clear button when nobody has ordered', async () => {
    const { el } = await setup(res([]));
    expect(text(el.querySelector('ui-empty'))).toBe('還沒有人下單');
    expect(el.querySelector('ui-empty button')).toBeNull();
  });

  it('has no clear button for a search of spaces when nobody has ordered', async () => {
    const { el, fixture } = await setup(res([]));
    const box = el.querySelector('[data-testid="orders-search"]') as HTMLInputElement;
    box.value = '  ';
    box.dispatchEvent(new Event('input'));
    await new Promise((r) => setTimeout(r, SEARCH_DELAY_MS + 20));
    await fixture.whenStable();
    fixture.detectChanges();
    expect(text(el.querySelector('ui-empty'))).toBe('還沒有人下單');
    expect(el.querySelector('ui-empty button')).toBeNull();
  });
});
