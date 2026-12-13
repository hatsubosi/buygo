import { Location } from '@angular/common';
import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter, Router } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { Code, ConnectError } from '@connectrpc/connect';
import { of } from 'rxjs';
import { describe, expect, it, vi } from 'vitest';
import {
  LifecycleStatus,
  UserRefSchema,
  type UserRef,
} from '../../../../core/api/gen/buygo/v1/common_pb';
import {
  EventDiscountSchema,
  EventItemSchema,
  EventSchema,
  EventSettingsSchema,
  type Event,
  type EventDiscount,
  type EventItem,
  type EventItemInput,
  type EventSettings,
} from '../../../../core/api/gen/buygo/v1/event_pb';
import { MeSchema } from '../../../../core/api/gen/buygo/v1/user_pb';
import { AuthService } from '../../../../core/auth/auth.service';
import { EventService } from '../../../../core/event/event.service';
import { GroupBuyService } from '../../../../core/groupbuy/groupbuy.service';
import { ImageUploadService } from '../../../../core/upload/image-upload.service';
import { FavoritesService } from '../../../../core/user/favorites.service';
import type { UiConfirmData } from '../../../../shared/ui/dialog/confirm-dialog';
import { UiDialog } from '../../../../shared/ui/dialog/dialog.service';
import { UiToastService } from '../../../../shared/ui/toast/toast.service';
import type { StatusDialogData } from '../../group-buy/settings/status-dialog';
import { EventFrameState } from '../event-frame.state';
import { EventSettingsComponent } from './event-settings.component';

/** The value, or a failed test when it is missing. */
function must<T>(value: T | null | undefined): T {
  if (value === null || value === undefined) throw new Error('missing');
  return value;
}

const MIA = create(UserRefSchema, { id: 'u-mia', displayName: 'Mia' });
const at = (iso: string) => timestampFromDate(new Date(iso));

function event(extra: Partial<Omit<Event, '$typeName'>> = {}): Event {
  return create(EventSchema, {
    id: 'e1',
    canManage: true,
    isCreator: true,
    creator: { id: 'u-an', displayName: '小安' },
    status: LifecycleStatus.OPEN,
    effectiveStatus: LifecycleStatus.OPEN,
    registrationCount: 11,
    settings: create(EventSettingsSchema, {
      title: '12/20 桌遊聚會',
      startTime: at('2026-12-20T05:00:00Z'),
      endTime: at('2026-12-20T10:00:00Z'),
      allowModification: true,
      payment: { cashEnabled: true },
    }),
    ...extra,
  });
}

const ITEMS = [
  create(EventItemSchema, {
    id: 'i1',
    name: '入場',
    price: 300n,
    allowMultiple: true,
    maxParticipants: 24,
    registeredQuantity: 18,
  }),
  create(EventItemSchema, { id: 'i2', name: '紀念骰子', price: 80n }),
];
const DISCOUNTS = [create(EventDiscountSchema, { minDistinctItems: 2, discountAmount: 50n })];

interface Options {
  id?: string | null;
  ev?: Event;
  favorites?: UserRef[];
  /** The first ListFavoriteManagers fails. */
  favoritesFail?: boolean;
  state?: unknown;
}

async function setup(o: Options = {}) {
  const ev = o.ev ?? event();
  const events = {
    getEvent: vi.fn().mockResolvedValue({ event: ev, items: ITEMS, discounts: DISCOUNTS }),
    updateEvent: vi
      .fn()
      .mockImplementation(
        async (_id: string, s: EventSettings, items: EventItemInput[], d: EventDiscount[]) => ({
          event: event({ settings: s }),
          items: items.map((i, n): EventItem =>
            create(EventItemSchema, {
              id: i.id || `i-new-${n}`,
              name: i.name,
              price: i.price,
              maxParticipants: i.maxParticipants,
              minParticipants: i.minParticipants,
            }),
          ),
          discounts: d,
        }),
      ),
    createEvent: vi.fn().mockResolvedValue({ event: event({ id: 'e-new' }), items: [] }),
    addManagersFromFavorites: vi.fn().mockResolvedValue([]),
    updateStatus: vi.fn(),
    deleteEvent: vi.fn().mockResolvedValue(undefined),
  };
  const opened: { component: unknown; data: unknown }[] = [];
  const dialog = {
    open: vi.fn((component: unknown, options: { data: unknown }) => {
      opened.push({ component, data: options.data });
      return { closed: of(true) };
    }),
  };
  const toast = { show: vi.fn(), error: vi.fn() };
  const listFavorites = vi.fn().mockResolvedValue(o.favorites ?? []);
  if (o.favoritesFail) listFavorites.mockRejectedValueOnce(new Error('down'));
  const frame = { show: vi.fn(), reopen: vi.fn() };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: EventService, useValue: events },
      { provide: GroupBuyService, useValue: {} },
      { provide: EventFrameState, useValue: frame },
      {
        provide: FavoritesService,
        useValue: { list: listFavorites },
      },
      { provide: ImageUploadService, useValue: { upload: vi.fn() } },
      {
        provide: AuthService,
        useValue: { user: signal(create(MeSchema, { id: 'u-an' })), refresh: vi.fn() },
      },
      { provide: UiDialog, useValue: dialog },
      { provide: UiToastService, useValue: toast },
      { provide: Location, useValue: { getState: () => o.state ?? null } },
      {
        provide: ActivatedRoute,
        useValue: {
          snapshot: { paramMap: convertToParamMap(o.id === null ? {} : { id: o.id ?? 'e1' }) },
        },
      },
    ],
  });
  const router = TestBed.inject(Router);
  const navigate = vi.spyOn(router, 'navigate').mockResolvedValue(true);
  const navigateByUrl = vi.spyOn(router, 'navigateByUrl').mockResolvedValue(true);
  const fixture = TestBed.createComponent(EventSettingsComponent);
  fixture.detectChanges();
  await fixture.whenStable();
  fixture.detectChanges();
  const el = fixture.nativeElement as HTMLElement;
  const buttons = (text: string) =>
    Array.from(el.querySelectorAll('button')).filter((b) => b.textContent?.trim() === text);
  const button = (text: string) => buttons(text)[0];
  const input = (label: string) =>
    must(
      Array.from(el.querySelectorAll<HTMLInputElement>('input, textarea')).find(
        (i) =>
          i.getAttribute('aria-label') === label ||
          i.closest('label')?.querySelector('.ui-field__name')?.textContent?.trim() === label,
      ),
    );
  const type = (i: HTMLInputElement, value: string) => {
    i.value = value;
    i.dispatchEvent(new Event('input'));
    i.dispatchEvent(new Event('blur'));
  };
  const click = (text: string) => must(button(text)).click();
  const settle = async () => {
    await fixture.whenStable();
    fixture.detectChanges();
  };
  return {
    fixture,
    el,
    events,
    frame,
    opened,
    toast,
    navigate,
    navigateByUrl,
    buttons,
    button,
    click,
    input,
    type,
    settle,
  };
}

describe('EventSettingsComponent', () => {
  it('fills the page and saves every setting, item and discount', async () => {
    const ctx = await setup();
    expect(ctx.input('活動名稱').value).toBe('12/20 桌遊聚會');
    expect(ctx.input('入場的價格').value).toBe('300');
    expect(ctx.input('入場的上限').value).toBe('24');
    expect(ctx.input('2 個項目的折扣').value).toBe('50');
    expect(ctx.frame.show).toHaveBeenCalled();

    ctx.type(ctx.input('紀念骰子的上限'), '10');
    ctx.type(ctx.input('紀念骰子的下限'), '8');
    ctx.click('新增一級');
    await ctx.settle();
    ctx.type(ctx.input('3 個項目的折扣'), '120');
    ctx.click('儲存');
    await ctx.settle();

    const [id, settings, items, discounts] = ctx.events.updateEvent.mock.calls[0] as [
      string,
      EventSettings,
      EventItemInput[],
      EventDiscount[],
    ];
    expect(id).toBe('e1');
    expect(settings.title).toBe('12/20 桌遊聚會');
    expect(settings.startTime).toEqual(at('2026-12-20T05:00:00Z'));
    expect(items.map((i) => [i.id, i.maxParticipants, i.minParticipants])).toEqual([
      ['i1', 24, undefined],
      ['i2', 10, 8],
    ]);
    expect(discounts.map((d) => [d.minDistinctItems, d.discountAmount])).toEqual([
      [2, 50n],
      [3, 120n],
    ]);
    expect(ctx.toast.show).toHaveBeenCalledWith('已儲存');
  });

  it('keeps an item that has registrations, and removes one that has none', async () => {
    const ctx = await setup();
    const rows = () => ctx.el.querySelectorAll('[data-testid="item-row"]');
    expect(rows()[0].textContent).toContain('已有人報名，不能刪除');
    expect(rows()[0].querySelector<HTMLButtonElement>('.acts button')?.disabled).toBe(true);
    must(ctx.el.querySelector<HTMLButtonElement>('[aria-label="刪除紀念骰子"]')).click();
    await ctx.settle();
    expect(rows().length).toBe(1);
    ctx.click('新增項目');
    await ctx.settle();
    expect(rows().length).toBe(2);
    expect(ctx.input('新項目的價格')).toBeTruthy();
  });

  it('does not send a form with a wrong field, and marks it', async () => {
    const ctx = await setup();
    ctx.type(ctx.input('入場的上限'), '17');
    ctx.click('儲存');
    await ctx.settle();
    expect(ctx.events.updateEvent).not.toHaveBeenCalled();
    expect(ctx.el.textContent).toContain('已報 18 個名額，上限不能少於 18');
    expect(ctx.input('入場的上限').getAttribute('aria-invalid')).toBe('true');
  });

  it('has unsaved changes from the first edit until they are saved', async () => {
    const t = await setup();
    const page = t.fixture.componentInstance;
    expect(page.hasUnsavedChanges()).toBe(false);
    t.type(t.input('活動名稱'), '新的名稱');
    expect(page.hasUnsavedChanges()).toBe(true);
    t.click('儲存');
    await t.settle();
    expect(page.hasUnsavedChanges()).toBe(false);
  });

  it('has nothing unsaved on a new page until something is filled in, nor once created', async () => {
    const t = await setup({ id: null });
    const page = t.fixture.componentInstance;
    expect(page.hasUnsavedChanges()).toBe(false);
    t.type(t.input('活動名稱'), '新的名稱');
    expect(page.hasUnsavedChanges()).toBe(true);
    let onLeaving: boolean | undefined;
    t.navigate.mockImplementation(async () => {
      onLeaving = page.hasUnsavedChanges();
      return true;
    });
    t.type(t.input('開始時間'), '2027-01-10T14:00');
    t.type(t.input('結束時間'), '2027-01-10T16:00');
    t.type(t.input('項目名稱'), '入場');
    t.fixture.detectChanges();
    t.type(t.input('入場的價格'), '100');
    t.click('建立活動');
    await t.settle();
    expect(onLeaving).toBe(false);
  });

  it('shows the refusal beside 儲存 and keeps what was typed', async () => {
    const ctx = await setup();
    ctx.events.updateEvent.mockRejectedValue(
      new ConnectError('活動已經開放過，付款方式至少要留一種', Code.FailedPrecondition),
    );
    ctx.type(ctx.input('活動名稱'), '改過的名稱');
    ctx.click('儲存');
    await ctx.settle();
    expect(ctx.el.querySelector('[data-testid="save-error"]')?.textContent).toContain(
      '付款方式至少要留一種',
    );
    expect(ctx.input('活動名稱').value).toBe('改過的名稱');
  });

  it('creates an event with its items, then adds the ticked favourites', async () => {
    const ctx = await setup({ id: null, favorites: [MIA] });
    expect(ctx.el.querySelector('h1')?.textContent).toBe('開新活動');
    expect(ctx.el.textContent).not.toContain('狀態');
    ctx.type(ctx.input('活動名稱'), '讀書會');
    ctx.type(ctx.input('開始時間'), '2027-01-10T14:00');
    ctx.type(ctx.input('結束時間'), '2027-01-10T16:00');
    ctx.type(ctx.input('項目名稱'), '入場');
    // The other inputs of the row take its name.
    ctx.fixture.detectChanges();
    ctx.type(ctx.input('入場的價格'), '100');
    const mia = must(
      Array.from(ctx.el.querySelectorAll('ui-choice')).find((c) => c.textContent?.includes('Mia')),
    ).querySelector('input') as HTMLInputElement;
    mia.click();
    ctx.click('建立活動');
    await ctx.settle();
    const [settings, items] = ctx.events.createEvent.mock.calls[0] as [
      EventSettings,
      EventItemInput[],
    ];
    expect(settings.title).toBe('讀書會');
    expect(settings.payment?.cashEnabled).toBe(true);
    expect(items.map((i) => [i.id, i.name, i.price])).toEqual([['', '入場', 100n]]);
    expect(ctx.events.addManagersFromFavorites).toHaveBeenCalledWith('e-new', ['u-mia']);
    expect(ctx.navigate).toHaveBeenCalledWith(['/manage/e', 'e-new', 'settings'], {
      state: undefined,
    });
  });

  it("confirms a status change in the event's words", async () => {
    const ctx = await setup();
    ctx.click('已截止');
    const data = ctx.opened[0].data as StatusDialogData;
    expect(data.title).toBe('改成已截止？');
    expect(data.body).toContain('報名');
    ctx.events.updateStatus.mockResolvedValue(event({ effectiveStatus: LifecycleStatus.CLOSED }));
    await data.run(undefined);
    expect(ctx.events.updateStatus).toHaveBeenCalledWith('e1', LifecycleStatus.CLOSED, undefined);
  });

  it('offers deleting only before anyone registered', async () => {
    const withRegs = await setup();
    expect(withRegs.button('刪除這個活動')).toBeUndefined();
    expect(withRegs.el.textContent).toContain('已有 11 筆報名，所以不能刪除，只能封存');
    expect(withRegs.el.textContent).toContain('封存 90 天後會清掉帳號後五碼');
    TestBed.resetTestingModule();

    const ctx = await setup({ ev: event({ registrationCount: 0 }) });
    ctx.click('刪除這個活動');
    const data = ctx.opened[0].data as UiConfirmData;
    await data.run();
    expect(ctx.events.deleteEvent).toHaveBeenCalledWith('e1');
    expect(ctx.navigateByUrl).toHaveBeenCalledWith('/manage');
  });

  it('keeps the dangerous actions from a manager', async () => {
    const ctx = await setup({ ev: event({ isCreator: false }) });
    expect(ctx.el.textContent).not.toContain('危險操作');
    expect(ctx.buttons('已封存').length).toBe(0);
  });

  it('says not found for an event the caller cannot manage', async () => {
    const ctx = await setup({ ev: event({ canManage: false }) });
    expect(ctx.el.textContent).toContain('找不到這個活動');
  });

  it.each([null, 'e1'])(
    'says when the favourites cannot be read, and reads again (%s)',
    async (id) => {
      const me = create(UserRefSchema, { id: 'u-mei', displayName: '小美' });
      const ctx = await setup({ id, favorites: [me], favoritesFail: true });
      await ctx.settle();
      const failed = () => ctx.el.querySelector('[data-testid="favorites-failed"]');
      expect(failed()?.textContent).toContain('常用管理員讀取失敗');
      ctx.click('再試一次');
      await ctx.settle();
      expect(failed()).toBeNull();
      if (id) expect(ctx.button('從常用管理員加入')).toBeDefined();
      else expect(ctx.el.querySelector('.favs')?.textContent).toContain('小美');
    },
  );
});
