import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { create, type MessageInitShape } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { Code, ConnectError } from '@connectrpc/connect';
import { of } from 'rxjs';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { UserRefSchema, type UserRef } from '../../../../core/api/gen/buygo/v1/common_pb';
import { EventSchema, type Event } from '../../../../core/api/gen/buygo/v1/event_pb';
import { GroupBuySchema, type GroupBuy } from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { MeSchema, type Me } from '../../../../core/api/gen/buygo/v1/user_pb';
import { AuthService } from '../../../../core/auth/auth.service';
import { EventService } from '../../../../core/event/event.service';
import { GroupBuyService } from '../../../../core/groupbuy/groupbuy.service';
import { FavoritesService } from '../../../../core/user/favorites.service';
import { UiDialog } from '../../../../shared/ui/dialog/dialog.service';
import { UiToastService } from '../../../../shared/ui/toast/toast.service';
import type { FavoritesDialogData } from './favorites-dialog';
import { inviteRow, ManagersSectionComponent } from './managers-section';
import type { TransferDialogData } from './transfer-dialog';
import type { UiConfirmData } from '../../../../shared/ui/dialog/confirm-dialog';

const AN = create(UserRefSchema, { id: 'u-an', displayName: '小安' });
/** The value, or a failed test when it is missing. */
function must<T>(value: T | null | undefined): T {
  if (value === null || value === undefined) throw new Error('missing');
  return value;
}

const MIA = create(UserRefSchema, { id: 'u-mia', displayName: 'Mia' });
const HUA = create(UserRefSchema, { id: 'u-hua', displayName: '阿華' });

function groupBuy(extra: MessageInitShape<typeof GroupBuySchema> = {}): GroupBuy {
  return create(GroupBuySchema, {
    id: 'g1',
    creator: AN,
    managers: [MIA],
    isCreator: true,
    canManage: true,
    ...extra,
  });
}

function event(extra: MessageInitShape<typeof EventSchema> = {}): Event {
  return create(EventSchema, {
    id: 'e1',
    creator: AN,
    managers: [MIA],
    isCreator: true,
    canManage: true,
    ...extra,
  });
}

async function setup(gb: GroupBuy | Event, meId: string, favorites: UserRef[] = []) {
  const events = {
    createManagerInvite: vi.fn().mockResolvedValue({ token: 'tok456', invite: { id: 'inv-ev' } }),
    revokeManagerInvite: vi.fn().mockResolvedValue(undefined),
    removeManager: vi.fn().mockResolvedValue(undefined),
    addManagersFromFavorites: vi.fn().mockResolvedValue([]),
    transferEvent: vi.fn().mockResolvedValue(gb),
  };
  const groupBuys = {
    createManagerInvite: vi.fn().mockResolvedValue({ token: 'tok123', invite: { id: 'inv-new' } }),
    revokeManagerInvite: vi.fn().mockResolvedValue(undefined),
    removeManager: vi.fn().mockResolvedValue(undefined),
    addManagersFromFavorites: vi.fn().mockResolvedValue([]),
    transferGroupBuy: vi.fn().mockResolvedValue(gb),
  };
  const favoritesApi = {
    add: vi.fn().mockResolvedValue(undefined),
    remove: vi.fn().mockResolvedValue(undefined),
    lookupUser: vi.fn(),
  };
  const user = signal<Me | null>(create(MeSchema, { id: meId, managesAnything: true }));
  const auth = { user, refresh: vi.fn().mockResolvedValue(undefined) };
  const opened: { component: unknown; data: unknown }[] = [];
  const dialog = {
    open: vi.fn((component: unknown, options: { data: unknown }) => {
      opened.push({ component, data: options.data });
      return { closed: of(true) };
    }),
  };
  const toast = { show: vi.fn(), error: vi.fn() };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: GroupBuyService, useValue: groupBuys },
      { provide: EventService, useValue: events },
      { provide: FavoritesService, useValue: favoritesApi },
      { provide: AuthService, useValue: auth },
      { provide: UiDialog, useValue: dialog },
      { provide: UiToastService, useValue: toast },
    ],
  });
  const fixture = TestBed.createComponent(ManagersSectionComponent);
  fixture.componentRef.setInput(gb.$typeName === 'buygo.v1.Event' ? 'event' : 'groupBuy', gb);
  fixture.componentRef.setInput('favorites', favorites);
  const changed = vi.fn();
  const favoritesChanged = vi.fn();
  fixture.componentInstance.changed.subscribe(changed);
  fixture.componentInstance.favoritesChanged.subscribe(favoritesChanged);
  fixture.detectChanges();
  const el = fixture.nativeElement as HTMLElement;
  const button = (text: string) =>
    Array.from(el.querySelectorAll('button')).find(
      (b) => b.textContent?.trim() === text || b.getAttribute('aria-label') === text,
    );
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
    button,
    click,
    settle,
    groupBuys,
    events,
    favoritesApi,
    auth,
    opened,
    toast,
    changed,
    favoritesChanged,
  };
}

describe('ManagersSectionComponent', () => {
  afterEach(() => vi.unstubAllGlobals());

  it('gives the real creator every action and a star per manager', async () => {
    const { el, button } = await setup(groupBuy(), 'u-an', [MIA, HUA]);
    expect(button('從常用管理員加入')).toBeTruthy();
    expect(button('產生邀請連結')).toBeTruthy();
    expect(button('轉移給別人')).toBeTruthy();
    expect(button('移除')).toBeTruthy();
    const star = must(button('把 Mia 記進常用管理員'));
    expect(star.getAttribute('aria-pressed')).toBe('true');
    expect(el.textContent).toContain('小安（你）');
    expect(el.textContent).toContain('點星號');
  });

  it('hides the from-favourites button when the list is empty', async () => {
    const { button } = await setup(groupBuy(), 'u-an', []);
    expect(button('從常用管理員加入')).toBeUndefined();
  });

  it('shows no star to a sysadmin standing in for the creator', async () => {
    const { el, button } = await setup(groupBuy(), 'u-admin', [MIA]);
    expect(button('把 Mia 記進常用管理員')).toBeUndefined();
    expect(button('移除')).toBeTruthy();
    expect(el.textContent).not.toContain('點星號');
  });

  it('lets a manager only leave, then sends them to /manage or home', async () => {
    for (const [still, url] of [
      [true, '/manage'],
      [false, '/'],
    ] as const) {
      TestBed.resetTestingModule();
      const ctx = await setup(groupBuy({ isCreator: false }), 'u-mia');
      const navigate = vi.spyOn(TestBed.inject(Router), 'navigateByUrl').mockResolvedValue(true);
      expect(ctx.button('產生邀請連結')).toBeUndefined();
      expect(ctx.button('轉移給別人')).toBeUndefined();
      expect(ctx.button('移除')).toBeUndefined();
      expect(ctx.el.textContent).toContain('Mia（你）');
      ctx.auth.refresh.mockImplementation(async () => {
        ctx.auth.user.set(create(MeSchema, { id: 'u-mia', managesAnything: still }));
      });
      // Told before the page is left, so a half-edited form does not ask about its changes.
      const steps: string[] = [];
      ctx.fixture.componentInstance.left.subscribe(() => steps.push('left'));
      navigate.mockImplementation(async () => {
        steps.push('navigate');
        return true;
      });
      ctx.click('退出管理');
      const data = ctx.opened[0].data as UiConfirmData;
      await data.run();
      await ctx.settle();
      expect(ctx.groupBuys.removeManager).toHaveBeenCalledWith('g1', 'u-mia');
      expect(ctx.auth.refresh).toHaveBeenCalled();
      expect(navigate).toHaveBeenCalledWith(url);
      expect(steps).toEqual(['left', 'navigate']);
    }
  });

  it('shows a new invite link once, with the reminder, and copies it', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    vi.stubGlobal('navigator', { clipboard: { writeText } });
    const future = timestampFromDate(new Date(Date.now() + 7 * 24 * 3600e3));
    const ctx = await setup(groupBuy(), 'u-an');
    ctx.click('產生邀請連結');
    await ctx.settle();
    expect(ctx.changed).toHaveBeenCalled();
    // The page reads the group buy again, which now lists the invite.
    ctx.fixture.componentRef.setInput(
      'groupBuy',
      groupBuy({ invites: [{ id: 'inv-new', expiresAt: future }] }),
    );
    ctx.fixture.detectChanges();
    const url = `${location.origin}/invite/tok123`;
    expect(ctx.el.querySelector('[data-testid="invite-url"]')?.textContent).toBe(url);
    expect(ctx.el.textContent).toContain('一個連結只能給一個人用');
    ctx.click('複製');
    await ctx.settle();
    expect(writeText).toHaveBeenCalledWith(url);
    expect(ctx.toast.show).toHaveBeenCalledWith('已複製');

    // A browser that refuses is told about like every other copy button (the link stays on the page).
    writeText.mockRejectedValueOnce(new Error('denied'));
    ctx.click('複製');
    await ctx.settle();
    expect(ctx.toast.error).toHaveBeenCalledWith('無法複製，請手動選取');
    expect(ctx.el.querySelector('[role=alert]')).toBeNull();
    expect(ctx.el.querySelector('[data-testid="invite-url"]')?.textContent).toBe(url);
  });

  it('lists who used an invite and revokes an unused one', async () => {
    const now = new Date();
    const used = { id: 'inv-used', usedAt: timestampFromDate(now), usedBy: HUA };
    const open = { id: 'inv-open', expiresAt: timestampFromDate(new Date(now.getTime() + 864e5)) };
    const ctx = await setup(groupBuy({ invites: [open, used] }), 'u-an');
    const rows = ctx.el.querySelectorAll('[data-testid="invite-row"]');
    expect(rows[0].textContent).toContain('尚未被使用');
    expect(rows[1].textContent).toContain('阿華');
    expect(rows[1].textContent).toContain('用過了');
    expect(rows[1].querySelector('button')).toBeNull();
    ctx.click('撤銷');
    await ctx.settle();
    expect(ctx.groupBuys.revokeManagerInvite).toHaveBeenCalledWith('inv-open');
    expect(ctx.changed).toHaveBeenCalled();
  });

  describe('two unused invites', () => {
    const later = timestampFromDate(new Date(Date.now() + 864e5));
    const one = { id: 'inv-1', expiresAt: later };
    const two = { id: 'inv-2', expiresAt: later };
    const rows = (el: HTMLElement) => el.querySelectorAll('[data-testid="invite-row"]');
    /** Whatever button sits in the first row: what a second click at the same spot hits. */
    const firstButton = (el: HTMLElement) => rows(el)[0]?.querySelector('button');

    it('revokes one when the first row is clicked again after the list is read again', async () => {
      const ctx = await setup(groupBuy({ invites: [one, two] }), 'u-an');
      firstButton(ctx.el)?.click();
      await ctx.settle();
      // The page reads the group buy again: the revoked link is no longer listed.
      ctx.fixture.componentRef.setInput('groupBuy', groupBuy({ invites: [two] }));
      await ctx.settle();
      firstButton(ctx.el)?.click();
      await ctx.settle();
      expect(ctx.groupBuys.revokeManagerInvite).toHaveBeenCalledExactlyOnceWith('inv-1');
      expect(rows(ctx.el)[0].textContent).toContain('已撤銷');
      expect(rows(ctx.el)[0].querySelector('button')).toBeNull();
      expect(rows(ctx.el)[1].querySelector('button')?.disabled).toBe(false);
    });

    it('turns every 撤銷 off while one is sent, and back on after a failure', async () => {
      const ctx = await setup(groupBuy({ invites: [one, two] }), 'u-an');
      let fail: (err: unknown) => void = () => undefined;
      ctx.groupBuys.revokeManagerInvite.mockReturnValue(
        new Promise((_, reject) => (fail = reject)),
      );
      firstButton(ctx.el)?.click();
      await ctx.fixture.whenStable();
      ctx.fixture.detectChanges();
      const buttons = () => [
        ...ctx.el.querySelectorAll<HTMLButtonElement>('[data-testid="invite-row"] button'),
      ];
      expect(buttons().length).toBe(2);
      expect(buttons().every((b) => b.disabled)).toBe(true);
      fail(new ConnectError('down', Code.Unavailable));
      await ctx.settle();
      expect(buttons().every((b) => !b.disabled)).toBe(true);
      expect(rows(ctx.el)[0].textContent).toContain('尚未被使用');
    });
  });

  it('stars and unstars a manager', async () => {
    const ctx = await setup(groupBuy(), 'u-an', []);
    ctx.click('把 Mia 記進常用管理員');
    await ctx.settle();
    expect(ctx.favoritesApi.add).toHaveBeenCalledWith('u-mia');
    expect(ctx.favoritesChanged).toHaveBeenCalled();
    ctx.fixture.componentRef.setInput('favorites', [MIA]);
    ctx.fixture.detectChanges();
    ctx.click('把 Mia 記進常用管理員');
    await ctx.settle();
    expect(ctx.favoritesApi.remove).toHaveBeenCalledWith('u-mia');
  });

  it('shows the server reason when starring is refused', async () => {
    const ctx = await setup(groupBuy(), 'u-an', []);
    ctx.favoritesApi.add.mockRejectedValue(
      new ConnectError('常用管理員最多 50 人', Code.FailedPrecondition),
    );
    ctx.click('把 Mia 記進常用管理員');
    await ctx.settle();
    expect(ctx.el.querySelector('[role="alert"]')?.textContent).toContain('常用管理員最多 50 人');
  });

  it('opens the favourites dialog with the people already in locked', async () => {
    const ctx = await setup(groupBuy(), 'u-an', [MIA, HUA]);
    ctx.click('從常用管理員加入');
    const data = ctx.opened[0].data as FavoritesDialogData;
    expect([...data.alreadyIn].sort()).toEqual(['u-an', 'u-mia']);
    await data.add(['u-hua']);
    expect(ctx.groupBuys.addManagersFromFavorites).toHaveBeenCalledWith('g1', ['u-hua']);
    await data.removeFavorite('u-hua');
    expect(ctx.favoritesApi.remove).toHaveBeenCalledWith('u-hua');
    expect(ctx.favoritesChanged).toHaveBeenCalled();
    expect(ctx.changed).toHaveBeenCalled();
  });

  it('looks up the new creator before a transfer', async () => {
    const ctx = await setup(groupBuy(), 'u-an');
    ctx.click('轉移給別人');
    const data = ctx.opened[0].data as TransferDialogData;
    ctx.favoritesApi.lookupUser.mockRejectedValueOnce(new ConnectError('', Code.NotFound));
    await expect(data.lookup('nobody')).rejects.toThrow('找不到這位使用者');
    ctx.favoritesApi.lookupUser.mockResolvedValueOnce(HUA);
    expect((await data.lookup('u-hua')).displayName).toBe('阿華');
    await data.run('u-hua');
    expect(ctx.groupBuys.transferGroupBuy).toHaveBeenCalledWith('g1', 'u-hua');
    expect(ctx.toast.show).toHaveBeenCalledWith('已轉移');
  });

  it("changes an event's managers through the event RPCs, in its own words", async () => {
    const ctx = await setup(event(), 'u-an', [MIA, HUA]);
    ctx.click('產生邀請連結');
    await ctx.settle();
    expect(ctx.events.createManagerInvite).toHaveBeenCalledWith('e1');
    expect(ctx.groupBuys.createManagerInvite).not.toHaveBeenCalled();
    ctx.fixture.componentRef.setInput('event', event({ invites: [{ id: 'inv-ev' }] }));
    ctx.fixture.detectChanges();
    expect(ctx.el.querySelector('[data-testid="invite-url"]')?.textContent).toBe(
      `${location.origin}/invite/tok456`,
    );
    ctx.click('撤銷');
    await ctx.settle();
    expect(ctx.events.revokeManagerInvite).toHaveBeenCalledWith('inv-ev');

    ctx.click('移除');
    const remove = ctx.opened[0].data as UiConfirmData;
    expect(remove.body).toContain('這個活動的管理頁');
    await remove.run();
    expect(ctx.events.removeManager).toHaveBeenCalledWith('e1', 'u-mia');

    ctx.click('從常用管理員加入');
    const favs = ctx.opened[1].data as FavoritesDialogData;
    expect(favs.noun).toBe('這個活動');
    await favs.add(['u-hua']);
    expect(ctx.events.addManagersFromFavorites).toHaveBeenCalledWith('e1', ['u-hua']);

    ctx.click('轉移給別人');
    await (ctx.opened[2].data as TransferDialogData).run('u-hua');
    expect(ctx.events.transferEvent).toHaveBeenCalledWith('e1', 'u-hua');
  });

  it('tells an event manager they can leave this event', async () => {
    const ctx = await setup(event({ isCreator: false }), 'u-mia');
    expect(ctx.el.textContent).toContain('退出後就看不到這個活動的管理頁');
  });

  it('writes an invite row with its expiry or who used it', () => {
    const now = new Date('2026-11-15T00:00:00Z');
    expect(
      inviteRow(
        { id: 'a', expiresAt: timestampFromDate(new Date('2026-11-22T03:00:00Z')) } as never,
        now,
      ).text,
    ).toBe('邀請連結 · 11/22 到期 · 尚未被使用');
    expect(
      inviteRow(
        {
          id: 'b',
          usedAt: timestampFromDate(new Date('2026-11-16T03:00:00Z')),
          usedBy: MIA,
        } as never,
        now,
      ),
    ).toEqual({ id: 'b', text: '邀請連結 · Mia 在 11/16 用過了', usable: false });
  });
});
