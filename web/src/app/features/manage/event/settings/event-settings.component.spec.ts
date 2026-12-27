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
  ContactPlatform,
  ItemVisibility,
  LifecycleStatus,
  OrganizerContactVisibility,
  OrganizerContactsSchema,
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
import { overrideDeviceTimeZone, setDefaultTimeZone } from '../../../../shared/utils/local-time';
import { EventService } from '../../../../core/event/event.service';
import { GroupBuyService } from '../../../../core/groupbuy/groupbuy.service';
import { ImageUploadService } from '../../../../core/upload/image-upload.service';
import { FavoritesService } from '../../../../core/user/favorites.service';
import type { UiConfirmData } from '../../../../shared/ui/dialog/confirm-dialog';
import { UiDialog } from '../../../../shared/ui/dialog/dialog.service';
import { UiToastService } from '../../../../shared/ui/toast/toast.service';
import type { StatusDialogData } from '../../group-buy/settings/status-dialog';
import { EventFrameState } from '../event-frame.state';
import { coverColour } from '../../../../shared/utils/cover-colour';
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
  displayName?: string;
  items?: EventItem[];
}

async function setup(o: Options = {}) {
  const ev = o.ev ?? event();
  const events = {
    getEvent: vi
      .fn()
      .mockResolvedValue({ event: ev, items: o.items ?? ITEMS, discounts: DISCOUNTS }),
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
    setDiscordWebhook: vi.fn().mockResolvedValue(undefined),
    sendDiscordTest: vi.fn().mockResolvedValue({ discordWebhookFailed: false }),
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
        useValue: {
          user: signal(create(MeSchema, { id: 'u-an', displayName: o.displayName ?? '' })),
          refresh: vi.fn(),
        },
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
      Array.from(el.querySelectorAll<HTMLInputElement>('input, textarea, select')).find(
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
    dialog,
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
  it('draws a missing cover as the flat colour of the event, and neutral while it is new', async () => {
    const saved = await setup();
    const empty = 'ui-image-pick span[aria-hidden="true"]';
    const cover = must(saved.el.querySelector<HTMLElement>(empty));
    expect(cover.style.background).toBe(coverColour('e1'));
    expect(cover.style.background).toMatch(/^var\(--cover-solid-[1-6]\)$/);
    TestBed.resetTestingModule();
    const fresh = await setup({ id: null });
    expect(must(fresh.el.querySelector<HTMLElement>(empty)).style.background).toBe(
      'var(--surface-sunken)',
    );
  });

  it('fills the page and saves every setting, item and discount', async () => {
    const ctx = await setup();
    expect(ctx.input('活動名稱').value).toBe('12/20 桌遊聚會');
    expect(ctx.input('入場的價格').value).toBe('300');
    expect(ctx.input('入場的報名上限').value).toBe('24');
    // The field is called by the glossary's name, and so is the one behind 加上.
    expect(
      ctx.input('入場的報名上限').closest('ui-field')?.querySelector('label')?.textContent?.trim(),
    ).toBe('報名上限');
    expect(
      ctx.el
        .querySelector('button[aria-label="紀念骰子的報名下限"]')
        ?.textContent?.replace(/\s+/g, ''),
    ).toBe('+加上報名下限');
    expect(ctx.input('2 個項目的折扣').value).toBe('50');
    expect(ctx.frame.show).toHaveBeenCalled();

    ctx.type(ctx.input('紀念骰子的報名上限'), '10');
    // An empty 下限 is behind 「加上」 until it is asked for.
    must(
      ctx.el.querySelector<HTMLButtonElement>('button[aria-label="紀念骰子的報名下限"]'),
    ).click();
    await ctx.settle();
    ctx.type(ctx.input('紀念骰子的報名下限'), '8');
    ctx.click('新增一級');
    await ctx.settle();
    ctx.type(ctx.input('3 個項目的折扣'), '120');
    await ctx.settle();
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
    const remove = Array.from(rows()[0].querySelectorAll('button')).find(
      (b) => b.textContent?.trim() === '刪除',
    );
    expect(remove?.disabled).toBe(true);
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
    ctx.type(ctx.input('入場的報名上限'), '17');
    await ctx.settle();
    ctx.click('儲存');
    await ctx.settle();
    expect(ctx.events.updateEvent).not.toHaveBeenCalled();
    expect(ctx.el.textContent).toContain('已報 18 個名額，上限不能少於 18');
    expect(ctx.input('入場的報名上限').getAttribute('aria-invalid')).toBe('true');
  });

  it('has unsaved changes from the first edit until they are saved', async () => {
    const t = await setup();
    const page = t.fixture.componentInstance;
    expect(page.hasUnsavedChanges()).toBe(false);
    t.type(t.input('活動名稱'), '新的名稱');
    expect(page.hasUnsavedChanges()).toBe(true);
    await t.settle();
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
    await ctx.settle();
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
    expect(ctx.el.querySelector('.favs + ui-alert.tone-warn')?.textContent?.trim()).toBe(
      '管理員看得到所有成員的聯絡方式與付款紀錄',
    );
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

  it('opens the status question as a sheet on phones only with a new deadline to ask', async () => {
    const closing = await setup();
    closing.click('已截止');
    expect(closing.dialog.open.mock.calls[0][1]).toMatchObject({ sheetOnPhone: false });
    TestBed.resetTestingModule();
    const ev = event({ effectiveStatus: LifecycleStatus.CLOSED });
    must(ev.settings).registrationDeadline = timestampFromDate(new Date(Date.now() - 3600e3));
    const reopening = await setup({ ev });
    reopening.click('開放中');
    expect((reopening.opened[0].data as StatusDialogData).askDeadline).toBe(true);
    expect(reopening.dialog.open.mock.calls[0][1]).toMatchObject({ sheetOnPhone: true });
  });

  it('offers deleting only before anyone registered', async () => {
    const withRegs = await setup();
    expect(withRegs.button('刪除這個活動')).toBeUndefined();
    expect(withRegs.el.textContent).toContain('已有 11 筆報名，所以不能刪除，只能封存');
    expect(withRegs.el.textContent).toContain('封存 90 天後會清掉帳號後五碼與現場報名的名字、備註');
    withRegs.click('封存這個活動');
    const archive = withRegs.opened[0].data as StatusDialogData;
    expect(archive.danger).toBe(true);
    expect(archive.title).toBe('封存這個活動？');
    expect(archive.body).toContain(
      '封存 90 天後會清掉帳號後五碼與現場報名的名字、備註，清掉就找不回來',
    );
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

describe('the frame of the event settings page', () => {
  const fold = (el: HTMLElement, id: string) =>
    must(el.querySelector<HTMLDetailsElement>(`#${id} details`));
  const now = (el: HTMLElement, id: string) => el.querySelector(`#${id} summary .now`)?.textContent;
  const index = (el: HTMLElement, label = '設定的目錄') =>
    Array.from(el.querySelectorAll<HTMLButtonElement>(`nav[aria-label="${label}"] button`));

  it('keeps status and deadline open at the top, and folds the rest with how each is set', async () => {
    const t = await setup();
    expect(t.el.querySelector('#status h3')?.textContent).toBe('狀態與截止');
    expect(index(t.el).map((b) => b.textContent?.trim())).toEqual([
      '狀態與截止',
      '基本資料',
      '活動時間',
      '誰看得到',
      '主辦人聯絡方式',
      '項目',
      '多項目優惠',
      '付款方式',
      '成員自己改報名',
      '創建者與管理員',
      '危險操作',
    ]);
    expect(
      ['basic', 'time', 'visibility', 'contacts', 'items', 'discounts', 'payment', 'self'].map(
        (id) => fold(t.el, id).open,
      ),
    ).toEqual([true, false, false, false, false, false, false, false]);
    expect(now(t.el, 'time')).toBe('2026/12/20 13:00 到 18:00，台北時間');
    expect(now(t.el, 'items')).toBe('2 個：入場、紀念骰子');
    expect(now(t.el, 'discounts')).toBe('報 2 個以上不同項目折 NT$50');
    t.click('新增一級');
    await t.settle();
    t.type(t.input('3 個項目的折扣'), '120');
    await t.settle();
    expect(now(t.el, 'discounts')).toBe('報 2 個以上不同項目折 NT$50，3 個以上折 NT$120');
    expect(now(t.el, 'visibility')).toBe('所有人，會出現在首頁');
    expect(now(t.el, 'self')).toMatch(/^(可以|不行)，/);
  });

  it('shows the save bar only once something changed, naming the parts, and 還原 puts it back', async () => {
    const t = await setup();
    expect(t.button('儲存')).toBeUndefined();
    t.type(t.input('入場的價格'), '350');
    await t.settle();
    expect(t.el.querySelector('[data-testid="changed-parts"]')?.textContent).toBe('項目');
    expect(t.el.querySelector('#items summary ui-chip')?.textContent?.trim()).toBe('改過');
    t.click('還原');
    await t.settle();
    await t.settle();
    expect(t.input('入場的價格').value).toBe('300');
    expect(t.fixture.componentInstance.hasUnsavedChanges()).toBe(false);
    expect(t.button('儲存')).toBeUndefined();
    expect(t.events.updateEvent).not.toHaveBeenCalled();
  });

  it('opens a folded part that has a mistake and moves to the field', async () => {
    const t = await setup();
    expect(fold(t.el, 'items').open).toBe(false);
    t.type(t.input('入場的報名上限'), '17');
    await t.settle();
    t.click('儲存');
    await t.settle();
    expect(fold(t.el, 'items').open).toBe(true);
    expect(fold(t.el, 'payment').open).toBe(false);
    expect(document.activeElement).toBe(t.input('入場的報名上限'));
  });

  it('opens the time part when the end is before the start', async () => {
    const t = await setup();
    t.type(t.input('結束時間'), '2026-12-20T09:00');
    await t.settle();
    t.click('儲存');
    await t.settle();
    expect(t.events.updateEvent).not.toHaveBeenCalled();
    expect(fold(t.el, 'time').open).toBe(true);
    expect(t.el.textContent).toContain('結束時間不能早於開始時間');
  });

  it('starts a new event with what has to be filled in open, and always has its button', async () => {
    const t = await setup({ id: null });
    expect(t.el.querySelector('#status')).toBeNull();
    expect(
      ['basic', 'time', 'visibility', 'contacts', 'items', 'discounts', 'payment', 'self'].map(
        (id) => fold(t.el, id).open,
      ),
    ).toEqual([true, true, false, false, true, false, false, false]);
    expect(t.el.querySelector('#time summary .name')?.textContent).toBe('時間與截止');
    expect(now(t.el, 'time')).toBe('還沒填開始與結束時間。沒有報名截止時間');
    expect(now(t.el, 'items')).toBe('1 個，還沒填');
    expect(now(t.el, 'discounts')).toBe('沒有優惠。');
    expect(t.input('報名截止時間（選填；時間到自動截止）')).toBeTruthy();
    expect(t.button('建立活動')).toBeDefined();
    expect(t.button('還原')).toBeUndefined();
    expect(index(t.el, '開新活動的目錄').length).toBeGreaterThan(0);
  });
});

describe('organizer contacts on the event settings page (EV-05)', () => {
  const withContacts = () =>
    event({
      settings: create(EventSettingsSchema, {
        ...must(event().settings),
        organizerContacts: create(OrganizerContactsSchema, {
          visibility: OrganizerContactVisibility.EVERYONE,
          contacts: [{ label: '小安', platform: ContactPlatform.LINE, handle: 'an_buygo' }],
        }),
      }),
    });
  const rowsIn = (el: HTMLElement) =>
    Array.from(el.querySelectorAll<HTMLElement>('[data-testid="contact-row"]'));
  const sent = (t: Awaited<ReturnType<typeof setup>>) =>
    (t.events.updateEvent.mock.calls[0] as [string, EventSettings])[1];

  it('shows the stored contacts and who sees them, in the words of registrations', async () => {
    const t = await setup({ ev: withContacts() });
    const [row] = rowsIn(t.el);
    expect(Array.from(row.querySelectorAll('input')).map((i) => i.value)).toEqual([
      '小安',
      'an_buygo',
    ]);
    expect(
      t.el.querySelector('[role="radiogroup"][aria-label="聯絡方式誰看得到"]')?.textContent,
    ).toContain('已報名的人');
    expect(
      t.el.querySelector('[role="radiogroup"][aria-label="聯絡方式誰看得到"]')?.textContent,
    ).not.toContain('已下單的人');
    expect(
      Array.from(
        t.el.querySelectorAll<HTMLInputElement>(
          '[role="radiogroup"][aria-label="聯絡方式誰看得到"] input',
        ),
      ).map((r) => r.checked),
    ).toEqual([false, true]);
  });

  it('saves a row added here, starting with the display name, and counts it as unsaved', async () => {
    const t = await setup({ displayName: '小安' });
    expect(t.fixture.componentInstance.hasUnsavedChanges()).toBe(false);
    t.click('新增聯絡方式');
    t.fixture.detectChanges();
    expect(t.fixture.componentInstance.hasUnsavedChanges()).toBe(true);
    const [row] = rowsIn(t.el);
    expect(row.querySelector('input')?.value).toBe('小安');
    const select = must(row.querySelector('select'));
    select.selectedIndex = 3;
    select.dispatchEvent(new Event('change'));
    t.type(row.querySelectorAll('input')[1], 'plurk_an');
    await t.settle();
    t.click('儲存');
    await t.settle();
    expect(sent(t).organizerContacts?.contacts.map((c) => [c.label, c.platform, c.handle])).toEqual(
      [['小安', ContactPlatform.PLURK, 'plurk_an']],
    );
    expect(sent(t).organizerContacts?.visibility).toBe(OrganizerContactVisibility.PARTICIPANTS);
    expect(t.fixture.componentInstance.hasUnsavedChanges()).toBe(false);
  });

  it('does not send an incomplete row, and stops at five', async () => {
    const t = await setup();
    for (let i = 0; i < 6; i++) {
      const add = must(t.button('新增聯絡方式'));
      if (!add.disabled) add.click();
      t.fixture.detectChanges();
    }
    expect(rowsIn(t.el).length).toBe(5);
    expect(must(t.button('新增聯絡方式')).disabled).toBe(true);
    await t.settle();
    t.click('儲存');
    await t.settle();
    expect(t.events.updateEvent).not.toHaveBeenCalled();
    expect(t.el.textContent).toContain('請選擇平台');
  });

  it('saves none after the last row is removed', async () => {
    const t = await setup({ ev: withContacts() });
    t.click('移除');
    t.fixture.detectChanges();
    await t.settle();
    t.click('儲存');
    await t.settle();
    expect(sent(t).organizerContacts).toBeUndefined();
  });

  it('keeps the stored contacts when only something else changes', async () => {
    const t = await setup({ ev: withContacts() });
    t.type(t.input('活動名稱'), '改過的名稱');
    await t.settle();
    t.click('儲存');
    await t.settle();
    expect(sent(t).organizerContacts?.contacts.map((c) => c.handle)).toEqual(['an_buygo']);
    expect(sent(t).organizerContacts?.visibility).toBe(OrganizerContactVisibility.EVERYONE);
  });

  describe('time zones (EV-06)', () => {
    /** An event in `zone` from 14:00 to 18:00 there on 2026-12-20 (Tokyo: 05:00Z to 09:00Z). */
    const inZone = (timeZone: string, start: string, end: string, extra = {}) =>
      event({
        settings: create(EventSettingsSchema, {
          title: '活動',
          timeZone,
          startTime: at(start),
          endTime: at(end),
          registrationDeadline: at('2026-12-18T15:59:00Z'),
          allowModification: true,
          payment: { cashEnabled: true },
          ...extra,
        }),
      });
    const zoneSelect = (el: HTMLElement) => must(el.querySelector<HTMLSelectElement>('select'));
    const choose = (el: HTMLElement, zone: string) => {
      const select = zoneSelect(el);
      select.value = zone;
      select.dispatchEvent(new Event('change'));
    };
    const saved = (ctx: Awaited<ReturnType<typeof setup>>) =>
      ctx.events.updateEvent.mock.calls[0] as [string, EventSettings, EventItemInput[]];

    it('shows the times in the zone of the event, and sends them back as they were when untouched', async () => {
      const ctx = await setup({
        ev: inZone('Asia/Tokyo', '2026-12-20T05:00:30Z', '2026-12-20T09:00:00Z'),
        items: [
          create(EventItemSchema, {
            id: 'i1',
            name: '入場',
            price: 300n,
            startTime: at('2026-12-20T05:00:45Z'),
          }),
        ],
      });
      expect(zoneSelect(ctx.el).value).toBe('Asia/Tokyo');
      expect(ctx.input('開始時間').value).toBe('2026-12-20T14:00');
      expect(ctx.input('結束時間').value).toBe('2026-12-20T18:00');
      expect(ctx.input('入場的開始時間').value).toBe('2026-12-20T14:00');
      // The deadline is the device's (Taipei): 15:59Z is 23:59 there.
      expect(ctx.input('報名截止時間（選填；時間到自動截止）').value).toBe('2026-12-18T23:59');
      // 儲存 is there once something changed: the name, not a time.
      ctx.type(ctx.input('活動名稱'), '新的名稱');
      await ctx.settle();
      ctx.click('儲存');
      await ctx.settle();
      const [, settings, items] = saved(ctx);
      expect(settings.timeZone).toBe('Asia/Tokyo');
      // The stored seconds survive: nothing was typed.
      expect(settings.startTime).toEqual(at('2026-12-20T05:00:30Z'));
      expect(items[0].startTime).toEqual(at('2026-12-20T05:00:45Z'));
      expect(settings.registrationDeadline).toEqual(at('2026-12-18T15:59:00Z'));
    });

    it('keeps the stored one of two equal wall times when untouched, and reads a typed one as the earlier', async () => {
      // 2026-11-01 01:30 in New York happens twice; the stored one is the second.
      const second = '2026-11-01T06:30:00Z';
      const ctx = await setup({ ev: inZone('America/New_York', second, '2026-11-01T08:00:00Z') });
      expect(ctx.input('開始時間').value).toBe('2026-11-01T01:30');
      ctx.type(ctx.input('活動名稱'), '新的名稱');
      await ctx.settle();
      ctx.click('儲存');
      await ctx.settle();
      expect(saved(ctx)[1].startTime).toEqual(at(second));

      ctx.events.updateEvent.mockClear();
      ctx.type(ctx.input('開始時間'), '2026-11-01T01:45');
      await ctx.settle();
      ctx.click('儲存');
      await ctx.settle();
      // Typed anew, so it is read as the earlier of the two 01:45.
      expect(saved(ctx)[1].startTime).toEqual(at('2026-11-01T05:45:00Z'));
    });

    it('changing the zone keeps the typed times and changes the instants, items too', async () => {
      const ctx = await setup({
        ev: inZone('Asia/Tokyo', '2026-12-20T05:00:00Z', '2026-12-20T09:00:00Z'),
        items: [
          create(EventItemSchema, {
            id: 'i1',
            name: '入場',
            price: 300n,
            startTime: at('2026-12-20T05:00:00Z'),
            endTime: at('2026-12-20T06:00:00Z'),
          }),
        ],
      });
      choose(ctx.el, 'America/New_York');
      await ctx.settle();
      expect(ctx.input('開始時間').value).toBe('2026-12-20T14:00');
      expect(ctx.input('入場的結束時間').value).toBe('2026-12-20T15:00');
      expect(ctx.el.textContent).toContain('東部時間（America/New_York）');
      await ctx.settle();
      ctx.click('儲存');
      await ctx.settle();
      const [, settings, items] = saved(ctx);
      expect(settings.timeZone).toBe('America/New_York');
      expect(settings.startTime).toEqual(at('2026-12-20T19:00:00Z'));
      expect(settings.endTime).toEqual(at('2026-12-20T23:00:00Z'));
      expect(items[0].startTime).toEqual(at('2026-12-20T19:00:00Z'));
      expect(items[0].endTime).toEqual(at('2026-12-20T20:00:00Z'));
      // The deadline is not the event's: it did not move.
      expect(settings.registrationDeadline).toEqual(at('2026-12-18T15:59:00Z'));
      expect(ctx.fixture.componentInstance.hasUnsavedChanges()).toBe(false);
    });

    it('marks the page changed when only the zone is chosen', async () => {
      const ctx = await setup({
        ev: inZone('Asia/Tokyo', '2026-12-20T05:00:00Z', '2026-12-20T09:00:00Z'),
      });
      choose(ctx.el, 'Asia/Seoul');
      expect(ctx.fixture.componentInstance.hasUnsavedChanges()).toBe(true);
    });

    it('a time the clocks skip is not saved, until another zone makes it real', async () => {
      const ctx = await setup({
        ev: inZone('America/New_York', '2026-03-08T15:00:00Z', '2026-03-08T17:00:00Z'),
      });
      ctx.type(ctx.input('開始時間'), '2026-03-08T02:30');
      await ctx.settle();
      ctx.click('儲存');
      await ctx.settle();
      expect(ctx.events.updateEvent).not.toHaveBeenCalled();
      expect(ctx.el.textContent).toContain('請填完整的日期與時間');
      choose(ctx.el, 'Asia/Tokyo');
      await ctx.settle();
      expect(ctx.el.textContent).not.toContain('請填完整的日期與時間');
      await ctx.settle();
      ctx.click('儲存');
      await ctx.settle();
      expect(saved(ctx)[1].startTime).toEqual(at('2026-03-07T17:30:00Z'));
    });

    it('checks the order of start and end in the event zone', async () => {
      const ctx = await setup({
        ev: inZone('Asia/Tokyo', '2026-12-20T05:00:00Z', '2026-12-20T09:00:00Z'),
      });
      ctx.type(ctx.input('結束時間'), '2026-12-20T13:00');
      await ctx.settle();
      ctx.click('儲存');
      await ctx.settle();
      expect(ctx.events.updateEvent).not.toHaveBeenCalled();
      expect(ctx.el.textContent).toContain('結束時間不能早於開始時間');
    });

    it('starts a new event in the default zone and lists it first, once', async () => {
      setDefaultTimeZone('Asia/Tokyo');
      const ctx = await setup({ id: null });
      expect(zoneSelect(ctx.el).value).toBe('Asia/Tokyo');
      const groups = Array.from(zoneSelect(ctx.el).querySelectorAll('optgroup'));
      expect(groups.map((g) => g.label)).toEqual(['常用', '全部']);
      const common = Array.from(groups[0].querySelectorAll('option')).map((o) => o.value);
      expect(common).toEqual([
        'Asia/Tokyo',
        'Asia/Taipei',
        'Asia/Seoul',
        'Asia/Hong_Kong',
        'Asia/Singapore',
        'Asia/Bangkok',
        'America/Los_Angeles',
        'America/New_York',
        'Europe/London',
        'Europe/Paris',
      ]);
      expect(groups[0].querySelector('option')?.textContent).toBe('日本時間（Asia/Tokyo）');
      const all = Array.from(groups[1].querySelectorAll('option')).map((o) => o.value);
      expect(all.length).toBeGreaterThan(300);
      expect(all).toEqual([...all].sort());

      ctx.type(ctx.input('活動名稱'), '讀書會');
      ctx.type(ctx.input('開始時間'), '2027-01-10T14:00');
      ctx.type(ctx.input('結束時間'), '2027-01-10T16:00');
      ctx.type(ctx.input('項目名稱'), '入場');
      ctx.fixture.detectChanges();
      ctx.type(ctx.input('入場的價格'), '100');
      ctx.click('建立活動');
      await ctx.settle();
      const [settings] = ctx.events.createEvent.mock.calls[0] as [EventSettings];
      expect(settings.timeZone).toBe('Asia/Tokyo');
      expect(settings.startTime).toEqual(at('2027-01-10T05:00:00Z'));
    });

    it('keeps a stored zone the browser does not list, in 常用', async () => {
      const ctx = await setup({
        ev: inZone('UTC', '2026-12-20T05:00:00Z', '2026-12-20T09:00:00Z'),
      });
      expect(zoneSelect(ctx.el).value).toBe('UTC');
      const common = Array.from(zoneSelect(ctx.el).querySelectorAll('optgroup')[0].children);
      expect(common.at(-1)?.textContent).toBe('UTC');
    });

    it('says which zone each time is in, and always names the deadline zone', async () => {
      const ctx = await setup({
        ev: inZone('Asia/Tokyo', '2026-12-20T05:00:00Z', '2026-12-20T09:00:00Z'),
      });
      const hints = () =>
        Array.from(ctx.el.querySelectorAll('.ui-field__hint')).map((h) => h.textContent);
      expect(hints()).toContain('台北時間。已截止後仍可改回開放中。');
      expect(hints().filter((h) => h === '日本時間（Asia/Tokyo）')).toHaveLength(2);
      // An item's own times say it too, once they are on the page.
      must(
        ctx.el.querySelector<HTMLButtonElement>('button[aria-label="入場的開始與結束時間"]'),
      ).click();
      await ctx.settle();
      expect(hints().filter((h) => h === '日本時間（Asia/Tokyo）')).toHaveLength(4);
    });

    it('writes the deadline zone of a device that is not in the default zone', async () => {
      overrideDeviceTimeZone('Asia/Tokyo');
      const ctx = await setup({
        ev: inZone('Asia/Tokyo', '2026-12-20T05:00:00Z', '2026-12-20T09:00:00Z'),
      });
      const hints = Array.from(ctx.el.querySelectorAll('.ui-field__hint')).map(
        (h) => h.textContent,
      );
      expect(hints).toContain('日本時間（Asia/Tokyo）。已截止後仍可改回開放中。');
      // The device is in Tokyo: the deadline (15:59Z) reads 00:59 on the 19th.
      expect(ctx.input('報名截止時間（選填；時間到自動截止）').value).toBe('2026-12-19T00:59');
    });
  });
});

describe('who can see it on the event settings page (EV-07)', () => {
  const signedIn = () =>
    event({
      settings: create(EventSettingsSchema, {
        ...must(event().settings),
        visibility: ItemVisibility.SIGNED_IN,
      }),
    });
  const radios = (el: HTMLElement) =>
    Array.from(el.querySelectorAll<HTMLInputElement>('app-visibility-block input[type="radio"]'));
  const sent = (t: Awaited<ReturnType<typeof setup>>) =>
    (t.events.updateEvent.mock.calls[0] as [string, EventSettings])[1];

  it('offers both options, 所有人 chosen for an event that says nothing', async () => {
    const t = await setup();
    expect(radios(t.el).map((r) => r.closest('label')?.textContent?.trim())).toEqual([
      '所有人（會出現在首頁）',
      '登入的人（要有連結，不在首頁）',
    ]);
    expect(radios(t.el).map((r) => r.checked)).toEqual([true, false]);
  });

  it('shows a stored 登入的人 and sends it back unchanged', async () => {
    const t = await setup({ ev: signedIn() });
    expect(radios(t.el).map((r) => r.checked)).toEqual([false, true]);
    t.type(t.input('活動名稱'), '改過的名稱');
    await t.settle();
    t.click('儲存');
    await t.settle();
    expect(sent(t).visibility).toBe(ItemVisibility.SIGNED_IN);
  });

  it('counts the change as unsaved and saves it', async () => {
    const t = await setup();
    expect(t.fixture.componentInstance.hasUnsavedChanges()).toBe(false);
    radios(t.el)[1].click();
    t.fixture.detectChanges();
    expect(t.fixture.componentInstance.hasUnsavedChanges()).toBe(true);
    await t.settle();
    t.click('儲存');
    await t.settle();
    expect(sent(t).visibility).toBe(ItemVisibility.SIGNED_IN);
    expect(t.fixture.componentInstance.hasUnsavedChanges()).toBe(false);
  });

  it('starts a new event with 所有人, and creates one for 登入的人 when chosen', async () => {
    for (const choose of [0, 1]) {
      TestBed.resetTestingModule();
      const t = await setup({ id: null });
      expect(radios(t.el).map((r) => r.checked)).toEqual([true, false]);
      radios(t.el)[choose].click();
      t.type(t.input('活動名稱'), '讀書會');
      t.type(t.input('開始時間'), '2027-01-10T14:00');
      t.type(t.input('結束時間'), '2027-01-10T16:00');
      t.type(t.input('項目名稱'), '入場');
      t.fixture.detectChanges();
      t.type(t.input('入場的價格'), '100');
      t.click('建立活動');
      await t.settle();
      const [settings] = t.events.createEvent.mock.calls[0] as [EventSettings];
      expect(settings.visibility).toBe(
        choose === 0 ? ItemVisibility.EVERYONE : ItemVisibility.SIGNED_IN,
      );
    }
  });
});

describe('the Discord channel on the event settings page (NT-25)', () => {
  const block = (el: HTMLElement) => el.querySelector('app-discord-webhook-block');

  it('is left out unless the server says the feature is on for this caller', async () => {
    const t = await setup();
    expect(block(t.el)).toBeNull();
    expect(t.el.textContent).not.toContain('Discord 頻道');
  });

  it('is left out once archived', async () => {
    const t = await setup({
      ev: event({ discordEnabled: true, effectiveStatus: LifecycleStatus.ARCHIVED }),
    });
    expect(block(t.el)).toBeNull();
  });

  it('saves by its own call and reads the page again', async () => {
    const t = await setup({ ev: event({ discordEnabled: true }) });
    const input = must(block(t.el)?.querySelector('input'));
    t.type(input, 'https://discord.com/api/webhooks/1/abc');
    must(
      Array.from(block(t.el)?.querySelectorAll('button') ?? []).find(
        (b) => b.textContent?.trim() === '儲存網址',
      ),
    ).click();
    await t.settle();
    expect(t.events.setDiscordWebhook).toHaveBeenCalledWith(
      'e1',
      'https://discord.com/api/webhooks/1/abc',
    );
    expect(t.events.getEvent).toHaveBeenCalledTimes(2);
    expect(t.fixture.componentInstance.hasUnsavedChanges()).toBe(false);
  });

  it('sends a test message by its own call and reads the page again', async () => {
    const t = await setup({ ev: event({ discordEnabled: true, discordWebhookSet: true }) });
    must(
      Array.from(block(t.el)?.querySelectorAll('button') ?? []).find(
        (b) => b.textContent?.trim() === '試發一則',
      ),
    ).click();
    await t.settle();
    expect(t.events.sendDiscordTest).toHaveBeenCalledWith('e1');
    expect(t.events.getEvent).toHaveBeenCalledTimes(2);
    expect(t.toast.show).toHaveBeenCalledWith('已發到頻道');
  });

  it('says the state the server reports', async () => {
    const t = await setup({
      ev: event({ discordEnabled: true, discordWebhookSet: true, discordWebhookFailed: true }),
    });
    expect(block(t.el)?.textContent).toContain('發不出去');
  });

  it('warns when only the signed in see the page', async () => {
    const t = await setup({
      ev: event({
        discordEnabled: true,
        settings: create(EventSettingsSchema, {
          ...must(event().settings),
          visibility: ItemVisibility.SIGNED_IN,
        }),
      }),
    });
    expect(block(t.el)?.textContent).toContain('頻道裡的人仍會看到名稱和連結');
  });
});
