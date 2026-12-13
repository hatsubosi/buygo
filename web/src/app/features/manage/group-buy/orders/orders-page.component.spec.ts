import { Code, ConnectError } from '@connectrpc/connect';
import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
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
    expect(Array.from(el.querySelectorAll('.chip')).map(text)).toEqual([
      '全部 23',
      '有貨可出 4',
      '未付清 7',
      '還沒選取貨方式 0',
      '待填超商資料 0',
    ]);
    const first = el.querySelector('tr[data-order="o1"]');
    expect(text(first?.querySelector('th'))).toBe('小明LINE・o1-line');
    expect(text(first)).toContain('NT$980');
    expect(text(first)).toContain('自取面交（限雙北）');
    expect(text(first)).toContain('國內抵達 2');
    expect(text(el.querySelector('.foot'))).toBe('顯示 2 / 2 人');
  });

  it('enables 出貨 only for orders with goods arrived in Taiwan', async () => {
    const { el } = await setup();
    const o1 = el.querySelector('tr[data-order="o1"] a[href$="/deliver"]');
    expect(o1?.tagName).toBe('A');
    expect(o1?.classList).toContain('ui-btn--primary');
    expect(o1?.getAttribute('href')).toBe('/manage/g/g1/orders/o1/deliver');
    const o2 = el.querySelector<HTMLButtonElement>('tr[data-order="o2"] button[disabled]');
    expect(text(o2)).toBe('出貨');
    expect(o2?.classList).toContain('ui-btn--secondary');
    expect(o2?.title).toBe('沒有已到國內的商品');
    expect(text(el.querySelector('#why-o2'))).toBe('沒有已到國內的商品');
  });

  it('opens the rest of one order on a phone', async () => {
    const { el, fixture } = await setup();
    const row = (id: string) => el.querySelector(`tr[data-order="${id}"]`) as HTMLElement;
    const opener = row('o1').querySelector<HTMLButtonElement>('.opener') as HTMLButtonElement;
    expect(opener.getAttribute('aria-label')).toBe('小明的其他資料');
    expect(opener.getAttribute('aria-expanded')).toBe('false');
    opener.click();
    fixture.detectChanges();
    expect(opener.getAttribute('aria-expanded')).toBe('true');
    expect(row('o1').classList).toContain('is-open');
    expect(row('o2').classList).not.toContain('is-open');
    opener.click();
    fixture.detectChanges();
    expect(row('o1').classList).not.toContain('is-open');
  });

  it('puts a decorative magnifier in the search field, keeping the label', async () => {
    const { el } = await setup();
    const field = el.querySelector('label.ui-search');
    expect(field?.querySelector('ui-icon[aria-hidden="true"]')).toBeTruthy();
    expect(text(field?.querySelector('.sr-only'))).toBe('搜尋成員或聯絡方式');
    expect(el.querySelector('[data-testid="orders-search"]')?.getAttribute('placeholder')).toBe(
      '搜尋成員或聯絡方式',
    );
  });

  it('reads again with the chosen filter and, after a pause, the search', async () => {
    const { el, fixture, manager } = await setup();
    el.querySelectorAll<HTMLButtonElement>('.chip')[2].click();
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

  it('reads the next page from where the list ends', async () => {
    const { el, fixture, manager } = await setup(res(ORDERS, 3));
    manager.listGroupBuyOrders.mockResolvedValueOnce(res([order('o3', '小美', S.ORDERED)], 3));
    const more = Array.from(el.querySelectorAll<HTMLButtonElement>('.foot button')).find(
      (b) => text(b) === '載入更多',
    );
    more?.click();
    await fixture.whenStable();
    fixture.detectChanges();
    expect(manager.listGroupBuyOrders).toHaveBeenLastCalledWith(
      expect.objectContaining({ page: { limit: PAGE_SIZE, offset: 2 } }),
    );
    expect(el.querySelectorAll('tbody tr')).toHaveLength(3);
    expect(text(el.querySelector('.foot'))).toBe('顯示 3 / 3 人');
  });

  it('shows no numbers when the list cannot be read, says why, and reads the head again too', async () => {
    const { el, manager, fixture } = await setup();
    const chips = () => Array.from(el.querySelectorAll('.chip')).map(text);
    const pick = async (n: number) => {
      el.querySelectorAll<HTMLButtonElement>('.chip')[n].click();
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

  it('offers no search or filter for a group buy that is not there', async () => {
    const { el, manager, fixture } = await setup();
    manager.listGroupBuyOrders.mockRejectedValueOnce(new ConnectError('x', Code.NotFound));
    el.querySelectorAll<HTMLButtonElement>('.chip')[1].click();
    await fixture.whenStable();
    fixture.detectChanges();
    expect(el.querySelector('ui-not-found')).not.toBeNull();
    expect(el.querySelector('.chips, .ui-search, .bar')).toBeNull();
  });
});
