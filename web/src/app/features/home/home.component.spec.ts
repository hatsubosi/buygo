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
  AnnouncementSchema,
  GetHomeFeaturedResponseSchema,
  TodoKind,
  TodoSchema,
  UserRole,
  type Announcement,
  type GetHomeFeaturedResponse,
} from '../../core/api/gen/buygo/v1/user_pb';
import { AuthService } from '../../core/auth/auth.service';
import { EventService } from '../../core/event/event.service';
import { GroupBuyService } from '../../core/groupbuy/groupbuy.service';
import { HomeService } from '../../core/home/home.service';
import { coverColour } from '../../shared/utils/cover-colour';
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
  /** ListAnnouncements rows, in the server's order; `total` defaults to their count. */
  announcements?: Announcement[];
  announcementTotal?: number;
  /** ListAnnouncements fails. */
  announcementsFail?: boolean;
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
          announcements: () =>
            o.announcementsFail
              ? Promise.reject(new Error('boom'))
              : Promise.resolve({
                  rows: o.announcements ?? [],
                  total: o.announcementTotal ?? (o.announcements ?? []).length,
                }),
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
    expect(text(f, '[data-testid="countdown"]')).toBe('剩 5 小時 0 分截止');
    await tick(f, HOME_TICK_MS - 1);
    expect(text(f, '[data-testid="countdown"]')).toBe('剩 5 小時 0 分截止');
    await tick(f, 1);
    expect(text(f, '[data-testid="countdown"]')).toBe('剩 4 小時 59 分截止');
    await tick(f);
    expect(text(f, '[data-testid="countdown"]')).toBe('剩 4 小時 58 分截止');
  });

  it('turns amber with 即將截止 once the last 24 hours start', async () => {
    const f = await setup({ featured: featured(new Date(+NOW + DAY + 30_000)), list: [OPEN] });
    const hero = must((f.nativeElement as HTMLElement).querySelector('[data-testid="hero"]'));
    expect(hero.classList).not.toContain('feature--closing');
    expect(hero.textContent).not.toContain('即將截止');
    expect(hero.querySelector('ui-tag')?.textContent?.trim()).toBe('開放中');
    expect(text(f, '[data-testid="countdown"]')).toBe('還有 1 天截止');

    await tick(f);
    expect(hero.classList).toContain('feature--closing');
    expect(hero.querySelector('ui-tag')?.textContent?.trim()).toBe('即將截止');
    expect(text(f, '[data-testid="countdown"]')).toBe('剩 23 小時 59 分截止');
  });

  it('shows the featured one as its name over its facts, on its own colour without a picture', async () => {
    const f = await setup({ featured: featured(new Date(+NOW + 2 * DAY)), list: [OPEN] });
    const hero = must(
      (f.nativeElement as HTMLElement).querySelector<HTMLElement>('[data-testid="hero"]'),
    );
    expect(hero.getAttribute('href')).toBe('/g/g1');
    expect(hero.querySelector('.feature__name')?.textContent).toBe('今晚截止的零食團');
    expect(
      Array.from(hero.querySelectorAll('ui-fact')).map((c) => [
        c.querySelector('.k')?.textContent,
        c.querySelector('.v')?.textContent,
      ]),
    ).toEqual([
      ['截止', '12/10（四）12:00'],
      ['主辦', '浩子'],
      ['商品', '3 項'],
    ]);
    expect(hero.textContent).toContain('去看看');
    expect(hero.style.background).toMatch(/^var\(--cover-solid-[1-6]\)$/);
    expect(hero.querySelector('app-product-image')).toBeNull();
  });

  it('puts the picture on the featured one when it has a cover, and no colour under it', async () => {
    const withCover = featured(new Date(+NOW + 2 * DAY));
    withCover.coverImageUrl = 'https://img/cover.jpg';
    const f = await setup({ featured: withCover, list: [OPEN] });
    const hero = must(
      (f.nativeElement as HTMLElement).querySelector<HTMLElement>('[data-testid="hero"]'),
    );
    expect(hero.classList).toContain('feature--photo');
    expect(hero.querySelector('app-product-image img')?.getAttribute('src')).toBe(
      'https://img/cover.jpg',
    );
    expect(hero.style.background).toBe('');
  });

  it('shows the greeting, the open count and the todos above the featured one', async () => {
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
    const root = f.nativeElement as HTMLElement;
    expect(text(f, 'ui-page-header .lead')).toBe('小明，午安');
    expect(text(f, 'h1')).toBe('現在開放 2 個團購');
    expect(text(f, '.todos h2')).toBe('你有 1 件事要處理');
    const todo = must(root.querySelector('.todos a'));
    expect(todo.textContent?.trim()).toBe('9 月首爾美妝代購：尚未付款 NT$85');
    expect(todo.getAttribute('href')).toBe('/g/g2/order');
    const hero = must(root.querySelector('[data-testid="hero"]'));
    expect(
      must(root.querySelector('.todos')).compareDocumentPosition(hero) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    // The featured one is not repeated in the list.
    const rows = root.querySelectorAll('a[uiRow]');
    expect(rows).toHaveLength(1);
    expect(rows[0].textContent).toContain('我訂了 2 件 · 尚未付款');
  });

  it('links the privacy policy and the terms at the bottom', async () => {
    const f = await setup({ signedIn: false });
    for (const path of ['/privacy', '/terms']) {
      expect((f.nativeElement as HTMLElement).querySelector(`a[href="${path}"]`)).not.toBeNull();
    }
  });

  it('explains an empty site to a guest, with no actions', async () => {
    const f = await setup({ signedIn: false });
    expect(text(f, 'h1')).toBe('目前沒有開放中的團購或活動');
    expect(text(f, '.empty__text')).toBe('有新的團購開放時會出現在這裡。');
    expect((f.nativeElement as HTMLElement).querySelector('.empty__actions')).toBeNull();
    expect((f.nativeElement as HTMLElement).querySelector('a[uiRow]')).toBeNull();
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
    const row = must((f.nativeElement as HTMLElement).querySelector('a[uiRow]'));
    expect(row.getAttribute('href')).toBe('/g/g3');
    expect(row.querySelector('ui-tag')?.textContent?.trim()).toBe('已截止');
    expect(row.classList).toContain('row--closed');
    // A closed one without a picture: the first character on grey.
    const cover = must(row.querySelector<HTMLElement>('app-product-image'));
    expect(cover.textContent?.trim()).toBe('2');
    expect(cover.style.background).toBe('var(--surface-sunken)');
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
    expect(text(f, 'h1')).toBe('現在開放 1 個團購、1 個活動');
    expect(text(f, '#events-title')).toContain('活動');
    const card = must(
      (f.nativeElement as HTMLElement).querySelector('[data-testid="event-list"] a[uiRow]'),
    );
    expect(card.getAttribute('href')).toBe('/e/e1');
    expect(card.textContent).toContain('小安 主辦，3 個項目');
    // The status cell holds the status alone; the time left is a line under the name.
    expect(card.querySelector('ui-tag')?.textContent?.trim()).toBe('開放中');
    expect(card.textContent).toContain('還有 10 天截止報名');
    expect(card.textContent).toContain('我報了 2 個項目 · 尚未付款 NT$400');
  });

  it('says when an event is, in place of who runs it, once it has a time', async () => {
    const party = create(EventSchema, {
      id: 'e1',
      effectiveStatus: LifecycleStatus.OPEN,
      itemCount: 3,
      creator: { displayName: '小安' },
      settings: {
        title: '12/20 桌遊聚會',
        startTime: timestampFromDate(new Date('2026-12-20T05:00:00Z')),
        endTime: timestampFromDate(new Date('2026-12-20T10:00:00Z')),
      },
    });
    const f = await setup({
      featured: featured(new Date(+NOW + 2 * DAY)),
      list: [OPEN],
      events: [party],
    });
    const card = must(
      (f.nativeElement as HTMLElement).querySelector('[data-testid="event-list"] a[uiRow]'),
    );
    expect(card.textContent).toContain('活動 12/20（日）13:00–18:00');
    expect(card.textContent).not.toContain('主辦');
  });

  it('gives each row without a picture the colour of its own ID and its first character', async () => {
    const f = await setup({
      featured: featured(new Date(+NOW + 2 * DAY)),
      list: [OPEN, OTHER],
      events: [
        create(EventSchema, {
          id: 'e9',
          effectiveStatus: LifecycleStatus.OPEN,
          settings: { title: '桌遊聚會' },
        }),
      ],
    });
    const covers = Array.from(
      (f.nativeElement as HTMLElement).querySelectorAll<HTMLElement>('app-product-image'),
    );
    expect(covers.map((c) => c.textContent?.trim())).toEqual(['9', '桌']);
    expect(covers.map((c) => c.style.background)).toEqual([coverColour('g2'), coverColour('e9')]);
  });

  it('says 可提出商品 on the featured one, from its settings in the list', async () => {
    const f = await setup({
      featured: { ...featured(new Date(+NOW + 2 * DAY)), itemCount: 0 },
      list: [
        create(GroupBuySchema, {
          id: 'g1',
          status: LifecycleStatus.OPEN,
          effectiveStatus: LifecycleStatus.OPEN,
          settings: { title: '今晚截止的零食團', proxy: { proposalsOpen: true } },
        }),
      ],
    });
    f.detectChanges();
    expect(
      (f.nativeElement as HTMLElement).querySelector('[data-testid="hero"]')?.textContent,
    ).toContain('可提出商品');
  });

  it('does not repeat the featured group buy in the list', async () => {
    const f = await setup({ featured: featured(new Date(+NOW + 2 * DAY)), list: [OPEN] });
    const root = f.nativeElement as HTMLElement;
    expect(root.querySelector('[data-testid="hero"]')).not.toBeNull();
    expect(root.querySelectorAll('a[uiRow]')).toHaveLength(0);
    expect(root.querySelector('#list-title')).toBeNull();
  });

  it('lists the other group buys under the featured one, with the count in the heading', async () => {
    const f = await setup({ featured: featured(new Date(+NOW + 2 * DAY)), list: [OPEN, OTHER] });
    const root = f.nativeElement as HTMLElement;
    const cards = Array.from(root.querySelectorAll('a[uiRow]'));
    expect(cards.map((c) => c.getAttribute('href'))).toEqual(['/g/g2']);
    expect(text(f, '#list-title small')).toBe('其餘 1 個');
  });

  it('does not repeat the featured event in the list', async () => {
    const f = await setup({
      featured: create(GetHomeFeaturedResponseSchema, { eventId: 'e1', title: '桌遊' }),
      events: [create(EventSchema, { id: 'e1', effectiveStatus: LifecycleStatus.OPEN })],
    });
    expect((f.nativeElement as HTMLElement).querySelector('[data-testid="hero"]')).not.toBeNull();
    expect((f.nativeElement as HTMLElement).querySelector('[data-testid="event-list"]')).toBeNull();
  });

  describe('the two lists', () => {
    const party = create(EventSchema, {
      id: 'e1',
      effectiveStatus: LifecycleStatus.OPEN,
      settings: { title: '12/20 桌遊聚會' },
    });
    const root = (f: ComponentFixture<unknown>) => f.nativeElement as HTMLElement;
    const hrefs = (f: ComponentFixture<unknown>, id: string) =>
      Array.from(
        must(root(f).querySelector(`#${id}`)?.closest('section')).querySelectorAll('a[uiRow]'),
      ).map((a) => a.getAttribute('href'));

    it('shows both at once, each under its heading with its count, and no switch', async () => {
      const f = await setup({
        featured: featured(new Date(+NOW + 2 * DAY)),
        list: [OPEN, OTHER],
        events: [party],
      });
      expect(text(f, '#list-title')).toMatch(/^團購\s+其餘 1 個$/);
      expect(text(f, '#events-title')).toMatch(/^活動\s+1 個$/);
      expect(hrefs(f, 'list-title')).toEqual(['/g/g2']);
      expect(hrefs(f, 'events-title')).toEqual(['/e/e1']);
      expect(root(f).querySelector('ui-segmented')).toBeNull();
    });

    it('shows both when the router loads the page', async () => {
      // The router binds route data to inputs and sets the unmatched ones to undefined.
      const f = await setup({
        featured: featured(new Date(+NOW + 2 * DAY)),
        list: [OPEN, OTHER],
        events: [party],
        routed: true,
      });
      expect(hrefs(f, 'list-title')).toEqual(['/g/g2']);
      expect(hrefs(f, 'events-title')).toEqual(['/e/e1']);
    });

    it('has no event list when there are no events', async () => {
      const f = await setup({ featured: featured(new Date(+NOW + 2 * DAY)), list: [OPEN, OTHER] });
      expect(root(f).querySelector('#events-title')).toBeNull();
      expect(hrefs(f, 'list-title')).toEqual(['/g/g2']);
    });
  });

  describe('announcements', () => {
    const root = (f: ComponentFixture<unknown>) => f.nativeElement as HTMLElement;
    // 2026-12-07 17:00 UTC is 12/08 01:00 in Taipei.
    const startsAt = timestampFromDate(new Date('2026-12-07T17:00:00Z'));
    const ann = (n: number, extra: Omit<Partial<Announcement>, '$typeName' | '$unknown'> = {}) =>
      create(AnnouncementSchema, {
        id: `a${n}`,
        title: `公告標題 ${n}`,
        body: `公告內文 ${n}`,
        startsAt,
        ...extra,
      });
    const many = (n: number) => Array.from({ length: n }, (_, i) => ann(i + 1));
    const section = (f: ComponentFixture<unknown>) =>
      root(f).querySelector('[data-testid="announcements"]');
    const cards = (f: ComponentFixture<unknown>) =>
      Array.from(section(f)?.querySelectorAll('app-announcement-card') ?? []);
    const allButton = (f: ComponentFixture<unknown>) =>
      root(f).querySelector<HTMLButtonElement>('[data-testid="all-announcements"]');
    const line = (f: ComponentFixture<unknown>) =>
      root(f).querySelector<HTMLButtonElement>('[data-testid="announcement-line"]');
    const dialog = () => document.querySelector('[role="dialog"]');
    const featuredOne = () => ({
      featured: featured(new Date(+NOW + 2 * DAY)),
      list: [OPEN],
    });

    afterEach(() => {
      document.querySelector<HTMLButtonElement>('[data-dialog-close]')?.click();
    });

    it('shows no announcement section when there are none', async () => {
      const f = await setup({ ...featuredOne(), announcements: [] });
      expect(section(f)).toBeNull();
      expect(allButton(f)).toBeNull();
      expect(line(f)).toBeNull();
    });

    describe('the one line a phone shows', () => {
      it('is the first one: its title, what it says and how many there are', async () => {
        const f = await setup({ ...featuredOne(), announcements: many(5), announcementTotal: 7 });
        const l = must(line(f));
        expect(l.tagName).toBe('BUTTON');
        expect(l.querySelector('strong')?.textContent).toBe('公告標題 1');
        expect(l.textContent).toContain('公告內文 1');
        expect(l.textContent).toContain('共 7 則');
        expect(l.querySelector('ui-chip')).toBeNull();
        expect(l.textContent).not.toContain('公告標題 2');
      });

      it('shows 置頂 and the date on a pinned one', async () => {
        const f = await setup({
          ...featuredOne(),
          announcements: [ann(1, { pinned: true }), ann(2)],
        });
        const l = must(line(f));
        expect(l.querySelector('ui-chip')?.textContent?.trim()).toBe('置頂');
        expect(l.textContent).toContain('12/08');
        expect(l.textContent).toContain('共 2 則');
      });

      it('shows markup as literal text and creates no elements from it', async () => {
        const f = await setup({
          ...featuredOne(),
          announcements: [ann(1, { title: '<i>斜體</i>', body: '<img src=x>內文' })],
        });
        const l = must(line(f));
        expect(l.textContent).toContain('<i>斜體</i>');
        expect(l.textContent).toContain('<img src=x>內文');
        expect(l.querySelector('i, img')).toBeNull();
      });

      it('opens all of them, in the server order, even when there is only one', async () => {
        const f = await setup({ ...featuredOne(), announcements: many(1) });
        const l = must(line(f));
        l.click();
        await vi.advanceTimersByTimeAsync(0);
        f.detectChanges();
        const d = must(dialog());
        expect(d.querySelector('.ui-dialog__title')?.textContent?.trim()).toBe('全部公告');
        expect(d.querySelectorAll('app-announcement-card')).toHaveLength(1);

        must(d.querySelector<HTMLButtonElement>('[data-dialog-close]')).click();
        await vi.advanceTimersByTimeAsync(0);
        f.detectChanges();
        expect(dialog()).toBeNull();
      });
    });

    it('shows one announcement and no 全部公告', async () => {
      const f = await setup({ ...featuredOne(), announcements: many(1) });
      expect(cards(f)).toHaveLength(1);
      expect(allButton(f)).toBeNull();
    });

    it('shows three expanded and no 全部公告', async () => {
      const f = await setup({ ...featuredOne(), announcements: many(3) });
      expect(cards(f)).toHaveLength(3);
      expect(allButton(f)).toBeNull();
    });

    it('shows the first three of four and offers 全部公告（4）', async () => {
      const f = await setup({ ...featuredOne(), announcements: many(4) });
      expect(cards(f).map((c) => c.querySelector('[role="heading"]')?.textContent?.trim())).toEqual(
        ['公告標題 1', '公告標題 2', '公告標題 3'],
      );
      expect(allButton(f)?.textContent?.trim()).toBe('全部公告（4）');
    });

    it('takes N from the total the server reports', async () => {
      const f = await setup({ ...featuredOne(), announcements: many(5), announcementTotal: 5 });
      expect(cards(f)).toHaveLength(3);
      expect(allButton(f)?.textContent?.trim()).toBe('全部公告（5）');
    });

    it('opens a dialog with all five, in the server order, and returns focus on close', async () => {
      const f = await setup({ ...featuredOne(), announcements: many(5) });
      const button = must(allButton(f));
      button.focus();
      button.click();
      await vi.advanceTimersByTimeAsync(0);
      f.detectChanges();
      const d = must(dialog());
      expect(d.getAttribute('aria-labelledby')).not.toBeNull();
      expect(d.querySelector('.ui-dialog__title')?.textContent?.trim()).toBe('全部公告');
      const titles = Array.from(d.querySelectorAll('app-announcement-card [role="heading"]')).map(
        (h) => h.textContent?.trim(),
      );
      expect(titles).toEqual([1, 2, 3, 4, 5].map((n) => `公告標題 ${n}`));
      expect(d.querySelector('a')).toBeNull();
      expect(document.activeElement?.getAttribute('data-dialog-close')).toBe('');

      must(d.querySelector<HTMLButtonElement>('[data-dialog-close]')).click();
      await vi.advanceTimersByTimeAsync(0);
      f.detectChanges();
      expect(dialog()).toBeNull();
      expect(document.activeElement).toBe(button);
    });

    it('keeps the server order, never sorting by date or pin', async () => {
      const f = await setup({
        ...featuredOne(),
        announcements: [
          ann(1, {
            title: '舊的置頂',
            pinned: true,
            startsAt: timestampFromDate(new Date('2026-01-01T00:00:00Z')),
          }),
          ann(2, { title: '新的' }),
          ann(3, {
            title: '較舊的',
            startsAt: timestampFromDate(new Date('2026-02-01T00:00:00Z')),
          }),
        ],
      });
      expect(cards(f).map((c) => c.querySelector('[role="heading"]')?.textContent?.trim())).toEqual(
        ['舊的置頂', '新的', '較舊的'],
      );
    });

    it('shows a card with its date (M/D in Taipei time), the pin, the title and the full body', async () => {
      const long = '很長的內文。'.repeat(300);
      const f = await setup({
        ...featuredOne(),
        announcements: [ann(1, { pinned: true, body: long }), ann(2)],
      });
      const [first, second] = cards(f);
      expect(first.querySelector('.ann-card__meta')?.textContent?.trim()).toMatch(
        /^置頂\s*12\/08$/,
      );
      expect(second.querySelector('.ann-card__meta')?.textContent?.trim()).toBe('12/08');
      expect(first.querySelector('ui-chip')?.textContent?.trim()).toBe('置頂');
      expect(second.querySelector('ui-chip')).toBeNull();
      expect(first.querySelector('.ann-card__body')?.textContent?.trim()).toBe(long);
      expect(first.querySelector('a')).toBeNull();
    });

    it('renders no body element for an empty body', async () => {
      const f = await setup({ ...featuredOne(), announcements: [ann(1, { body: '' })] });
      expect(cards(f)[0].querySelector('.ann-card__body')).toBeNull();
    });

    it('shows markup as literal text and creates no elements from it', async () => {
      const f = await setup({
        ...featuredOne(),
        announcements: [
          ann(1, { title: '<i>斜體</i>標題', body: '<b>粗體</b>\n第二行<img src=x>' }),
        ],
      });
      const card = cards(f)[0];
      expect(card.textContent).toContain('<i>斜體</i>標題');
      expect(card.querySelector('.ann-card__body')?.textContent).toBe(
        '<b>粗體</b>\n第二行<img src=x>',
      );
      expect(section(f)?.querySelector('b, i, img')).toBeNull();
    });

    it('comes after 你有 N 件事要處理 and before the featured one for a member', async () => {
      const f = await setup({ ...featuredOne(), announcements: many(1) });
      const a = must(section(f));
      const todos = must(root(f).querySelector('.todos'));
      const hero = must(root(f).querySelector('[data-testid="hero"]'));
      const follows = (first: Element, second: Element) =>
        !!(first.compareDocumentPosition(second) & Node.DOCUMENT_POSITION_FOLLOWING);
      expect(follows(must(root(f).querySelector('h1')), todos)).toBe(true);
      expect(follows(todos, must(line(f)))).toBe(true);
      expect(follows(todos, a)).toBe(true);
      expect(follows(a, hero)).toBe(true);
    });

    it('is shown to a guest', async () => {
      const f = await setup({ ...featuredOne(), signedIn: false, announcements: many(4) });
      expect(cards(f)).toHaveLength(3);
      expect(allButton(f)).not.toBeNull();
    });

    it('is shown under the explanation on the empty and the fresh layout', async () => {
      for (const list of [[], [OPEN]]) {
        TestBed.resetTestingModule();
        const f = await setup({ list, announcements: many(2) });
        const a = must(section(f));
        const empty = must(root(f).querySelector('.empty__text'));
        expect(empty.compareDocumentPosition(a) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
        expect(cards(f)).toHaveLength(2);
        expect(line(f)).not.toBeNull();
      }
    });

    it('leaves the rest of the page usable when ListAnnouncements fails', async () => {
      const f = await setup({ ...featuredOne(), announcementsFail: true });
      expect(section(f)).toBeNull();
      expect(text(f, 'h1')).toBe('現在開放 1 個團購');
      expect(line(f)).toBeNull();
      expect(text(f, '.todos h2')).toBe('你有 1 件事要處理');
      expect(root(f).querySelector('ui-load-error')).toBeNull();
    });
  });
});
