import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { provideRouter, withComponentInputBinding } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { LifecycleStatus, PaymentStatus } from '../../core/api/gen/buygo/v1/common_pb';
import {
  EventSchema,
  RegistrationSchema,
  type Event,
  type Registration,
} from '../../core/api/gen/buygo/v1/event_pb';
import { GroupBuySchema, OrderSchema, type Order } from '../../core/api/gen/buygo/v1/groupbuy_pb';
import {
  GetHomeFeaturedResponseSchema,
  TodoKind,
  TodoSchema,
  UserRole,
  type GetHomeFeaturedResponse,
} from '../../core/api/gen/buygo/v1/user_pb';
import { AuthService } from '../../core/auth/auth.service';
import { EventService } from '../../core/event/event.service';
import { GroupBuyService } from '../../core/groupbuy/groupbuy.service';
import { HomeService } from '../../core/home/home.service';
import { HOME_TICK_MS, HomeComponent } from './home.component';

const NOW = new Date('2026-12-08T04:00:00Z'); // 12:00 in Taipei
const MINUTE = 60_000;
const DAY = 24 * 60 * MINUTE;

function must<T>(value: T | null | undefined): T {
  if (value === null || value === undefined) throw new Error('missing');
  return value;
}

function featured(deadline: Date): GetHomeFeaturedResponse {
  return create(GetHomeFeaturedResponseSchema, {
    groupBuyId: 'g1',
    title: '今晚截止的零食團',
    creatorDisplayName: '浩子',
    itemCount: 3,
    deadline: timestampFromDate(deadline),
  });
}

const OPEN = create(GroupBuySchema, {
  id: 'g1',
  status: LifecycleStatus.OPEN,
  effectiveStatus: LifecycleStatus.OPEN,
  settings: { title: '今晚截止的零食團' },
});
const OTHER = create(GroupBuySchema, {
  id: 'g2',
  status: LifecycleStatus.OPEN,
  effectiveStatus: LifecycleStatus.OPEN,
  productCount: 2,
  creator: { displayName: '小安' },
  settings: { title: '9 月首爾美妝代購', deadline: timestampFromDate(new Date(+NOW + 9 * DAY)) },
});

async function setup(o: {
  featured?: GetHomeFeaturedResponse;
  list?: (typeof OPEN)[];
  signedIn?: boolean;
  role?: UserRole;
  orders?: Order[];
  events?: Event[];
  registrations?: Registration[];
  /** Load the page through a route, as the app does. */
  routed?: boolean;
}): Promise<ComponentFixture<unknown>> {
  const signedIn = o.signedIn ?? true;
  TestBed.configureTestingModule({
    providers: [
      provideRouter([{ path: '', component: HomeComponent }], withComponentInputBinding()),
      {
        provide: HomeService,
        useValue: {
          featured: () => Promise.resolve(o.featured ?? create(GetHomeFeaturedResponseSchema)),
          groupBuys: () => Promise.resolve(o.list ?? []),
          todos: () =>
            Promise.resolve([
              create(TodoSchema, {
                kind: TodoKind.PAY_DIFFERENCE,
                groupBuyId: 'g2',
                title: '9 月首爾美妝代購',
                amount: 85n,
              }),
            ]),
        },
      },
      {
        provide: GroupBuyService,
        useValue: { getMyOrders: () => Promise.resolve({ orders: o.orders ?? [] }) },
      },
      {
        provide: EventService,
        useValue: {
          listEvents: () => Promise.resolve({ rows: o.events ?? [], total: 0 }),
          getMyRegistrations: () => Promise.resolve({ rows: o.registrations ?? [], total: 0 }),
        },
      },
      {
        provide: AuthService,
        useValue: {
          whenReady: () => Promise.resolve(),
          isAuthenticated: () => signedIn,
          user: () =>
            signedIn ? { id: 'u1', displayName: '小明', role: o.role ?? UserRole.USER } : null,
        },
      },
    ],
  });
  let fixture: ComponentFixture<unknown>;
  if (o.routed) {
    const opening = RouterTestingHarness.create('/');
    await vi.advanceTimersByTimeAsync(0);
    fixture = (await opening).fixture;
  } else {
    fixture = TestBed.createComponent(HomeComponent);
  }
  await vi.advanceTimersByTimeAsync(0);
  fixture.detectChanges();
  return fixture;
}

async function tick(fixture: ComponentFixture<unknown>, ms = HOME_TICK_MS) {
  await vi.advanceTimersByTimeAsync(ms);
  fixture.detectChanges();
}

const text = (f: ComponentFixture<unknown>, selector: string) =>
  (f.nativeElement as HTMLElement).querySelector(selector)?.textContent?.trim() ?? '';

describe('HomeComponent', () => {
  beforeEach(() => {
    vi.useFakeTimers();
    vi.setSystemTime(NOW);
  });
  afterEach(() => {
    vi.useRealTimers();
    TestBed.resetTestingModule();
  });

  it('moves the countdown on every minute', async () => {
    const f = await setup({ featured: featured(new Date(+NOW + 5 * 60 * MINUTE)), list: [OPEN] });
    expect(text(f, '[data-testid="countdown"]')).toBe('剩 5 小時 0 分');
    await tick(f, HOME_TICK_MS - 1);
    expect(text(f, '[data-testid="countdown"]')).toBe('剩 5 小時 0 分');
    await tick(f, 1);
    expect(text(f, '[data-testid="countdown"]')).toBe('剩 4 小時 59 分');
    await tick(f);
    expect(text(f, '[data-testid="countdown"]')).toBe('剩 4 小時 58 分');
  });

  it('turns amber with 即將截止 once the last 24 hours start', async () => {
    const f = await setup({ featured: featured(new Date(+NOW + DAY + 30_000)), list: [OPEN] });
    const hero = must((f.nativeElement as HTMLElement).querySelector('[data-testid="hero"]'));
    expect(hero.classList).not.toContain('hero--closing');
    expect(hero.textContent).not.toContain('即將截止');
    expect(text(f, '[data-testid="countdown"]')).toBe('還有 1 天');

    await tick(f);
    expect(hero.classList).toContain('hero--closing');
    expect(hero.querySelector('ui-tag')?.textContent?.trim()).toBe('即將截止');
    expect(text(f, '[data-testid="countdown"]')).toBe('剩 23 小時 59 分');
  });

  it('shows the greeting, the open count and the todos beside the featured one', async () => {
    const f = await setup({
      featured: featured(new Date(+NOW + 2 * DAY)),
      list: [OPEN, OTHER],
      orders: [
        create(OrderSchema, {
          groupBuyId: 'g2',
          items: [{ quantity: 2 }],
          summary: { status: PaymentStatus.UNPAID, difference: 85n },
        }),
      ],
    });
    expect(text(f, '.hello__name')).toBe('小明，午安');
    expect(text(f, 'h1')).toBe('現在有 2 個團購開放中');
    expect(text(f, '.todos__title')).toBe('你有 1 件事要處理');
    expect(text(f, '.todo')).toContain('尚未付款 NT$85');
    // The featured one is not repeated in the list.
    const cards = (f.nativeElement as HTMLElement).querySelectorAll('.card');
    expect(cards).toHaveLength(1);
    expect(cards[0].textContent).toContain('我訂了 2 件 · 尚未付款');
  });

  it('explains an empty site to a guest, with no actions', async () => {
    const f = await setup({ signedIn: false });
    expect(text(f, 'h1')).toBe('目前沒有開放中的團購或活動');
    expect(text(f, '.empty__text')).toBe('有新的團購開放時會出現在這裡。');
    expect((f.nativeElement as HTMLElement).querySelector('.empty__actions')).toBeNull();
    expect((f.nativeElement as HTMLElement).querySelector('.card')).toBeNull();
  });

  it('offers 開新團購 to an organizer when nothing is open', async () => {
    const closed = create(GroupBuySchema, {
      id: 'g3',
      status: LifecycleStatus.CLOSED,
      effectiveStatus: LifecycleStatus.CLOSED,
      settings: { title: '2026 秋季大阪藥妝代購' },
    });
    const f = await setup({ role: UserRole.ORGANIZER, list: [closed] });
    expect(text(f, '.empty__actions')).toContain('開新團購');
    expect(text(f, '.empty__actions')).not.toContain('看我的訂單進度');
    expect(text(f, '.empty__text')).toContain('你有 1 張訂單要補款 NT$85。');
    expect((f.nativeElement as HTMLElement).querySelector('.card--closed')).not.toBeNull();
  });

  it('lists the events below the group buys, with my registration on its card', async () => {
    const party = create(EventSchema, {
      id: 'e1',
      effectiveStatus: LifecycleStatus.OPEN,
      itemCount: 3,
      creator: { displayName: '小安' },
      settings: {
        title: '12/20 桌遊聚會',
        registrationDeadline: timestampFromDate(new Date(+NOW + 10 * DAY)),
      },
    });
    const f = await setup({
      featured: featured(new Date(+NOW + 2 * DAY)),
      list: [OPEN],
      events: [party],
      registrations: [
        create(RegistrationSchema, {
          eventId: 'e1',
          items: [{ quantity: 1 }, { quantity: 1 }],
          summary: { status: PaymentStatus.UNPAID, payable: 400n, difference: 400n },
        }),
      ],
    });
    expect(text(f, 'h1')).toBe('現在有 1 個團購、1 個活動開放中');
    expect(text(f, '#events-title')).toContain('活動');
    const card = must(
      (f.nativeElement as HTMLElement).querySelector('[data-testid="event-list"] .card'),
    );
    expect(card.getAttribute('href')).toBe('/e/e1');
    expect(card.textContent).toContain('小安 主辦 · 3 個項目');
    expect(card.textContent).toContain('開放中 · 還有 10 天');
    expect(card.textContent).toContain('我報了 2 個項目 · 尚未付款 NT$400');
  });

  it('does not repeat the featured event in the list', async () => {
    const f = await setup({
      featured: create(GetHomeFeaturedResponseSchema, { eventId: 'e1', title: '桌遊' }),
      events: [create(EventSchema, { id: 'e1', effectiveStatus: LifecycleStatus.OPEN })],
    });
    expect((f.nativeElement as HTMLElement).querySelector('[data-testid="hero"]')).not.toBeNull();
    expect((f.nativeElement as HTMLElement).querySelector('[data-testid="event-list"]')).toBeNull();
  });

  describe('the 團購 / 活動 switch (phones)', () => {
    const party = create(EventSchema, {
      id: 'e1',
      effectiveStatus: LifecycleStatus.OPEN,
      settings: { title: '12/20 桌遊聚會' },
    });
    const root = (f: ComponentFixture<unknown>) => f.nativeElement as HTMLElement;
    const off = (f: ComponentFixture<unknown>, id: string) =>
      must(root(f).querySelector(`#${id}`)?.closest('section')).classList.contains('pane-off');

    it('counts both lists, starts on 團購 and shows only the chosen one', async () => {
      const f = await setup({
        featured: featured(new Date(+NOW + 2 * DAY)),
        list: [OPEN, OTHER],
        events: [party],
      });
      const buttons = Array.from(root(f).querySelectorAll('ui-segmented button'));
      expect(buttons.map((b) => b.textContent?.trim())).toEqual(['團購 1', '活動 1']);
      expect(buttons[0].getAttribute('aria-pressed')).toBe('true');
      expect(off(f, 'list-title')).toBe(false);
      expect(off(f, 'events-title')).toBe(true);

      (buttons[1] as HTMLButtonElement).click();
      f.detectChanges();
      expect(off(f, 'list-title')).toBe(true);
      expect(off(f, 'events-title')).toBe(false);
    });

    it('starts on 團購 when the router loads the page', async () => {
      // The router binds route data to inputs and sets the unmatched ones to undefined.
      const f = await setup({
        featured: featured(new Date(+NOW + 2 * DAY)),
        list: [OPEN, OTHER],
        events: [party],
        routed: true,
      });
      expect(root(f).querySelector('ui-segmented button')?.getAttribute('aria-pressed')).toBe(
        'true',
      );
      expect(off(f, 'list-title')).toBe(false);
    });

    it('is not offered when there are no events', async () => {
      const f = await setup({ featured: featured(new Date(+NOW + 2 * DAY)), list: [OPEN, OTHER] });
      expect(root(f).querySelector('ui-segmented')).toBeNull();
      expect(off(f, 'list-title')).toBe(false);
    });
  });
});
