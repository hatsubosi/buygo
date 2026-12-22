import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { afterEach, describe, expect, it, vi } from 'vitest';

import { LifecycleStatus, PaymentStatus } from '../../core/api/gen/buygo/v1/common_pb';
import { OrderItemStatus, OrderSchema, type Order } from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { RegistrationSchema, type Registration } from '../../core/api/gen/buygo/v1/event_pb';
import { TodoKind, TodoSchema } from '../../core/api/gen/buygo/v1/user_pb';
import { AuthService } from '../../core/auth/auth.service';
import { EventService } from '../../core/event/event.service';
import { GroupBuyService } from '../../core/groupbuy/groupbuy.service';
import { HomeService } from '../../core/home/home.service';
import { QrDrawer } from '../event/checkin-qr/checkin-qr-dialog';
import { OrdersComponent } from './orders.component';

const due = create(OrderSchema, {
  id: 'o1',
  groupBuyId: 'g1',
  groupBuyTitle: '大阪藥妝',
  groupBuyStatus: LifecycleStatus.CLOSED,
  items: [{ quantity: 3, status: OrderItemStatus.ORDERED }],
  summary: {
    status: PaymentStatus.PARTIAL,
    payable: 1065n,
    confirmedAmount: 980n,
    difference: 85n,
  },
});
const quiet = create(OrderSchema, {
  id: 'o2',
  groupBuyId: 'g2',
  groupBuyTitle: '韓國文具',
  groupBuyStatus: LifecycleStatus.ARCHIVED,
  items: [{ quantity: 1, status: OrderItemStatus.DELIVERED }],
  summary: { status: PaymentStatus.PAID, payable: 100n, confirmedAmount: 100n },
});

const reg = create(RegistrationSchema, {
  id: 'r1',
  eventId: 'e1',
  eventTitle: '12/20 桌遊聚會',
  items: [
    { itemName: '入場', quantity: 1 },
    { itemName: '午餐便當', quantity: 1 },
  ],
  discount: 50n,
  eventStatus: LifecycleStatus.OPEN,
  summary: { status: PaymentStatus.UNPAID, payable: 400n, difference: 400n },
});

/** HomeService.groupBuys is ListGroupBuys; the page must not call it. */
const groupBuys = vi.fn(() => Promise.resolve([]));
/** EventService.listEvents is ListEvents; the page must not call it either. */
const listEvents = vi.fn(() => Promise.resolve({ rows: [], total: 0 }));

async function setup(o: {
  registrations?: Registration[];
  orders?: Order[];
  fail?: boolean;
  /** Pages after the first, by offset; total is then the whole count. */
  more?: Order[];
}): Promise<ComponentFixture<OrdersComponent>> {
  const first = o.orders ?? [];
  const total = first.length + (o.more?.length ?? 0);
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      {
        provide: HomeService,
        useValue: {
          todos: () =>
            Promise.resolve([
              create(TodoSchema, { kind: TodoKind.PAY_DIFFERENCE, groupBuyId: 'g1', amount: 85n }),
              create(TodoSchema, { kind: TodoKind.PAY_DIFFERENCE, eventId: 'e1', amount: 400n }),
            ]),
          groupBuys,
        },
      },
      {
        provide: GroupBuyService,
        useValue: {
          getMyOrders: (offset = 0) =>
            o.fail
              ? Promise.reject(new Error('boom'))
              : Promise.resolve({
                  orders: offset === 0 ? first : (o.more ?? []),
                  total,
                }),
        },
      },
      {
        provide: EventService,
        useValue: {
          getMyRegistrations: () =>
            Promise.resolve({
              rows: o.registrations ?? [],
              total: o.registrations?.length ?? 0,
            }),
          listEvents,
        },
      },
      { provide: AuthService, useValue: { whenReady: () => Promise.resolve() } },
      { provide: QrDrawer, useValue: { draw: vi.fn().mockResolvedValue(undefined) } },
    ],
  });
  const fixture = TestBed.createComponent(OrdersComponent);
  await fixture.whenStable();
  fixture.detectChanges();
  return fixture;
}

const root = (f: ComponentFixture<OrdersComponent>) => f.nativeElement as HTMLElement;
/** One entry per order or registration; `within` narrows to one of the two lists. */
const entries = (f: ComponentFixture<OrdersComponent>, within = '') => [
  ...root(f).querySelectorAll<HTMLElement>(`${within} app-order-entry`),
];
/** The link that opens the entry: the row, its first link. */
const rowOf = (entry: Element | undefined) => entry?.querySelector('a');
/** The group buy's or event's status, at the right of the row. */
const statusOf = (entry: Element) => entry.querySelector('ui-tag[uirowend]')?.textContent?.trim();
const qrOf = (el: Element | null | undefined) =>
  [...(el?.querySelectorAll('button') ?? [])].find((b) => b.textContent?.trim() === '報到 QR');

describe('OrdersComponent', () => {
  afterEach(() => {
    document.querySelectorAll('.cdk-overlay-container').forEach((c) => c.replaceChildren());
  });

  it('lists the orders in the server order with the todo one in a colour block', async () => {
    const f = await setup({ orders: [due, quiet] });
    const cards = entries(f);
    expect(cards).toHaveLength(2);
    expect(rowOf(cards[0])?.getAttribute('href')).toBe('/g/g1/order');
    const block = cards[0].querySelector('[data-testid="todo-block"]');
    expect(block?.textContent).toContain('請補款 NT$85');
    expect(block?.classList).toContain('now--warn');
    expect(cards[1].querySelector('[data-testid="todo-block"]')).toBeNull();
    expect(root(f).querySelector('#orders-group-buys')?.textContent).toContain('團購 2');
  });

  it('gives what has to be done its own link, outside the link of the row', async () => {
    const f = await setup({ orders: [due, quiet], registrations: [reg] });
    const [first, second] = entries(f, '[data-testid="order-cards"]');
    const go = first.querySelector('[data-testid="todo-block"] a');
    expect(go?.textContent?.trim()).toBe('回報付款');
    expect(go?.getAttribute('href')).toBe('/g/g1/order/pay');
    expect(rowOf(first)?.contains(go ?? null)).toBe(false);
    expect(second.querySelectorAll('a')).toHaveLength(1);
    const event = entries(f, '[data-testid="event-cards"]')[0];
    expect(event.querySelector('[data-testid="todo-block"] a')?.getAttribute('href')).toBe(
      '/e/e1/pay',
    );
  });

  it('shows the cover of the group buy or event, and its first character on a colour when there is none', async () => {
    const pictured = create(OrderSchema, {
      id: 'o9',
      groupBuyId: 'g9',
      groupBuyTitle: '東京零食',
      groupBuyCoverImageUrl: 'https://img.example.com/covers/g9.webp',
    });
    const event = create(RegistrationSchema, {
      id: 'r9',
      eventId: 'e9',
      eventTitle: '桌遊聚會',
      eventCoverImageUrl: 'https://img.example.com/covers/e9.webp',
    });
    const f = await setup({ orders: [pictured, quiet], registrations: [event] });
    const [first, second] = entries(f, '[data-testid="order-cards"]');
    expect(first.querySelector('app-product-image img')?.getAttribute('src')).toBe(
      'https://img.example.com/covers/g9.webp',
    );
    expect(second.querySelector('app-product-image img')).toBeNull();
    expect(second.querySelector('app-product-image')?.textContent?.trim()).toBe('韓');
    const row = entries(f, '[data-testid="event-cards"]')[0];
    expect(row.querySelector('app-product-image img')?.getAttribute('src')).toBe(
      'https://img.example.com/covers/e9.webp',
    );
  });

  it('puts 活動 first only when the registrations alone have something to act on', async () => {
    const order = (f: ComponentFixture<OrdersComponent>) =>
      [...root(f).querySelectorAll('section')].map((s) => s.getAttribute('aria-labelledby'));
    expect(order(await setup({ orders: [quiet], registrations: [reg] }))).toEqual([
      'orders-events',
      'orders-group-buys',
    ]);
    TestBed.resetTestingModule();
    expect(order(await setup({ orders: [due, quiet], registrations: [reg] }))).toEqual([
      'orders-group-buys',
      'orders-events',
    ]);
    TestBed.resetTestingModule();
    expect(order(await setup({ orders: [quiet] }))).toEqual(['orders-group-buys', 'orders-events']);
  });

  it('tags each order with its group buy status from the order, archived included', async () => {
    groupBuys.mockClear();
    const f = await setup({ orders: [due, quiet] });
    expect(entries(f).map(statusOf)).toEqual(['已截止', '已封存']);
    expect(groupBuys).not.toHaveBeenCalled();
  });

  it('tags each registration with its event status from the registration, archived included', async () => {
    listEvents.mockClear();
    groupBuys.mockClear();
    const withStatus = (id: string, status: LifecycleStatus, deadlineMs?: number) =>
      create(RegistrationSchema, {
        id,
        eventId: id,
        eventTitle: id,
        eventStatus: status,
        eventRegistrationDeadline: deadlineMs ? timestampFromDate(new Date(deadlineMs)) : undefined,
      });
    const f = await setup({
      registrations: [
        withStatus('open', LifecycleStatus.OPEN, Date.now() + 33 * 24 * 60 * 60 * 1000 + 60_000),
        withStatus('closed', LifecycleStatus.CLOSED),
        withStatus('archived', LifecycleStatus.ARCHIVED),
      ],
    });
    expect(entries(f, '[data-testid="event-cards"]').map(statusOf)).toEqual([
      '開放中 · 還有 33 天',
      '已截止',
      '已封存',
    ]);
    expect(listEvents).not.toHaveBeenCalled();
    expect(groupBuys).not.toHaveBeenCalled();
  });

  it('never asks for the public event list', async () => {
    listEvents.mockClear();
    await setup({ orders: [due], registrations: [reg] });
    expect(listEvents).not.toHaveBeenCalled();
  });

  it('says 還沒有 in the events section', async () => {
    const f = await setup({ orders: [quiet] });
    expect(root(f).querySelector('#orders-events')?.textContent).toContain('活動 0');
    expect(
      root(f).querySelector('section[aria-labelledby="orders-events"] p')?.textContent,
    ).toContain('還沒有');
  });

  it('lists the registrations under 活動, with what to pay in the colour block', async () => {
    const f = await setup({ orders: [quiet], registrations: [reg] });
    expect(root(f).querySelector('#orders-events')?.textContent).toContain('活動 1');
    const card = entries(f, '[data-testid="event-cards"]')[0];
    expect(rowOf(card)?.getAttribute('href')).toBe('/e/e1');
    expect(card?.textContent).toContain('12/20 桌遊聚會');
    expect(card?.textContent).toContain('開放中');
    expect(card?.textContent).toContain('入場 ×1、午餐便當 ×1 · 2 個項目折 NT$50');
    expect(card?.textContent).toContain('應付 NT$400');
    expect(card?.querySelector('[data-testid="todo-block"]')?.textContent).toContain(
      '請付款 NT$400',
    );
  });

  it('gives a registration with a check-in code its 報到 QR, beside the card link', async () => {
    const withCode = create(RegistrationSchema, {
      id: reg.id,
      eventId: reg.eventId,
      eventTitle: reg.eventTitle,
      items: reg.items,
      summary: reg.summary,
      checkinCode: 'code-7',
      user: { displayName: '小明' },
    });
    const f = await setup({ registrations: [withCode] });
    const li = root(f).querySelector('[data-testid="event-cards"] li');
    const qr = qrOf(li);
    expect(qr?.getAttribute('aria-label')).toBe('報到 QR：12/20 桌遊聚會');
    expect(qr?.closest('a')).toBeNull();
    qr?.click();
    await f.whenStable();
    f.detectChanges();
    const shown = document.querySelector('.cdk-overlay-container [data-testid="checkin-qr"]');
    expect(shown?.getAttribute('data-checkin-url')).toBe(`${location.origin}/checkin/code-7`);
  });

  it('has no 報到 QR on a registration without a code', async () => {
    const f = await setup({ registrations: [reg] });
    expect(entries(f)).toHaveLength(1);
    expect(qrOf(root(f))).toBeUndefined();
  });

  it('gives a group buy order with a pickup code its 取貨 QR, unless archived', async () => {
    const open = create(OrderSchema, {
      id: 'o1',
      groupBuyId: 'g1',
      groupBuyTitle: '大阪藥妝',
      groupBuyStatus: LifecycleStatus.CLOSED,
      pickupCode: 'code-9',
      user: { displayName: '小明' },
    });
    const archived = create(OrderSchema, {
      id: 'o2',
      groupBuyId: 'g2',
      groupBuyTitle: '韓國文具',
      groupBuyStatus: LifecycleStatus.ARCHIVED,
      pickupCode: 'code-8',
    });
    const without = create(OrderSchema, {
      id: 'o3',
      groupBuyId: 'g3',
      groupBuyTitle: '沒有碼',
      groupBuyStatus: LifecycleStatus.OPEN,
    });
    const f = await setup({ orders: [open, archived, without] });
    const buttons = [...root(f).querySelectorAll('[data-testid="order-cards"] button')];
    expect(buttons.map((b) => b.getAttribute('aria-label'))).toEqual(['取貨 QR：大阪藥妝']);
    expect(buttons[0].closest('a')).toBeNull();
    (buttons[0] as HTMLButtonElement).click();
    await f.whenStable();
    f.detectChanges();
    const shown = document.querySelector('.cdk-overlay-container [data-testid="pickup-qr"]');
    expect(shown?.getAttribute('data-pickup-url')).toBe(`${location.origin}/pickup/code-9`);
  });

  it('shows the registrations even without any order', async () => {
    const f = await setup({ orders: [], registrations: [reg] });
    expect(root(f).querySelector('ui-empty')).toBeNull();
    expect(root(f).querySelector('#orders-group-buys')?.textContent).toContain('團購 0');
    expect(entries(f)).toHaveLength(1);
  });

  it('explains an empty list instead of a blank page', async () => {
    const f = await setup({ orders: [] });
    expect(root(f).querySelector('ui-empty')?.textContent).toContain('還沒有訂單');
    expect(entries(f)).toHaveLength(0);
  });

  it('offers a retry when loading fails', async () => {
    const f = await setup({ fail: true });
    expect(root(f).querySelector('ui-load-error')?.textContent).toContain('讀取失敗');
  });

  it('loads the next page after the first and counts all of them', async () => {
    const f = await setup({ orders: [due], more: [quiet] });
    expect(
      root(f).querySelector('#orders-group-buys')?.textContent?.replace(/\s+/g, ' ').trim(),
    ).toBe('團購 2 個');
    expect(entries(f)).toHaveLength(1);
    const more = [...root(f).querySelectorAll('button')].find(
      (b) => b.textContent?.trim() === '載入更多',
    );
    if (!more) throw new Error('missing 載入更多');
    more.click();
    await f.whenStable();
    f.detectChanges();
    const titles = entries(f).map((e) => rowOf(e)?.querySelector('strong')?.textContent);
    expect(titles).toEqual(['大阪藥妝', '韓國文具']);
    expect(root(f).textContent).not.toContain('載入更多');
  });

  it('has no 載入更多 when one page holds every order', async () => {
    const f = await setup({ orders: [due, quiet] });
    expect(root(f).textContent).not.toContain('載入更多');
  });
});
