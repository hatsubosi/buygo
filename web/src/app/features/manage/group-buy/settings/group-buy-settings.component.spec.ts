import { DIALOG_DATA } from '@angular/cdk/dialog';
import { Location } from '@angular/common';
import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter, Router } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { Code, ConnectError } from '@connectrpc/connect';
import { of } from 'rxjs';
import { describe, expect, it, vi } from 'vitest';
import { overrideDeviceTimeZone } from '../../../../shared/utils/local-time';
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
  GroupBuySchema,
  GroupBuySettingsSchema,
  PickupInfoMode,
  PickupType,
  PricingMode,
  ProxyFeeKind,
  RoundingMethod,
  type GroupBuy,
  type GroupBuySettings,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { ImagePurpose } from '../../../../core/api/gen/buygo/v1/upload_pb';
import { MeSchema } from '../../../../core/api/gen/buygo/v1/user_pb';
import { AuthService } from '../../../../core/auth/auth.service';
import { ManagerService } from '../../../../core/manager/manager.service';
import { EventService } from '../../../../core/event/event.service';
import { GroupBuyService } from '../../../../core/groupbuy/groupbuy.service';
import { ImageUploadService } from '../../../../core/upload/image-upload.service';
import { ImageError } from '../../../../core/upload/shrink-image';
import { FavoritesService } from '../../../../core/user/favorites.service';
import type { UiConfirmData } from '../../../../shared/ui/dialog/confirm-dialog';
import { UiDialog, UiDialogRef } from '../../../../shared/ui/dialog/dialog.service';
import { UiToastService } from '../../../../shared/ui/toast/toast.service';
import { coverColour } from '../../../../shared/utils/cover-colour';
import { GroupBuySettingsComponent, statusTexts } from './group-buy-settings.component';
import { StatusDialogComponent, type StatusDialogData } from './status-dialog';

/** The value, or a failed test when it is missing. */
function must<T>(value: T | null | undefined): T {
  if (value === null || value === undefined) throw new Error('missing');
  return value;
}

const MIA = create(UserRefSchema, { id: 'u-mia', displayName: 'Mia' });

function groupBuy(extra: Partial<Omit<GroupBuy, '$typeName'>> = {}): GroupBuy {
  return create(GroupBuySchema, {
    id: 'g1',
    canManage: true,
    isCreator: true,
    creator: { id: 'u-an', displayName: '小安' },
    status: LifecycleStatus.DRAFT,
    effectiveStatus: LifecycleStatus.DRAFT,
    coverImageUrl: '',
    settings: create(GroupBuySettingsSchema, {
      title: '冬季代購',
      sourceCurrency: 'JPY',
      exchangeRate: '0.215',
      rounding: { method: RoundingMethod.CEIL, digit: 0 },
      payment: { cashEnabled: true },
      pickupOptions: [{ type: PickupType.SELF, fee: 0n, note: '面交（限雙北）' }],
    }),
    ...extra,
  });
}

interface Options {
  products?: { bundle?: { bundles: object[] } }[];
  bundles?: object[];
  id?: string | null;
  gb?: GroupBuy;
  favorites?: UserRef[];
  /** The first ListFavoriteManagers fails. */
  favoritesFail?: boolean;
  favoriteVips?: UserRef[];
  /** ListFavoriteVips fails. */
  favoriteVipsFail?: boolean;
  /** The group buy's VIP list. */
  vips?: UserRef[];
  /** ListGroupBuyVips fails. */
  vipsFail?: boolean;
  state?: unknown;
  dialogResult?: unknown;
  /** The signed-in user's display name. */
  displayName?: string;
}

async function setup(o: Options = {}) {
  const gb = o.gb ?? groupBuy();
  const groupBuys = {
    getGroupBuy: vi.fn().mockResolvedValue({ groupBuy: gb, products: o.products ?? [] }),
    listBundles: vi.fn().mockResolvedValue(o.bundles ?? []),
    updateGroupBuy: vi
      .fn()
      .mockImplementation(async (_id: string, s: GroupBuySettings) => groupBuy({ settings: s })),
    createGroupBuy: vi.fn().mockResolvedValue(groupBuy({ id: 'g-new' })),
    addManagersFromFavorites: vi.fn().mockResolvedValue([]),
    updateStatus: vi.fn(),
    setDiscordWebhook: vi.fn().mockResolvedValue(undefined),
    sendDiscordTest: vi.fn().mockResolvedValue({ discordWebhookFailed: false }),
    deleteGroupBuy: vi.fn().mockResolvedValue(undefined),
    listRateRoundingTemplates: vi.fn().mockResolvedValue([]),
    listVips: vi.fn().mockResolvedValue(o.vips ?? []),
    setVipRate: vi.fn().mockResolvedValue(gb),
  };
  if (o.vipsFail) groupBuys.listVips.mockRejectedValue(new Error('down'));
  const uploads = { upload: vi.fn() };
  const opened: { component: unknown; data: unknown }[] = [];
  const dialog = {
    open: vi.fn((component: unknown, options: { data: unknown }) => {
      opened.push({ component, data: options.data });
      return { closed: of('dialogResult' in o ? o.dialogResult : true) };
    }),
  };
  const toast = { show: vi.fn(), error: vi.fn() };
  const listFavorites = vi.fn().mockResolvedValue(o.favorites ?? []);
  if (o.favoritesFail) listFavorites.mockRejectedValueOnce(new Error('down'));
  const listFavoriteVips = vi.fn().mockResolvedValue(o.favoriteVips ?? []);
  if (o.favoriteVipsFail) listFavoriteVips.mockRejectedValue(new Error('down'));
  const manager = {
    showGroupBuy: vi.fn(),
    reopenFrame: vi.fn(),
    listCosts: vi.fn().mockResolvedValue({ costs: [{ shareConfirmedAt: { seconds: 1n } }] }),
  };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: GroupBuyService, useValue: groupBuys },
      { provide: EventService, useValue: {} },
      { provide: ManagerService, useValue: manager },
      {
        provide: FavoritesService,
        useValue: { list: listFavorites, listVips: listFavoriteVips },
      },
      { provide: ImageUploadService, useValue: uploads },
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
          snapshot: { paramMap: convertToParamMap(o.id === null ? {} : { id: o.id ?? 'g1' }) },
        },
      },
    ],
  });
  const router = TestBed.inject(Router);
  const navigate = vi.spyOn(router, 'navigate').mockResolvedValue(true);
  const navigateByUrl = vi.spyOn(router, 'navigateByUrl').mockResolvedValue(true);
  const fixture = TestBed.createComponent(GroupBuySettingsComponent);
  fixture.detectChanges();
  await fixture.whenStable();
  fixture.detectChanges();
  const el = fixture.nativeElement as HTMLElement;
  const button = (text: string) =>
    Array.from(el.querySelectorAll('button')).find((b) => b.textContent?.trim() === text);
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
  const click = (text: string) => {
    const b = button(text);
    if (!b) throw new Error(`no button: ${text}`);
    b.click();
  };
  const settle = async () => {
    await fixture.whenStable();
    fixture.detectChanges();
  };
  return {
    fixture,
    el,
    manager,
    button,
    click,
    input,
    type,
    settle,
    groupBuys,
    uploads,
    dialog,
    opened,
    toast,
    navigate,
    navigateByUrl,
  };
}

describe('GroupBuySettingsComponent', () => {
  it('fills the form and saves every setting', async () => {
    const ctx = await setup();
    // The frame's head shows the group buy the page read, then what it saved.
    expect(ctx.manager.showGroupBuy.mock.calls[0][0].settings?.title).toBe('冬季代購');
    expect(ctx.input('標題').value).toBe('冬季代購');
    expect(ctx.input('自取的備註').value).toBe('面交（限雙北）');
    expect(
      ctx
        .input('自取的備註')
        .closest('ui-field')
        ?.querySelector('label')
        ?.textContent?.replace(/\s+/g, ''),
    ).toBe('給成員看的備註（選填）');
    expect(ctx.el.textContent).toContain('7 / 30');
    ctx.type(ctx.input('標題'), '冬季東京代購');
    await ctx.settle();
    ctx.click('儲存');
    await ctx.settle();
    const [id, sent] = ctx.groupBuys.updateGroupBuy.mock.calls[0] as [string, GroupBuySettings];
    expect(id).toBe('g1');
    expect(sent.title).toBe('冬季東京代購');
    expect(sent.pickupOptions[0].note).toBe('面交（限雙北）');
    expect(ctx.toast.show).toHaveBeenCalledWith('已儲存');
    expect(ctx.manager.showGroupBuy).toHaveBeenLastCalledWith(
      await ctx.groupBuys.updateGroupBuy.mock.results[0].value,
    );
  });

  it('has unsaved changes from the first edit until they are saved', async () => {
    const t = await setup();
    const page = t.fixture.componentInstance;
    expect(page.hasUnsavedChanges()).toBe(false);
    t.type(t.input('標題'), '新的名稱');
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
    t.type(t.input('標題'), '新的名稱');
    expect(page.hasUnsavedChanges()).toBe(true);
    let onLeaving: boolean | undefined;
    t.navigate.mockImplementation(async () => {
      onLeaving = page.hasUnsavedChanges();
      return true;
    });
    t.type(t.input('報價匯率'), '0.22');
    t.click('建立團購');
    await t.settle();
    expect(onLeaving).toBe(false);
  });

  it('shows the refusal beside 儲存 and keeps what was typed', async () => {
    const ctx = await setup();
    ctx.groupBuys.updateGroupBuy.mockRejectedValue(
      new ConnectError('有 3 張訂單選了自取，不能拿掉', Code.FailedPrecondition),
    );
    ctx.type(ctx.input('標題'), '改過的標題');
    await ctx.settle();
    ctx.click('儲存');
    await ctx.settle();
    expect(ctx.el.querySelector('[data-testid="save-error"]')?.textContent).toBe(
      '有 3 張訂單選了自取，不能拿掉',
    );
    expect(ctx.input('標題').value).toBe('改過的標題');
  });

  it('does not send a form with a wrong field', async () => {
    const ctx = await setup();
    ctx.type(ctx.input('標題'), '');
    ctx.type(ctx.input('報價匯率'), '0');
    await ctx.settle();
    ctx.click('儲存');
    await ctx.settle();
    expect(ctx.groupBuys.updateGroupBuy).not.toHaveBeenCalled();
    expect(ctx.el.textContent).toContain('請填寫標題');
    expect(ctx.el.textContent).toContain('請填大於 0 的數字');
  });

  it('refuses an http link for the convenience-store system and sends an https one', async () => {
    const ctx = await setup({
      gb: groupBuy({
        settings: create(GroupBuySettingsSchema, {
          title: '冬季代購',
          sourceCurrency: 'JPY',
          exchangeRate: '0.215',
          rounding: { method: RoundingMethod.CEIL, digit: 0 },
          payment: { cashEnabled: true },
          pickupOptions: [
            { type: PickupType.STORE, fee: 0n, infoMode: PickupInfoMode.EXTERNAL_LINK },
          ],
        }),
      }),
    });
    const link = () =>
      must(ctx.el.querySelector<HTMLInputElement>('input[formcontrolname="storeExternalUrl"]'));
    ctx.type(link(), 'http://emap.example/x');
    await ctx.settle();
    ctx.click('儲存');
    await ctx.settle();
    expect(ctx.groupBuys.updateGroupBuy).not.toHaveBeenCalled();
    expect(ctx.el.textContent).toContain('請填 https:// 開頭的網址');
    ctx.type(link(), 'https://emap.example/x');
    await ctx.settle();
    ctx.click('儲存');
    await ctx.settle();
    expect(ctx.groupBuys.updateGroupBuy).toHaveBeenCalledTimes(1);
  });

  it('says not found for a group buy the caller cannot manage', async () => {
    const ctx = await setup({ gb: groupBuy({ canManage: false }) });
    expect(ctx.el.textContent).toContain('找不到這個團購');
    TestBed.resetTestingModule();
    const ctx2 = await setup();
    ctx2.groupBuys.getGroupBuy.mockRejectedValue(new ConnectError('', Code.NotFound));
    await ctx2.fixture.componentInstance['load']();
    ctx2.fixture.detectChanges();
    expect(ctx2.el.textContent).toContain('找不到這個團購');
  });

  it('creates a group buy, adds the ticked favourites, then opens its settings', async () => {
    const ctx = await setup({ id: null, favorites: [MIA] });
    expect(ctx.el.querySelector('h1')?.textContent).toBe('開新團購');
    expect(ctx.el.querySelector('.favs + ui-alert.tone-warn')?.textContent?.trim()).toBe(
      '管理員看得到所有成員的收件資料與付款紀錄',
    );
    const box = Array.from(ctx.el.querySelectorAll<HTMLInputElement>('.favs input'))[0];
    expect(box.checked).toBe(false);
    box.checked = true;
    box.dispatchEvent(new Event('change'));
    ctx.type(ctx.input('標題'), '春季代購');
    ctx.type(ctx.input('報價匯率'), '0.22');
    ctx.click('建立團購');
    await ctx.settle();
    expect(ctx.groupBuys.createGroupBuy).toHaveBeenCalled();
    expect(ctx.groupBuys.addManagersFromFavorites).toHaveBeenCalledWith('g-new', ['u-mia']);
    expect(ctx.navigate).toHaveBeenCalledWith(['/manage/g', 'g-new', 'settings'], {
      state: undefined,
    });
  });

  it('still opens the settings when adding the managers fails, and says so there', async () => {
    const ctx = await setup({ id: null, favorites: [MIA] });
    ctx.groupBuys.addManagersFromFavorites.mockRejectedValue(new ConnectError('', Code.Internal));
    const box = must(ctx.el.querySelector<HTMLInputElement>('.favs input'));
    box.checked = true;
    box.dispatchEvent(new Event('change'));
    ctx.type(ctx.input('標題'), '春季代購');
    ctx.type(ctx.input('報價匯率'), '0.22');
    ctx.click('建立團購');
    await ctx.settle();
    expect(ctx.navigate).toHaveBeenCalledWith(['/manage/g', 'g-new', 'settings'], {
      state: { managersFailed: true },
    });
    TestBed.resetTestingModule();
    const after = await setup({ state: { managersFailed: true } });
    expect(after.el.textContent).toContain('團購已建立，管理員沒有加入成功');
  });

  it('confirms a status change and reports the server reason', async () => {
    const ctx = await setup();
    const open = Array.from(ctx.el.querySelectorAll('ui-segmented button')).find(
      (b) => b.textContent?.trim() === '開放中',
    ) as HTMLButtonElement;
    open.click();
    const data = ctx.opened[0].data as StatusDialogData;
    expect(data.title).toBe('改成開放中？');
    expect(data.askDeadline).toBe(false);
    expect(ctx.dialog.open.mock.calls[0][1]).toMatchObject({ sheetOnPhone: false });
    ctx.groupBuys.updateStatus.mockRejectedValueOnce(
      new ConnectError('至少要開一種取貨方式', Code.FailedPrecondition),
    );
    await expect(data.run(undefined)).rejects.toThrow('至少要開一種取貨方式');
    ctx.groupBuys.updateStatus.mockResolvedValueOnce(
      groupBuy({ status: LifecycleStatus.OPEN, effectiveStatus: LifecycleStatus.OPEN }),
    );
    await data.run(undefined);
    expect(ctx.groupBuys.updateStatus).toHaveBeenLastCalledWith(
      'g1',
      LifecycleStatus.OPEN,
      undefined,
    );
  });

  it('asks for a new deadline when reopening after the old one passed', async () => {
    const past = timestampFromDate(new Date(Date.now() - 3600e3));
    const gb = groupBuy({ status: LifecycleStatus.OPEN, effectiveStatus: LifecycleStatus.CLOSED });
    must(gb.settings).deadline = past;
    const ctx = await setup({ gb });
    const open = Array.from(ctx.el.querySelectorAll('ui-segmented button')).find(
      (b) => b.textContent?.trim() === '開放中',
    ) as HTMLButtonElement;
    open.click();
    const data = ctx.opened[0].data as StatusDialogData;
    expect(data.title).toBe('重新開放？');
    expect(data.askDeadline).toBe(true);
    expect(ctx.dialog.open.mock.calls[0][1]).toMatchObject({ sheetOnPhone: true });
    ctx.groupBuys.updateStatus.mockResolvedValueOnce(
      groupBuy({ status: LifecycleStatus.OPEN, effectiveStatus: LifecycleStatus.OPEN }),
    );
    await data.run({ clearDeadline: true });
    ctx.fixture.detectChanges();
    expect(ctx.input('截止時間（選填；時間到自動截止）').value).toBe('');
  });

  it('names the deadline zone: Taipei on a Taipei device, the device zone elsewhere', async () => {
    const stored = timestampFromDate(new Date('2026-11-30T15:59:30Z'));
    const withDeadline = () => {
      const gb = groupBuy();
      must(gb.settings).deadline = stored;
      return gb;
    };
    const taipei = await setup({ gb: withDeadline() });
    expect(taipei.el.textContent).toContain('台北時間。已截止後仍可改回開放中。');
    TestBed.resetTestingModule();
    overrideDeviceTimeZone('Asia/Tokyo');
    const tokyo = await setup({ gb: withDeadline() });
    expect(tokyo.el.textContent).toContain('日本時間（Asia/Tokyo）。已截止後仍可改回開放中。');
    // The field reads the stored instant in the device's zone, and saves it unchanged.
    expect(tokyo.input('截止時間（選填；時間到自動截止）').value).toBe('2026-12-01T00:59');
    tokyo.type(tokyo.input('標題'), '新的名稱');
    await tokyo.settle();
    tokyo.click('儲存');
    await tokyo.settle();
    const [, sent] = tokyo.groupBuys.updateGroupBuy.mock.calls[0] as [string, GroupBuySettings];
    expect(sent.deadline).toEqual(stored);
  });

  it('keeps archiving and deleting from a manager', async () => {
    const ctx = await setup({ gb: groupBuy({ isCreator: false }) });
    const segments = Array.from(ctx.el.querySelectorAll('ui-segmented button')).map((b) =>
      b.textContent?.trim(),
    );
    expect(segments).toEqual(['草稿', '開放中', '已截止']);
    expect(ctx.el.textContent).not.toContain('危險操作');
  });

  it('lets the creator delete a group buy without orders', async () => {
    const ctx = await setup();
    expect(ctx.el.textContent).toContain('危險操作');
    ctx.click('刪除這個團購');
    const data = ctx.opened[0].data as UiConfirmData;
    await data.run();
    expect(ctx.groupBuys.deleteGroupBuy).toHaveBeenCalledWith('g1');
    expect(ctx.navigateByUrl).toHaveBeenCalledWith('/manage');
  });

  it('offers only archiving once someone has ordered', async () => {
    const ctx = await setup({ gb: groupBuy({ orderCount: 2 }) });
    expect(ctx.button('刪除這個團購')).toBeUndefined();
    expect(ctx.el.textContent).toContain('已有人下單，所以不能刪除，只能封存。');
    ctx.click('封存這個團購');
    const data = ctx.opened[0].data as StatusDialogData;
    expect(data.danger).toBe(true);
    expect(data.title).toBe('封存這個團購？');
    expect(data.body).toContain('封存 90 天後會清掉收件資料與帳號後五碼，清掉就找不回來');
  });

  it('draws a missing cover as the flat colour of the group buy, and neutral while it is new', async () => {
    const saved = await setup();
    const empty = 'ui-image-pick span[aria-hidden="true"]';
    const cover = must(saved.el.querySelector<HTMLElement>(empty));
    expect(cover.style.background).toBe(coverColour('g1'));
    expect(cover.style.background).toMatch(/^var\(--cover-solid-[1-6]\)$/);
    TestBed.resetTestingModule();
    const fresh = await setup({ id: null });
    expect(must(fresh.el.querySelector<HTMLElement>(empty)).style.background).toBe(
      'var(--surface-sunken)',
    );
  });

  it('uploads a cover and sends its key on save', async () => {
    const ctx = await setup();
    ctx.uploads.upload.mockResolvedValue({
      key: 'cover/u-an/k.jpg',
      publicUrl: 'https://img/k.jpg',
    });
    const file = must(ctx.el.querySelector<HTMLInputElement>('input[type="file"]'));
    Object.defineProperty(file, 'files', { value: [new Blob(['x'], { type: 'image/jpeg' })] });
    file.dispatchEvent(new Event('change'));
    await ctx.settle();
    expect(ctx.uploads.upload).toHaveBeenCalledWith(expect.any(Blob), ImagePurpose.COVER);
    expect(ctx.el.querySelector<HTMLImageElement>('ui-image-pick img')?.src).toBe(
      'https://img/k.jpg',
    );
    await ctx.settle();
    ctx.click('儲存');
    await ctx.settle();
    expect((ctx.groupBuys.updateGroupBuy.mock.calls[0][1] as GroupBuySettings).coverImageKey).toBe(
      'cover/u-an/k.jpg',
    );
  });

  it('shows why a cover could not be uploaded', async () => {
    const ctx = await setup();
    ctx.uploads.upload.mockRejectedValue(new ImageError('圖片縮小後仍超過 10 MiB，請換一張'));
    const file = must(ctx.el.querySelector<HTMLInputElement>('input[type="file"]'));
    Object.defineProperty(file, 'files', { value: [new Blob(['x'])] });
    file.dispatchEvent(new Event('change'));
    await ctx.settle();
    expect(ctx.el.textContent).toContain('圖片縮小後仍超過 10 MiB，請換一張');
  });

  it('previews the price conversion without saving it', async () => {
    const ctx = await setup({ id: null });
    const preview = () =>
      ctx.el.querySelector('[data-testid="price-preview"]')?.textContent?.trim();
    expect(preview()).toBe('—');
    ctx.type(ctx.input('報價匯率'), '0.26');
    await ctx.settle();
    expect(preview()).toBe('¥1,000 → NT$260');
    ctx.type(ctx.input('試算'), '1458');
    await ctx.settle();
    expect(preview()).toBe('¥1,458 → NT$380');
    ctx.type(ctx.input('試算'), '１，４５８');
    ctx.type(ctx.input('報價匯率'), '0.2６0');
    await ctx.settle();
    expect(preview()).toBe('¥1,458 → NT$380');
    ctx.type(ctx.input('報價匯率'), '0.26');
    ctx.type(ctx.input('試算'), '1e3');
    await ctx.settle();
    expect(preview()).toBe('—');
    ctx.type(ctx.input('試算'), '1458');
    ctx.type(ctx.input('報價匯率'), '0,26');
    await ctx.settle();
    expect(preview()).toBe('—');
    ctx.type(ctx.input('報價匯率'), '0.26');
    await ctx.settle();
    const select = must(
      Array.from(ctx.el.querySelectorAll('select')).find((s) =>
        s.closest('label')?.textContent?.includes('進位方式'),
      ),
    );
    select.selectedIndex = 2;
    select.dispatchEvent(new Event('change'));
    await ctx.settle();
    expect(preview()).toBe('¥1,458 → NT$379');
    ctx.type(ctx.input('報價匯率'), '0');
    await ctx.settle();
    expect(preview()).toBe('—');
    ctx.type(ctx.input('報價匯率'), '0.26');
    ctx.type(ctx.input('標題'), '東京');
    ctx.click('建立團購');
    await ctx.settle();
    const sent = ctx.groupBuys.createGroupBuy.mock.calls[0][0] as GroupBuySettings;
    expect(
      JSON.stringify(sent, (_k, v) => (typeof v === 'bigint' ? v.toString() : v)),
    ).not.toContain('1458');
    expect(Object.keys(sent)).not.toContain('previewAmount');
  });

  it('fills rate and rounding from a template', async () => {
    const ctx = await setup({
      dialogResult: {
        id: 't1',
        name: '韓國',
        sourceCurrency: 'KRW',
        exchangeRate: '0.0235',
        rounding: { method: RoundingMethod.ROUND, digit: 1 },
      },
    });
    ctx.click('套用匯率進位模板');
    await ctx.settle();
    expect(ctx.input('報價匯率').value).toBe('0.0235');
    await ctx.settle();
    ctx.click('儲存');
    await ctx.settle();
    const sent = ctx.groupBuys.updateGroupBuy.mock.calls[0][1] as GroupBuySettings;
    expect([sent.sourceCurrency, sent.rounding?.method, sent.rounding?.digit]).toEqual([
      'KRW',
      RoundingMethod.ROUND,
      1,
    ]);
  });

  // VP-09: a template could change the currency the VIP rate was quoted for.
  it('applies no rate template while a VIP rate is set', async () => {
    const ctx = await setup({ gb: groupBuy({ vipExchangeRate: '0.2' }) });
    ctx.click('套用匯率進位模板');
    await ctx.settle();
    expect(ctx.opened).toHaveLength(0);
    expect(ctx.toast.show).toHaveBeenCalledWith('請先清掉 VIP 匯率');
  });

  it('words every status change', () => {
    expect(statusTexts('closed', 'open').action).toBe('重新開放');
    expect(statusTexts('archived', 'closed').action).toBe('還原');
    expect(statusTexts('open', 'closed').action).toBe('改成已截止');
    expect(statusTexts('open', 'draft').action).toBe('改回草稿');
    expect(statusTexts('closed', 'archived').action).toBe('封存');
    expect(statusTexts('closed', 'archived').body).toContain(
      '封存 90 天後會清掉收件資料與帳號後五碼',
    );
  });

  it.each([null, 'g1'])(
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

describe('常用 VIP on a new group buy (VP-12)', () => {
  const hint = (el: HTMLElement) => el.querySelector('#vip [data-testid="new-vips-hint"]');

  it('says how many will be copied', async () => {
    const t = await setup({ id: null, favoriteVips: [MIA] });
    expect(hint(t.el)?.textContent?.trim()).toBe(
      '建立後會帶入你的常用 VIP（1 位），之後可以在這裡調整。',
    );
  });

  it('says nothing when the list is empty', async () => {
    const t = await setup({ id: null });
    expect(hint(t.el)).toBeNull();
  });

  it('says nothing, and shows no error, when the list cannot be read', async () => {
    const t = await setup({ id: null, favoriteVipsFail: true });
    expect(hint(t.el)).toBeNull();
    expect(t.el.querySelector('[role="alert"]')).toBeNull();
  });

  it('says nothing on the settings page of an existing group buy', async () => {
    const t = await setup({ favoriteVips: [MIA] });
    expect(hint(t.el)).toBeNull();
  });

  it('sums up its panel as how many will be copied', async () => {
    const t = await setup({ id: null, favoriteVips: [MIA] });
    expect(t.el.querySelector('#vip summary .now')?.textContent).toBe('建立後帶入常用 VIP 1 位');
  });

  it('has no VIP panel when the list is empty', async () => {
    const t = await setup({ id: null });
    expect(t.el.querySelector('#vip')).toBeNull();
  });
});

describe('the VIP panel of a group buy', () => {
  const now = (el: HTMLElement) => el.querySelector('#vip summary .now')?.textContent;
  const currencyHint = (el: HTMLElement) =>
    el.querySelector('#price [data-testid="vip-currency-hint"]')?.textContent?.trim();

  it('holds the VIP section, outside 價格換算', async () => {
    const t = await setup();
    expect(t.el.querySelector('#vip app-vips-section')).not.toBeNull();
    expect(t.el.querySelector('#price app-vips-section')).toBeNull();
  });

  it.each([
    ['0.2', 1, 'VIP 匯率 0.2，1 人'],
    ['0.2', 0, 'VIP 匯率 0.2，名單沒有人'],
    ['', 1, '沒有設 VIP 匯率，名單 1 人'],
    ['', 0, '還沒設定'],
  ])('sums up a rate of "%s" and %i people', async (vipExchangeRate, people, line) => {
    const t = await setup({ gb: groupBuy({ vipExchangeRate }), vips: people ? [MIA] : [] });
    await t.settle();
    expect(now(t.el)).toBe(line);
  });

  it('says the list could not be read', async () => {
    const t = await setup({ gb: groupBuy({ vipExchangeRate: '0.2' }), vipsFail: true });
    await t.settle();
    expect(now(t.el)).toBe('VIP 匯率 0.2，名單讀取失敗');
  });

  it.each([
    [true, '要改請先到「VIP」清掉 VIP 匯率。'],
    [false, '要改請創建者先到「VIP」清掉 VIP 匯率。'],
  ])('says by the currency what a VIP rate holds (creator: %s)', async (isCreator, way) => {
    const t = await setup({ gb: groupBuy({ isCreator, vipExchangeRate: '0.2' }) });
    expect(currencyHint(t.el)).toBe(
      `設了 VIP 匯率時不能改來源幣別，也不能套用匯率進位模板；${way}已經有人下單或有待審核的提出時，清掉也不能改來源幣別。`,
    );
  });

  it('says nothing about the currency in the VIP hint once a set was opened', async () => {
    const t = await setup({
      gb: groupBuy({ vipExchangeRate: '0.2' }),
      products: [{ bundle: { bundles: [{}] } }],
    });
    expect(currencyHint(t.el)).not.toContain('不能改來源幣別');
  });

  it.each([
    [true, '要套用請先到「VIP」清掉 VIP 匯率。'],
    [false, '要套用請創建者先到「VIP」清掉 VIP 匯率。'],
  ])('names the template alone once a set was opened (creator: %s)', async (isCreator, way) => {
    const t = await setup({
      gb: groupBuy({ isCreator, vipExchangeRate: '0.2' }),
      products: [{ bundle: { bundles: [{}] } }],
    });
    expect(currencyHint(t.el)).toBe(`設了 VIP 匯率時不能套用匯率進位模板；${way}`);
  });

  it('leaves the VIP hint out on an archived group buy', async () => {
    const t = await setup({
      gb: groupBuy({ vipExchangeRate: '0.2', effectiveStatus: LifecycleStatus.ARCHIVED }),
    });
    expect(currencyHint(t.el)).toBeUndefined();
  });

  it('says nothing by the currency without a VIP rate', async () => {
    const t = await setup();
    expect(currencyHint(t.el)).toBeUndefined();
  });

  const currency = (el: HTMLElement) =>
    must(el.querySelector<HTMLSelectElement>('[formcontrolname="sourceCurrency"]'));
  /** Presses 儲存 VIP 匯率 with an empty field; the next read answers `next`. */
  const clearRate = async (t: Awaited<ReturnType<typeof setup>>, next: GroupBuy) => {
    t.groupBuys.getGroupBuy.mockResolvedValue({ groupBuy: next, products: [] });
    t.type(must(t.el.querySelector<HTMLInputElement>('[data-testid="vip-rate"]')), '');
    t.click('儲存 VIP 匯率');
    await t.settle();
    await t.settle();
  };

  it('holds the currency while a VIP rate is set, and frees it once cleared', async () => {
    const t = await setup({ gb: groupBuy({ vipExchangeRate: '0.2' }) });
    expect(currency(t.el).disabled).toBe(true);
    await clearRate(t, groupBuy());
    expect(currency(t.el).disabled).toBe(false);
    expect(t.button('儲存')).toBeUndefined();
  });

  it('keeps the currency held after the rate is cleared once a set was opened', async () => {
    const products = [{ bundle: { bundles: [{}] } }];
    const t = await setup({ gb: groupBuy({ vipExchangeRate: '0.2' }), products });
    t.groupBuys.getGroupBuy.mockResolvedValue({ groupBuy: groupBuy(), products });
    t.type(must(t.el.querySelector<HTMLInputElement>('[data-testid="vip-rate"]')), '');
    t.click('儲存 VIP 匯率');
    await t.settle();
    await t.settle();
    expect(currency(t.el).disabled).toBe(true);
  });

  it('saves the stored currency while a VIP rate holds it', async () => {
    const t = await setup({ gb: groupBuy({ vipExchangeRate: '0.2' }) });
    t.type(t.input('標題'), '新的名稱');
    await t.settle();
    t.click('儲存');
    await t.settle();
    const sent = t.groupBuys.updateGroupBuy.mock.calls[0][1] as GroupBuySettings;
    expect(sent.sourceCurrency).toBe('JPY');
  });

  const pick = async (t: Awaited<ReturnType<typeof setup>>, code: string) => {
    const select = currency(t.el);
    select.value = code;
    select.dispatchEvent(new Event('change'));
    await t.settle();
  };
  /** Presses 儲存 VIP 匯率 with 0.2; the next read answers a rated group buy. */
  const saveRate = async (
    t: Awaited<ReturnType<typeof setup>>,
    products: { bundle?: { bundles: object[] } }[] = [],
  ) => {
    t.groupBuys.getGroupBuy.mockResolvedValue({
      groupBuy: groupBuy({ vipExchangeRate: '0.2' }),
      products,
    });
    t.type(must(t.el.querySelector<HTMLInputElement>('[data-testid="vip-rate"]')), '0.2');
    t.click('儲存 VIP 匯率');
    await t.settle();
    await t.settle();
  };

  it('leaves an unsaved other currency to be sent once a rate is saved', async () => {
    const t = await setup();
    await pick(t, 'KRW');
    await saveRate(t);
    expect(currency(t.el).disabled).toBe(false);
    expect(currency(t.el).selectedOptions[0].value).toBe('KRW');
    t.click('儲存');
    await t.settle();
    const sent = t.groupBuys.updateGroupBuy.mock.calls[0][1] as GroupBuySettings;
    expect(sent.sourceCurrency).toBe('KRW');
  });

  it('disables an unsaved other currency as it is once a set was opened', async () => {
    const t = await setup();
    await pick(t, 'KRW');
    await saveRate(t, [{ bundle: { bundles: [{}] } }]);
    expect(currency(t.el).disabled).toBe(true);
    expect(currency(t.el).selectedOptions[0].value).toBe('KRW');
  });

  it('holds the currency again after a successful 儲存 under a rate', async () => {
    const t = await setup();
    await pick(t, 'KRW');
    await saveRate(t);
    await pick(t, 'JPY');
    t.type(t.input('標題'), '新的名稱');
    await t.settle();
    expect(currency(t.el).disabled).toBe(false);
    t.groupBuys.updateGroupBuy.mockImplementation(async (_id: string, s: GroupBuySettings) =>
      groupBuy({ settings: s, vipExchangeRate: '0.2' }),
    );
    t.click('儲存');
    await t.settle();
    await t.settle();
    expect(currency(t.el).disabled).toBe(true);
  });

  it('holds the currency again after 還原 under a rate', async () => {
    const t = await setup();
    await pick(t, 'KRW');
    await saveRate(t);
    t.click('還原');
    await t.settle();
    expect(currency(t.el).disabled).toBe(true);
    expect(currency(t.el).selectedOptions[0].value).toBe('JPY');
  });

  it('holds a stored currency other than the form default from the first read', async () => {
    const gb = groupBuy({ vipExchangeRate: '0.2' });
    must(gb.settings).sourceCurrency = 'KRW';
    const t = await setup({ gb });
    expect(currency(t.el).disabled).toBe(true);
    expect(currency(t.el).selectedOptions[0].value).toBe('KRW');
  });

  it.each([
    ['a manager', { isCreator: false }],
    ['an archived group buy', { effectiveStatus: LifecycleStatus.ARCHIVED }],
  ])('holds the currency under a rate for %s', async (_, extra) => {
    const t = await setup({ gb: groupBuy({ vipExchangeRate: '0.2', ...extra }) });
    expect(currency(t.el).disabled).toBe(true);
  });

  it('leaves the currency of a new group buy free', async () => {
    const t = await setup({ id: null, favoriteVips: [MIA] });
    expect(currency(t.el).disabled).toBe(false);
  });

  it('is read only for a manager', async () => {
    const t = await setup({
      gb: groupBuy({ isCreator: false, vipExchangeRate: '0.2' }),
      vips: [MIA],
    });
    await t.settle();
    const panel = must(t.el.querySelector('#vip'));
    expect(panel.querySelector('[data-testid="vip-rate-text"]')?.textContent).toContain('0.2');
    expect(panel.querySelector('[data-testid="vip-row"]')?.textContent).toContain('Mia');
    expect(panel.querySelectorAll('button, input')).toHaveLength(0);
  });
});

describe('the frame of the group buy settings page', () => {
  const fold = (el: HTMLElement, id: string) =>
    must(el.querySelector<HTMLDetailsElement>(`#${id} details`));
  const index = (el: HTMLElement) =>
    Array.from(el.querySelectorAll<HTMLButtonElement>('nav[aria-label="設定的目錄"] button'));

  it('keeps status and deadline open at the top, and folds the rest with how each is set', async () => {
    const t = await setup();
    expect(t.el.querySelector('#status h3')?.textContent).toBe('狀態與截止');
    expect(t.el.querySelector('#status details')).toBeNull();
    expect(
      ['basic', 'visibility', 'contacts', 'price', 'vip', 'payment', 'pickup', 'managers'].map(
        (id) => fold(t.el, id).open,
      ),
    ).toEqual([true, false, false, false, false, false, false, false]);
    const now = (id: string) => t.el.querySelector(`#${id} summary .now`)?.textContent;
    expect(now('visibility')).toBe('所有人，會出現在首頁');
    expect(now('contacts')).toBe('還沒有。成員只會看到主辦人的名字');
    expect(now('basic')).toContain('冬季代購。');
    expect(now('price')).toMatch(/^JPY 日圓，報價匯率 [\d.]+，.+到.+$/);
    expect(now('payment')).toMatch(/^(訂時先收|出貨時收)。/);
    expect(now('pickup')).toContain('自取');
    expect(now('managers')).toContain('創建者是');
  });

  it('shows the save bar only once something changed, naming the parts', async () => {
    const t = await setup();
    expect(t.button('儲存')).toBeUndefined();
    expect(t.button('還原')).toBeUndefined();
    t.type(t.input('標題'), '新的名稱');
    await t.settle();
    const bar = must(t.el.querySelector('[role="group"][aria-label="儲存設定"]'));
    expect(bar.textContent).toContain('有還沒儲存的變更');
    expect(t.el.querySelector('[data-testid="changed-parts"]')?.textContent).toBe('基本資料');
    expect(t.el.querySelector('#basic summary ui-chip')?.textContent?.trim()).toBe('改過');
    expect(t.el.querySelector('#price summary ui-chip')).toBeNull();
    t.type(t.input('報價匯率'), '0.3');
    await t.settle();
    expect(t.el.querySelector('[data-testid="changed-parts"]')?.textContent).toBe(
      '基本資料、價格換算',
    );
    expect(
      index(t.el)
        .filter((b) => b.classList.contains('is-changed'))
        .map((b) => b.textContent?.trim().split(/\s+/)[0]),
    ).toEqual(['基本資料', '價格換算']);
    t.click('儲存');
    await t.settle();
    await t.settle();
    expect(t.button('儲存')).toBeUndefined();
    expect(t.el.querySelector('summary ui-chip')).toBeNull();
  });

  it('puts everything back with 還原, sending nothing', async () => {
    const t = await setup();
    t.type(t.input('標題'), '新的名稱');
    await t.settle();
    t.click('還原');
    await t.settle();
    expect(t.input('標題').value).toBe('冬季代購');
    expect(t.fixture.componentInstance.hasUnsavedChanges()).toBe(false);
    expect(t.button('儲存')).toBeUndefined();
    expect(t.groupBuys.updateGroupBuy).not.toHaveBeenCalled();
  });

  it('opens a folded part that has a mistake and moves to the field', async () => {
    const t = await setup();
    expect(fold(t.el, 'price').open).toBe(false);
    t.type(t.input('報價匯率'), '0');
    await t.settle();
    t.click('儲存');
    await t.settle();
    expect(t.groupBuys.updateGroupBuy).not.toHaveBeenCalled();
    expect(fold(t.el, 'price').open).toBe(true);
    expect(fold(t.el, 'payment').open).toBe(false);
    expect(document.activeElement).toBe(t.input('報價匯率'));
  });

  it('opens the part a line of the index asks for and moves there', async () => {
    const t = await setup();
    const line = must(index(t.el).find((b) => b.textContent?.trim() === '收款'));
    line.click();
    await t.settle();
    expect(fold(t.el, 'payment').open).toBe(true);
    expect(document.activeElement).toBe(t.el.querySelector('#payment summary'));
    expect(index(t.el).map((b) => b.textContent?.trim())).toEqual([
      '狀態與截止',
      '基本資料',
      '誰看得到',
      '主辦人聯絡方式',
      '價格換算',
      'VIP',
      '代購',
      '收款',
      '取貨方式與國內運費',
      '創建者與管理員',
      '危險操作',
    ]);
  });

  it('leaves 危險操作 out of the index for a manager', async () => {
    const t = await setup({ gb: groupBuy({ isCreator: false }) });
    expect(index(t.el).map((b) => b.textContent?.trim())).not.toContain('危險操作');
  });

  it('shows the fee and note of a way to pick up only once it is offered', async () => {
    const t = await setup();
    const row = (key: string) => must(t.el.querySelector(`[data-testid="pickup-${key}"]`));
    expect(row('self').querySelector('input[type="number"]')).not.toBeNull();
    const off = ['self', 'store', 'home'].filter(
      (k) => !must(row(k).querySelector<HTMLInputElement>('input[type="checkbox"]')).checked,
    );
    expect(off.length).toBeGreaterThan(0);
    for (const key of off) expect(row(key).querySelector('input[type="number"]')).toBeNull();
    must(row(off[0]).querySelector<HTMLInputElement>('input[type="checkbox"]')).click();
    await t.settle();
    expect(row(off[0]).querySelector('input[type="number"]')).not.toBeNull();
  });

  it('keeps an empty optional field behind 「加上」 until it is asked for', async () => {
    const t = await setup({ id: null });
    const field = () => t.el.querySelector<HTMLInputElement>('[formcontrolname="noticeText"]');
    expect(field()).toBeNull();
    const add = must(
      Array.from(t.el.querySelectorAll('button[uiAdd]')).find((b) =>
        b.textContent?.includes('注意事項'),
      ) as HTMLButtonElement | undefined,
    );
    add.click();
    await t.settle();
    expect(field()).not.toBeNull();
    expect(document.activeElement).toBe(field());
  });

  it('starts a new group buy with what has to be filled in open, and always has its button', async () => {
    const t = await setup({ id: null });
    expect(t.el.querySelector('#status')).toBeNull();
    expect(
      ['basic', 'deadline', 'visibility', 'contacts', 'price', 'payment', 'pickup'].map(
        (id) => fold(t.el, id).open,
      ),
    ).toEqual([true, true, false, false, true, false, true]);
    expect(t.el.querySelector('#basic summary .now')?.textContent).toBe('還沒填');
    expect(t.el.querySelector('#deadline summary .now')?.textContent).toBe('沒有截止時間');
    expect(t.el.querySelector('#price summary .now')?.textContent).toBe('還沒填報價匯率');
    expect(t.el.querySelector('#pickup summary .now')?.textContent).toBe('都沒開放');
    expect(t.button('建立團購')).toBeDefined();
    expect(t.button('還原')).toBeUndefined();
    expect(t.el.querySelector('nav[aria-label="開新團購的目錄"]')).not.toBeNull();
  });

  it('while archived shows 已封存 and the one way back, to the creator only', async () => {
    const archived = {
      effectiveStatus: LifecycleStatus.ARCHIVED,
      status: LifecycleStatus.ARCHIVED,
    };
    const t = await setup({ gb: groupBuy(archived) });
    expect(t.el.querySelector('ui-segmented')).toBeNull();
    expect(t.el.querySelector('#status ui-tag')?.textContent?.trim()).toBe('已封存');
    t.click('還原成已截止');
    expect((t.opened[0].data as StatusDialogData).title).toBe('還原成已截止？');
    TestBed.resetTestingModule();
    const manager = await setup({ gb: groupBuy({ ...archived, isCreator: false }) });
    expect(manager.el.querySelector('#status ui-tag')?.textContent?.trim()).toBe('已封存');
    expect(manager.button('還原成已截止')).toBeUndefined();
  });
});

describe('organizer contacts on the group buy settings page (GB-23)', () => {
  const stored = create(OrganizerContactsSchema, {
    visibility: OrganizerContactVisibility.EVERYONE,
    contacts: [{ label: '小安', platform: ContactPlatform.LINE, handle: 'an_buygo' }],
  });
  const withContacts = () =>
    groupBuy({
      settings: create(GroupBuySettingsSchema, {
        ...must(groupBuy().settings),
        organizerContacts: stored,
      }),
    });
  const rowsIn = (el: HTMLElement) =>
    Array.from(el.querySelectorAll<HTMLElement>('[data-testid="contact-row"]'));
  const choosePlatform = (row: HTMLElement, index: number) => {
    const select = must(row.querySelector('select'));
    select.selectedIndex = index;
    select.dispatchEvent(new Event('change'));
  };
  const sentSettings = (t: Awaited<ReturnType<typeof setup>>) =>
    t.groupBuys.updateGroupBuy.mock.calls[0][1] as GroupBuySettings;

  it('shows the stored contacts and who sees them', async () => {
    const t = await setup({ gb: withContacts() });
    const [row] = rowsIn(t.el);
    const [label, handle] = Array.from(row.querySelectorAll('input'));
    expect([label.value, handle.value]).toEqual(['小安', 'an_buygo']);
    expect(must(row.querySelector('select')).selectedOptions[0].textContent?.trim()).toBe('LINE');
    const radios = Array.from(
      t.el.querySelectorAll<HTMLInputElement>(
        '[role="radiogroup"][aria-label="聯絡方式誰看得到"] input',
      ),
    );
    expect(radios.map((r) => r.checked)).toEqual([false, true]);
    expect(t.el.textContent).toContain('已下單的人');
    expect(t.el.textContent).toContain('看得到這一頁的人都看得到');
  });

  it('shows no rows and no audience choice when there are none', async () => {
    const t = await setup();
    expect(rowsIn(t.el).length).toBe(0);
    expect(t.el.querySelector('[role="radiogroup"][aria-label="聯絡方式誰看得到"]')).toBeNull();
    const part = must(t.el.querySelector('#contacts'));
    expect(part.querySelector('summary')?.textContent).toContain('主辦人聯絡方式');
    expect(part.querySelector('summary')?.textContent).toContain(
      '還沒有。成員只會看到主辦人的名字',
    );
  });

  it('saves a new row that starts with the display name, and the chosen audience', async () => {
    const t = await setup({ displayName: '小安' });
    const page = t.fixture.componentInstance;
    t.click('新增聯絡方式');
    t.fixture.detectChanges();
    expect(page.hasUnsavedChanges()).toBe(true);
    const [row] = rowsIn(t.el);
    expect(row.querySelector('input')?.value).toBe('小安');
    choosePlatform(row, 2);
    t.type(row.querySelectorAll('input')[1], '  buygo#1  ');
    t.fixture.detectChanges();
    must(
      t.el.querySelectorAll<HTMLInputElement>(
        '[role="radiogroup"][aria-label="聯絡方式誰看得到"] input',
      )[1],
    ).click();
    await t.settle();
    t.click('儲存');
    await t.settle();
    const sent = sentSettings(t);
    expect(sent.organizerContacts?.visibility).toBe(OrganizerContactVisibility.EVERYONE);
    expect(sent.organizerContacts?.contacts.map((c) => [c.label, c.platform, c.handle])).toEqual([
      ['小安', ContactPlatform.DISCORD, 'buygo#1'],
    ]);
    expect(page.hasUnsavedChanges()).toBe(false);
    expect(rowsIn(t.el).length).toBe(1);
  });

  it('does not send a row that is missing something, and says what', async () => {
    const t = await setup();
    t.click('新增聯絡方式');
    t.fixture.detectChanges();
    await t.settle();
    t.click('儲存');
    await t.settle();
    expect(t.groupBuys.updateGroupBuy).not.toHaveBeenCalled();
    const errors = Array.from(t.el.querySelectorAll('.ui-field__error')).map((e) => e.textContent);
    expect(errors).toEqual(['請填寫稱呼', '請選擇平台', '請填寫帳號']);
  });

  it('allows five rows and no sixth', async () => {
    const t = await setup();
    for (let i = 0; i < 6; i++) {
      const add = must(t.button('新增聯絡方式'));
      if (!add.disabled) add.click();
      t.fixture.detectChanges();
    }
    expect(rowsIn(t.el).length).toBe(5);
    expect(must(t.button('新增聯絡方式')).disabled).toBe(true);
    expect(t.el.textContent).toContain('最多 5 個');
  });

  it('saves none when every row is removed, which clears them', async () => {
    const t = await setup({ gb: withContacts() });
    t.click('移除');
    t.fixture.detectChanges();
    expect(rowsIn(t.el).length).toBe(0);
    expect(t.fixture.componentInstance.hasUnsavedChanges()).toBe(true);
    await t.settle();
    t.click('儲存');
    await t.settle();
    expect(sentSettings(t).organizerContacts).toBeUndefined();
  });

  it('sends the stored contacts unchanged when something else is saved', async () => {
    const t = await setup({ gb: withContacts() });
    t.type(t.input('標題'), '新的名稱');
    await t.settle();
    t.click('儲存');
    await t.settle();
    const sent = sentSettings(t);
    expect(sent.organizerContacts?.visibility).toBe(OrganizerContactVisibility.EVERYONE);
    expect(sent.organizerContacts?.contacts.map((c) => c.handle)).toEqual(['an_buygo']);
  });

  it('puts contacts into a new group buy too', async () => {
    const t = await setup({ id: null, displayName: '小安' });
    t.click('新增聯絡方式');
    t.fixture.detectChanges();
    const [row] = rowsIn(t.el);
    choosePlatform(row, 1);
    t.type(row.querySelectorAll('input')[1], 'an');
    t.type(t.input('標題'), '新團');
    t.type(t.input('報價匯率'), '0.22');
    t.click('建立團購');
    await t.settle();
    const [sent] = t.groupBuys.createGroupBuy.mock.calls[0] as [GroupBuySettings];
    expect(sent.organizerContacts?.visibility).toBe(OrganizerContactVisibility.PARTICIPANTS);
    expect(sent.organizerContacts?.contacts.map((c) => c.handle)).toEqual(['an']);
  });
});

describe('who can see it on the group buy settings page (GB-25)', () => {
  const signedIn = () =>
    groupBuy({
      settings: create(GroupBuySettingsSchema, {
        ...must(groupBuy().settings),
        visibility: ItemVisibility.SIGNED_IN,
      }),
    });
  const radios = (el: HTMLElement) =>
    Array.from(el.querySelectorAll<HTMLInputElement>('app-visibility-block input[type="radio"]'));
  const sentSettings = (t: Awaited<ReturnType<typeof setup>>) =>
    t.groupBuys.updateGroupBuy.mock.calls[0][1] as GroupBuySettings;

  it('offers both options, 所有人 chosen for a group buy that says nothing', async () => {
    const t = await setup();
    expect(radios(t.el).map((r) => r.closest('label')?.textContent?.trim())).toEqual([
      '所有人（會出現在首頁）',
      '登入的人（要有連結，不在首頁）',
    ]);
    expect(radios(t.el).map((r) => r.checked)).toEqual([true, false]);
  });

  it('shows a stored 登入的人 and sends it back unchanged', async () => {
    const t = await setup({ gb: signedIn() });
    expect(radios(t.el).map((r) => r.checked)).toEqual([false, true]);
    t.type(t.input('標題'), '新的名稱');
    await t.settle();
    t.click('儲存');
    await t.settle();
    expect(sentSettings(t).visibility).toBe(ItemVisibility.SIGNED_IN);
  });

  it('counts the change as unsaved and saves it', async () => {
    const t = await setup();
    const page = t.fixture.componentInstance;
    expect(page.hasUnsavedChanges()).toBe(false);
    radios(t.el)[1].click();
    t.fixture.detectChanges();
    expect(page.hasUnsavedChanges()).toBe(true);
    await t.settle();
    t.click('儲存');
    await t.settle();
    expect(sentSettings(t).visibility).toBe(ItemVisibility.SIGNED_IN);
    expect(page.hasUnsavedChanges()).toBe(false);
    expect(radios(t.el).map((r) => r.checked)).toEqual([false, true]);
  });

  it('changes back to 所有人', async () => {
    const t = await setup({ gb: signedIn() });
    radios(t.el)[0].click();
    await t.settle();
    t.click('儲存');
    await t.settle();
    expect(sentSettings(t).visibility).toBe(ItemVisibility.EVERYONE);
  });

  it('starts a new group buy with 所有人 and sends it', async () => {
    const t = await setup({ id: null });
    expect(radios(t.el).map((r) => r.checked)).toEqual([true, false]);
    t.type(t.input('標題'), '新團');
    t.type(t.input('報價匯率'), '0.22');
    t.click('建立團購');
    await t.settle();
    const [sent] = t.groupBuys.createGroupBuy.mock.calls[0] as [GroupBuySettings];
    expect(sent.visibility).toBe(ItemVisibility.EVERYONE);
  });

  it('creates a new group buy for 登入的人 when chosen', async () => {
    const t = await setup({ id: null });
    radios(t.el)[1].click();
    t.type(t.input('標題'), '新團');
    t.type(t.input('報價匯率'), '0.22');
    t.click('建立團購');
    await t.settle();
    const [sent] = t.groupBuys.createGroupBuy.mock.calls[0] as [GroupBuySettings];
    expect(sent.visibility).toBe(ItemVisibility.SIGNED_IN);
  });
});

describe('the Discord channel on the group buy settings page (NT-25)', () => {
  const block = (el: HTMLElement) => el.querySelector('app-discord-webhook-block');

  it('is left out unless the server says the feature is on for this caller', async () => {
    const t = await setup();
    expect(block(t.el)).toBeNull();
    expect(t.el.textContent).not.toContain('Discord 頻道');
  });

  it('is left out once archived', async () => {
    const t = await setup({
      gb: groupBuy({ discordEnabled: true, effectiveStatus: LifecycleStatus.ARCHIVED }),
    });
    expect(block(t.el)).toBeNull();
  });

  it('saves by its own call and reads the page again', async () => {
    const t = await setup({ gb: groupBuy({ discordEnabled: true }) });
    const input = must(block(t.el)?.querySelector('input'));
    t.type(input, 'https://discord.com/api/webhooks/1/abc');
    must(
      Array.from(block(t.el)?.querySelectorAll('button') ?? []).find(
        (b) => b.textContent?.trim() === '儲存網址',
      ),
    ).click();
    await t.settle();
    expect(t.groupBuys.setDiscordWebhook).toHaveBeenCalledWith(
      'g1',
      'https://discord.com/api/webhooks/1/abc',
    );
    expect(t.groupBuys.getGroupBuy).toHaveBeenCalledTimes(2);
    expect(t.fixture.componentInstance.hasUnsavedChanges()).toBe(false);
  });

  it('sends a test message by its own call and reads the page again', async () => {
    const t = await setup({ gb: groupBuy({ discordEnabled: true, discordWebhookSet: true }) });
    must(
      Array.from(block(t.el)?.querySelectorAll('button') ?? []).find(
        (b) => b.textContent?.trim() === '試發一則',
      ),
    ).click();
    await t.settle();
    expect(t.groupBuys.sendDiscordTest).toHaveBeenCalledWith('g1');
    expect(t.groupBuys.getGroupBuy).toHaveBeenCalledTimes(2);
    expect(t.toast.show).toHaveBeenCalledWith('已發到頻道');
  });

  it('says the state the server reports', async () => {
    const t = await setup({
      gb: groupBuy({ discordEnabled: true, discordWebhookSet: true, discordWebhookFailed: true }),
    });
    expect(block(t.el)?.textContent).toContain('發不出去');
  });

  it('warns when only the signed in see the page', async () => {
    const t = await setup({
      gb: groupBuy({
        discordEnabled: true,
        settings: create(GroupBuySettingsSchema, {
          ...must(groupBuy().settings),
          visibility: ItemVisibility.SIGNED_IN,
        }),
      }),
    });
    expect(block(t.el)?.textContent).toContain('頻道裡的人仍會看到名稱和連結');
  });
});

describe('the 代購 settings', () => {
  const stored = (o: {
    kind?: ProxyFeeKind;
    percent?: string;
    amount?: bigint;
    open?: boolean;
    mode?: PricingMode;
  }) =>
    groupBuy({
      settings: create(GroupBuySettingsSchema, {
        title: '冬季代購',
        sourceCurrency: 'JPY',
        exchangeRate: '0.215',
        rounding: { method: RoundingMethod.CEIL, digit: 0 },
        payment: { cashEnabled: true },
        pickupOptions: [{ type: PickupType.SELF, fee: 0n }],
        pricingMode: o.mode ?? PricingMode.PER_ITEM,
        proxy: {
          proposalsOpen: o.open ?? true,
          pendingLimit: 5,
          feeKind: o.kind ?? ProxyFeeKind.PERCENT,
          feePercent:
            (o.kind ?? ProxyFeeKind.PERCENT) === ProxyFeeKind.PERCENT ? (o.percent ?? '3') : '',
          feeAmount: o.amount ?? 0n,
        },
      }),
    });
  type Page = Awaited<ReturnType<typeof setup>>;
  const control = (t: Page, name: string) =>
    t.el.querySelector<HTMLInputElement>(`[formcontrolname=${name}]`);
  const save = async (t: Page) => {
    t.click('儲存');
    await t.settle();
  };
  const set = async (t: Page, name: string, value: string) => {
    t.type(must(control(t, name)), value);
    await t.settle();
  };
  const rename = async (t: Page) => {
    t.type(t.input('標題'), '改個名字');
    await t.settle();
    await save(t);
  };
  const sent = (t: Awaited<ReturnType<typeof setup>>) =>
    must(t.groupBuys.updateGroupBuy.mock.lastCall?.[1] as GroupBuySettings | undefined).proxy;

  it('sends the stored fee back when something unrelated is saved', async () => {
    const t = await setup({ gb: stored({}) });
    await rename(t);
    expect(sent(t)).toMatchObject({
      proposalsOpen: true,
      pendingLimit: 5,
      feeKind: ProxyFeeKind.PERCENT,
      feePercent: '3',
      feeAmount: 0n,
    });
  });

  it('sends a fixed fee with its amount, and none as none', async () => {
    const t = await setup({ gb: stored({ kind: ProxyFeeKind.FIXED, amount: 100n }) });
    await rename(t);
    expect(sent(t)).toMatchObject({ feeKind: ProxyFeeKind.FIXED, feeAmount: 100n, feePercent: '' });
    TestBed.resetTestingModule();
    const plain = await setup();
    await rename(plain);
    expect(sent(plain)).toMatchObject({ feeKind: ProxyFeeKind.NONE, proposalsOpen: false });
  });

  it('shows the limit and the fee only while open or a fee is set, with the pricing explanation', async () => {
    const off = await setup();
    expect(control(off, 'proxyPendingLimit')).toBeNull();
    must(control(off, 'proxyProposalsOpen')).click();
    await off.settle();
    expect(control(off, 'proxyPendingLimit')).not.toBeNull();
    expect(off.el.textContent).toContain('改代購費不影響已接受的商品');
    TestBed.resetTestingModule();
    const whole = await setup({ gb: stored({ open: false, mode: PricingMode.WHOLE_ORDER }) });
    expect(control(whole, 'proxyPendingLimit')).not.toBeNull();
    expect(whole.el.textContent).toContain('改了會馬上影響所有提出的商品，包括已接受的。');
  });

  it.each([
    ['proxyFeePercent', '0', '請填大於 0、最多 100 的數字，最多 2 位小數'],
    ['proxyFeePercent', '100.01', '請填大於 0、最多 100 的數字，最多 2 位小數'],
    ['proxyFeePercent', '1.234', '請填大於 0、最多 100 的數字，最多 2 位小數'],
    ['proxyPendingLimit', '51', '請填 1 到 50 的整數'],
    ['proxyPendingLimit', '0', '請填 1 到 50 的整數'],
  ])('refuses %s %s', async (name, value, message) => {
    const t = await setup({ gb: stored({}) });
    await set(t, name, value);
    await save(t);
    expect(t.el.textContent).toContain(message);
    expect(t.groupBuys.updateGroupBuy).not.toHaveBeenCalled();
  });

  it('asks before changing the fee of a whole-order group buy with proposed products', async () => {
    const change = async (o: {
      mode?: PricingMode;
      proposed?: number;
      percent?: string;
      answer?: boolean;
    }) => {
      TestBed.resetTestingModule();
      const gb = stored({ mode: o.mode ?? PricingMode.WHOLE_ORDER });
      const t = await setup({ gb, dialogResult: o.answer ?? true });
      t.groupBuys.getGroupBuy.mockResolvedValue({
        groupBuy: gb,
        products: [],
        proposedProducts: Array.from({ length: o.proposed ?? 1 }, () => ({})),
      });
      await set(t, 'proxyFeePercent', o.percent ?? '5');
      await save(t);
      await t.settle();
      return t;
    };
    const asked = await change({});
    expect((asked.opened[0].data as UiConfirmData).body).toBe(
      '已接受的商品，代購費會跟著改，已付清的人可能要補款。不會自動通知他們。',
    );
    expect(sent(asked)).toMatchObject({ feePercent: '5' });
    const cancelled = await change({ answer: false });
    expect(cancelled.groupBuys.updateGroupBuy).not.toHaveBeenCalled();
    for (const quiet of [{ proposed: 0 }, { percent: '3.0' }, { mode: PricingMode.PER_ITEM }]) {
      const t = await change(quiet);
      expect(t.opened).toEqual([]);
      expect(t.groupBuys.updateGroupBuy).toHaveBeenCalled();
    }
  });

  it('takes a fixed fee up to NT$1,000,000,000 and no more', async () => {
    const t = await setup({ gb: stored({ kind: ProxyFeeKind.FIXED, amount: 100n }) });
    await set(t, 'proxyFeeAmount', '1000000001');
    await save(t);
    expect(t.groupBuys.updateGroupBuy).not.toHaveBeenCalled();
    await set(t, 'proxyFeeAmount', '1000000000');
    await save(t);
    expect(sent(t)).toMatchObject({ feeAmount: 1_000_000_000n });
  });

  it('keeps a stored fee’s fields shown with the switch off', async () => {
    const t = await setup({ gb: stored({ open: false }) });
    expect(control(t, 'proxyFeePercent')?.value).toBe('3');
    // Choosing 不另外收 does not take the choice away before it is saved.
    const none = [...t.el.querySelectorAll<HTMLInputElement>('[formcontrolname=proxyFeeKind]')][0];
    none.click();
    await t.settle();
    expect(control(t, 'proxyFeePercent')).toBeNull();
    expect(control(t, 'proxyPendingLimit')).not.toBeNull();
  });
});

describe('settings of a group buy with bundles', () => {
  const box = (opened: number) => [
    { bundle: { bundles: Array.from({ length: opened }, () => ({})) } },
  ];
  const currency = (el: HTMLElement) =>
    must(el.querySelector<HTMLSelectElement>('select[formcontrolname="sourceCurrency"]'));

  it('fixes the currency once a bundle was opened, and says why', async () => {
    const t = await setup({ products: box(1) });
    const select = currency(t.el);
    expect(select.disabled).toBe(true);
    expect(t.el.querySelector(`#${select.getAttribute('aria-describedby')}`)?.textContent).toBe(
      '已經開過套，不能改計價方式與幣別',
    );
    TestBed.resetTestingModule();
    const unopened = await setup({ products: box(0) });
    expect(currency(unopened.el).disabled).toBe(false);
  });

  const notesFor = async (from: LifecycleStatus, segment: string) => {
    const t = await setup({
      gb: groupBuy({ status: from, effectiveStatus: from }),
      products: box(1),
      bundles: [
        { unclaimed: 3, pieces: [] },
        { unclaimed: 2, pieces: [] },
        {
          unclaimed: 0,
          settledAt: {},
          pieces: [{ specId: 'a', shares: [{ fallback: true, quantity: 5 }] }],
        },
        { unclaimed: 0, failedAt: {}, pieces: [] },
      ],
    });
    must(
      Array.from(t.el.querySelectorAll<HTMLButtonElement>('ui-segmented button')).find(
        (b) => b.textContent?.trim() === segment,
      ),
    ).click();
    return (t.opened[0].data as StatusDialogData).notes?.();
  };

  it('says what falls when closing, and what comes back when reopening', async () => {
    expect(await notesFor(LifecycleStatus.OPEN, '已截止')).toEqual([
      '還有 2 套沒認領滿，共 5 個，會歸各自的主人。',
    ]);
    TestBed.resetTestingModule();
    expect(await notesFor(LifecycleStatus.CLOSED, '開放中')).toEqual([
      '已結算、還沒下單的 1 套會重新開放認領，歸主人的 5 個先收回。已經付清的主人會顯示應退；先不要退款，等下次截止結算完再看。',
      '已經確定的分攤不會變。',
    ]);
  });
});

describe('StatusDialogComponent with sentences about bundles', () => {
  const render = async (notes: () => Promise<string[]>) => {
    TestBed.configureTestingModule({
      providers: [
        {
          provide: DIALOG_DATA,
          useValue: { title: 't', body: 'b', action: '確定改', notes, run: vi.fn() },
        },
        {
          provide: UiDialogRef,
          useValue: { submitting: signal(false), dirty: signal(false), titleId: 't' },
        },
      ],
    });
    const fixture = TestBed.createComponent(StatusDialogComponent);
    await fixture.whenStable();
    fixture.detectChanges();
    const el = fixture.nativeElement as HTMLElement;
    const confirm = must(
      Array.from(el.querySelectorAll('button')).find((b) => b.textContent?.trim() === '確定改'),
    );
    return { el, confirm };
  };

  it('shows them, and cannot be confirmed before they were read', async () => {
    const shown = await render(async () => ['會歸各自的主人。']);
    expect(shown.el.querySelector('[data-testid="status-note"]')?.textContent).toBe(
      '會歸各自的主人。',
    );
    expect(shown.confirm.disabled).toBe(false);
    TestBed.resetTestingModule();
    const failed = await render(() => Promise.reject(new Error('down')));
    expect(failed.confirm.disabled).toBe(true);
    expect(failed.el.textContent).toContain('讀不到套組的現況');
  });
});
