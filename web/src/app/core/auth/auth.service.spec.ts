import { TestBed } from '@angular/core/testing';
import { Component } from '@angular/core';
import { provideRouter, Router, type Routes } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { Code, ConnectError, createRouterTransport } from '@connectrpc/connect';
import { afterEach, beforeEach, describe, expect, it, vi, type Mock } from 'vitest';
import { MeSchema, UserRole, UserService, type Me } from '../api/gen/buygo/v1/user_pb';
import { defaultTimeZone } from '../../shared/utils/local-time';
import { UiToastService } from '../../shared/ui/toast/toast.service';
import { TransportToken } from '../providers/transport.token';
import { CART_STASH_KEY, GroupBuyCart } from '../groupbuy/cart';
import { OrderDraft } from '../groupbuy/order-draft';
import { ProductSchema, ProductSpecSchema } from '../api/gen/buygo/v1/groupbuy_pb';
import { discardUnsavedChanges, warnBeforeUnload } from '../../shared/utils/unsaved-changes';
import { AuthService, RESTART_NOTICE_KEY, TAB_RELOAD } from './auth.service';
import { adminGuard, managesAnythingGuard, RECHECK_ON_ROLE_CHANGE } from './role.guard';

@Component({ template: '' })
class Blank {}

const me = (role = UserRole.USER): Me => create(MeSchema, { id: 'u1', displayName: '小明', role });

describe('AuthService', () => {
  let getMe: Mock<(req: unknown) => unknown>;
  let fetchMock: Mock<typeof fetch>;
  let toast: { show: ReturnType<typeof vi.fn>; error: ReturnType<typeof vi.fn> };

  let reload: Mock<() => void>;

  function setup(routes: Routes = []): { auth: AuthService; router: Router } {
    const transport = createRouterTransport((router) => {
      router.service(UserService, { getMe: (req) => getMe(req) as never });
    });
    TestBed.configureTestingModule({
      providers: [
        provideRouter(routes),
        { provide: TransportToken, useValue: transport },
        { provide: UiToastService, useValue: toast },
        { provide: TAB_RELOAD, useValue: reload },
      ],
    });
    return { auth: TestBed.inject(AuthService), router: TestBed.inject(Router) };
  }

  beforeEach(() => {
    getMe = vi.fn();
    fetchMock = vi.fn();
    vi.stubGlobal('fetch', fetchMock);
    toast = { show: vi.fn(), error: vi.fn() };
    reload = vi.fn();
    sessionStorage.clear();
  });

  afterEach(() => {
    vi.unstubAllGlobals();
    // A restart switches the unsaved-changes question off for the page; the reload
    // that follows resets it, but the tests share one module.
    discardUnsavedChanges(false);
  });

  it('is loading, and not signed in, until GetMe answers', () => {
    getMe.mockReturnValue(new Promise(() => undefined));
    const { auth } = setup();
    void auth.init();
    expect(auth.isLoading()).toBe(true);
    expect(auth.isAuthenticated()).toBe(false);
  });

  it('takes the user from GetMe at startup', async () => {
    getMe.mockResolvedValue({ me: me(UserRole.ORGANIZER) });
    const { auth } = setup();
    await auth.init();
    expect(auth.isLoading()).toBe(false);
    expect(auth.user()?.id).toBe('u1');
    expect(auth.isAuthenticated()).toBe(true);
  });

  it('takes the default time zone from GetMe, guests too', async () => {
    expect(defaultTimeZone()).toBe('Asia/Taipei');
    getMe.mockResolvedValue({ defaultTimeZone: 'Asia/Tokyo' });
    const { auth } = setup();
    await auth.init();
    expect(auth.user()).toBeNull();
    expect(defaultTimeZone()).toBe('Asia/Tokyo');
  });

  it('takes the contact address from GetMe, guests too, and keeps it on logout', async () => {
    getMe.mockResolvedValue({ contactUrl: 'https://forms.example/a' });
    const { auth } = setup();
    expect(auth.contactUrl()).toBe('');
    await auth.init();
    expect(auth.contactUrl()).toBe('https://forms.example/a');
    auth.clear();
    expect(auth.contactUrl()).toBe('https://forms.example/a');
  });

  it('keeps the default time zone when GetMe sends none or a name the browser rejects', async () => {
    getMe.mockResolvedValue({ me: me(), defaultTimeZone: 'Mars/Base' });
    const { auth } = setup();
    await auth.init();
    expect(defaultTimeZone()).toBe('Asia/Taipei');
  });

  it('is a guest when GetMe has no user', async () => {
    getMe.mockResolvedValue({});
    const { auth } = setup();
    await auth.init();
    expect(auth.isLoading()).toBe(false);
    expect(auth.user()).toBeNull();
  });

  it('is a guest, and says the server is unreachable, when GetMe cannot get through', async () => {
    getMe.mockRejectedValue(new ConnectError('down', Code.Unavailable));
    const { auth } = setup();
    await auth.init();
    expect(auth.isLoading()).toBe(false);
    expect(auth.user()).toBeNull();
    expect(toast.error).toHaveBeenCalledWith('連不上伺服器，請稍後再試');
  });

  it('is a guest without a toast when GetMe is refused for another reason', async () => {
    getMe.mockRejectedValue(new ConnectError('account suspended', Code.PermissionDenied));
    const { auth } = setup();
    await auth.init();
    expect(auth.user()).toBeNull();
    expect(toast.error).not.toHaveBeenCalled();
  });

  it('calls GetMe once however often init and whenReady are called', async () => {
    getMe.mockResolvedValue({ me: me() });
    const { auth } = setup();
    await Promise.all([auth.init(), auth.whenReady(), auth.init()]);
    expect(getMe).toHaveBeenCalledTimes(1);
  });

  it('whenReady starts the check if nobody did', async () => {
    getMe.mockResolvedValue({ me: me() });
    const { auth } = setup();
    await auth.whenReady();
    expect(auth.isAuthenticated()).toBe(true);
  });

  it('refresh asks GetMe again (a changed role shows up)', async () => {
    getMe.mockResolvedValueOnce({ me: me(UserRole.ORGANIZER) });
    const { auth } = setup();
    await auth.init();
    getMe.mockResolvedValueOnce({ me: me(UserRole.USER) });
    await auth.refresh();
    expect(auth.user()?.role).toBe(UserRole.USER);
  });

  it('clear forgets the user', async () => {
    getMe.mockResolvedValue({ me: me() });
    const { auth } = setup();
    await auth.init();
    auth.clear();
    expect(auth.user()).toBeNull();
    expect(auth.isLoading()).toBe(false);
  });

  describe('logout', () => {
    it('posts /auth/logout with the cookie, forgets the user, goes home and says 已登出', async () => {
      getMe.mockResolvedValue({ me: me() });
      const { auth, router } = setup();
      await auth.init();
      const navigate = vi.spyOn(router, 'navigateByUrl').mockResolvedValue(true);
      fetchMock.mockResolvedValue(new Response(null, { status: 204 }));

      const cart = TestBed.inject(GroupBuyCart);
      cart.sendOpening({ id: 'x', productId: 'box', pieces: [] });
      await auth.logout();

      expect(fetchMock).toHaveBeenCalledWith('/auth/logout', {
        method: 'POST',
        credentials: 'include',
      });
      expect(auth.user()).toBeNull();
      expect(navigate).toHaveBeenCalledWith('/');
      expect(toast.show).toHaveBeenCalledWith('已登出');
      expect(cart.sentOpening('box')).toBeUndefined();
    });

    it('keeps the user and shows an error when the server refuses', async () => {
      getMe.mockResolvedValue({ me: me() });
      const { auth, router } = setup();
      await auth.init();
      const navigate = vi.spyOn(router, 'navigateByUrl').mockResolvedValue(true);
      fetchMock.mockResolvedValue(new Response(null, { status: 403 }));

      await auth.logout();

      expect(auth.user()?.id).toBe('u1');
      expect(navigate).not.toHaveBeenCalled();
      expect(toast.error).toHaveBeenCalledWith('登出失敗，請再試一次');
    });

    it('keeps the user and shows an error when the network fails', async () => {
      getMe.mockResolvedValue({ me: me() });
      const { auth } = setup();
      await auth.init();
      fetchMock.mockRejectedValue(new TypeError('offline'));

      await auth.logout();

      expect(auth.user()?.id).toBe('u1');
      expect(toast.error).toHaveBeenCalledWith('登出失敗，請再試一次');
    });
  });

  it('leaveDeleted forgets the user and goes home even when dropping the cookie fails', async () => {
    getMe.mockResolvedValue({ me: me() });
    const { auth, router } = setup();
    await auth.init();
    const navigate = vi.spyOn(router, 'navigateByUrl').mockResolvedValue(true);
    fetchMock.mockRejectedValue(new TypeError('offline'));

    await auth.leaveDeleted();

    expect(fetchMock).toHaveBeenCalledWith('/auth/logout', {
      method: 'POST',
      credentials: 'include',
    });
    expect(auth.user()).toBeNull();
    expect(navigate).toHaveBeenCalledWith('/');
    expect(toast.show).toHaveBeenCalledWith('已刪除你的資料');
    expect(toast.error).not.toHaveBeenCalled();
  });

  describe('handleUnauthenticated', () => {
    it('an expired login: forgets the user, goes to /login with the way back, says so once', async () => {
      getMe.mockResolvedValue({ me: me() });
      const { auth, router } = setup();
      await auth.init();
      vi.spyOn(router, 'url', 'get').mockReturnValue('/user/orders');
      const navigate = vi.spyOn(router, 'navigateByUrl').mockResolvedValue(true);

      auth.handleUnauthenticated();
      auth.handleUnauthenticated();

      expect(auth.user()).toBeNull();
      expect(navigate).toHaveBeenCalledTimes(1);
      expect(router.serializeUrl(navigate.mock.calls[0][0] as never)).toBe(
        '/login?redirect=%2Fuser%2Forders',
      );
      expect(toast.error).toHaveBeenCalledTimes(1);
      expect(toast.error).toHaveBeenCalledWith('登入已過期，請重新登入');
    });

    it('a guest: goes to /login with the way back, no toast', async () => {
      getMe.mockResolvedValue({});
      const { auth, router } = setup();
      await auth.init();
      vi.spyOn(router, 'url', 'get').mockReturnValue('/groupbuy/1');
      const navigate = vi.spyOn(router, 'navigateByUrl').mockResolvedValue(true);

      auth.handleUnauthenticated();

      expect(router.serializeUrl(navigate.mock.calls[0][0] as never)).toBe(
        '/login?redirect=%2Fgroupbuy%2F1',
      );
      expect(toast.error).not.toHaveBeenCalled();
    });

    it('on /login it only forgets the user', async () => {
      getMe.mockResolvedValue({ me: me() });
      const { auth, router } = setup();
      await auth.init();
      vi.spyOn(router, 'url', 'get').mockReturnValue('/login?redirect=%2Fx');
      const navigate = vi.spyOn(router, 'navigateByUrl').mockResolvedValue(true);

      auth.handleUnauthenticated();

      expect(auth.user()).toBeNull();
      expect(navigate).not.toHaveBeenCalled();
    });

    it('can redirect again after the first redirect finished', async () => {
      getMe.mockResolvedValue({ me: me() });
      const { auth, router } = setup();
      await auth.init();
      vi.spyOn(router, 'url', 'get').mockReturnValue('/user');
      const navigate = vi.spyOn(router, 'navigateByUrl').mockResolvedValue(true);

      auth.handleUnauthenticated();
      await Promise.resolve();
      await Promise.resolve();
      auth.handleUnauthenticated();

      expect(navigate).toHaveBeenCalledTimes(2);
    });
  });

  describe('handleSuspended', () => {
    it('forgets the user and goes to /login?error=suspended once, with no toast', async () => {
      getMe.mockResolvedValue({ me: me() });
      const { auth, router } = setup();
      await auth.init();
      vi.spyOn(router, 'url', 'get').mockReturnValue('/user');
      const navigate = vi.spyOn(router, 'navigateByUrl').mockResolvedValue(true);

      auth.handleSuspended();
      auth.handleSuspended();

      expect(auth.user()).toBeNull();
      expect(navigate).toHaveBeenCalledTimes(1);
      expect(router.serializeUrl(navigate.mock.calls[0][0] as never)).toBe(
        '/login?error=suspended',
      );
      expect(toast.error).not.toHaveBeenCalled();
      expect(toast.show).not.toHaveBeenCalled();
    });

    it('a suspended user at startup ends up a guest', async () => {
      getMe.mockRejectedValue(new ConnectError('account suspended', Code.PermissionDenied));
      const { auth } = setup();
      await auth.init();
      expect(auth.user()).toBeNull();
      expect(auth.isLoading()).toBe(false);
    });
  });

  it('keeps nothing in browser storage', async () => {
    const spy = vi.spyOn(Storage.prototype, 'setItem');
    getMe.mockResolvedValue({ me: me() });
    const { auth } = setup();
    await auth.init();
    expect(spy).not.toHaveBeenCalled();
    spy.mockRestore();
  });

  describe('when the role changes under a signed-in user (AU-07)', () => {
    const routes: Routes = [
      { path: '', component: Blank },
      {
        path: 'manage',
        component: Blank,
        canActivate: [managesAnythingGuard],
        ...RECHECK_ON_ROLE_CHANGE,
      },
      {
        path: 'admin/users',
        component: Blank,
        canActivate: [adminGuard],
        ...RECHECK_ON_ROLE_CHANGE,
      },
    ];
    const meWith = (role: UserRole, managesAnything: boolean): Me =>
      create(MeSchema, { id: 'u1', displayName: '小明', role, managesAnything });

    it('sends the user home from a page they may no longer see', async () => {
      getMe.mockResolvedValueOnce({ me: meWith(UserRole.USER, true) });
      const { auth, router } = setup(routes);
      await auth.init();
      await router.navigateByUrl('/manage');
      expect(router.url).toBe('/manage');

      getMe.mockResolvedValueOnce({ me: meWith(UserRole.USER, false) });
      await auth.refresh();
      expect(auth.user()?.managesAnything).toBe(false);
      expect(router.url).toBe('/');
    });

    it('sends a demoted sysadmin away from /admin/users', async () => {
      getMe.mockResolvedValueOnce({ me: meWith(UserRole.SYSADMIN, true) });
      const { auth, router } = setup(routes);
      await auth.init();
      await router.navigateByUrl('/admin/users');
      expect(router.url).toBe('/admin/users');

      getMe.mockResolvedValueOnce({ me: meWith(UserRole.ORGANIZER, true) });
      await auth.refresh();
      expect(router.url).toBe('/');
    });

    it('leaves the user where they are when they may still be there', async () => {
      getMe.mockResolvedValueOnce({ me: meWith(UserRole.SYSADMIN, true) });
      const { auth, router } = setup(routes);
      await auth.init();
      await router.navigateByUrl('/admin/users');

      getMe.mockResolvedValueOnce({ me: meWith(UserRole.SYSADMIN, true) });
      await auth.refresh();
      expect(router.url).toBe('/admin/users');
    });
  });

  it('an expired login keeps the selection for the same user only', async () => {
    getMe.mockResolvedValue({ me: me() });
    const { auth, router } = setup();
    await auth.init();
    vi.spyOn(router, 'url', 'get').mockReturnValue('/g/gb');
    vi.spyOn(router, 'navigateByUrl').mockResolvedValue(true);
    const cart = TestBed.inject(GroupBuyCart);
    cart.start('gb', [], undefined);

    auth.handleUnauthenticated();

    expect(JSON.parse(sessionStorage.getItem(CART_STASH_KEY) ?? '{}').userId).toBe('u1');
  });

  describe('when the tab comes back and someone else may be signed in (frontend.md 登入狀態)', () => {
    let visibility: DocumentVisibilityState;

    const leave = () => {
      visibility = 'hidden';
      document.dispatchEvent(new Event('visibilitychange'));
      window.dispatchEvent(new Event('blur'));
    };
    const comeBack = async () => {
      visibility = 'visible';
      document.dispatchEvent(new Event('visibilitychange'));
      window.dispatchEvent(new Event('focus'));
      await settle();
    };
    const settle = async () => {
      for (let i = 0; i < 10; i++) await new Promise((r) => setTimeout(r));
    };
    const meAs = (id: string): Me => create(MeSchema, { id, displayName: id });

    /** A tab with a selection, a filled draft and a kept selection, as `id`. */
    async function tabOf(id: string | null) {
      getMe.mockResolvedValueOnce(id ? { me: meAs(id) } : {});
      const t = setup();
      await t.auth.init();
      const cart = TestBed.inject(GroupBuyCart);
      const draft = TestBed.inject(OrderDraft);
      const product = create(ProductSchema, {
        id: 'p',
        specs: [create(ProductSpecSchema, { id: 's', priceFinal: 10n })],
      });
      cart.start('gb', [product], undefined);
      cart.set('s', 2);
      cart.stash(id ?? '');
      draft.use('gb');
      draft.setDetails(
        {
          type: 0,
          storeBrand: '',
          storeName: '',
          recipientName: '王小明',
          recipientPhone: '0912345678',
          address: '台北市',
        },
        { platform: 0, handle: 'line-id', note: '' },
      );
      return { ...t, cart, draft };
    }

    beforeEach(() => {
      visibility = 'visible';
      vi.spyOn(document, 'visibilityState', 'get').mockImplementation(() => visibility);
    });

    afterEach(() => {
      vi.restoreAllMocks();
    });

    it('another user: drops the cart, the draft and the kept selection, and starts the tab again', async () => {
      const { cart, draft } = await tabOf('u1');
      cart.sendOpening({ id: 'x', productId: 'box', pieces: [] });
      leave();
      getMe.mockResolvedValueOnce({ me: meAs('u2') });
      await comeBack();

      expect(cart.count()).toBe(0);
      expect(cart.sentOpening('box')).toBeUndefined();
      expect(cart.groupBuyId()).toBe('');
      expect(draft.pickup().recipientName).toBe('');
      expect(draft.groupBuyId()).toBe('');
      expect(sessionStorage.getItem(CART_STASH_KEY)).toBeNull();
      expect(reload).toHaveBeenCalledTimes(1);
      // A form left half-filled by the earlier user does not hold the reload up.
      const e = new Event('beforeunload', { cancelable: true }) as BeforeUnloadEvent;
      warnBeforeUnload({ hasUnsavedChanges: () => true }, e);
      expect(e.defaultPrevented).toBe(false);
    });

    it('says why once the tab has started again', async () => {
      await tabOf('u1');
      leave();
      getMe.mockResolvedValueOnce({ me: meAs('u2') });
      await comeBack();
      expect(sessionStorage.getItem(RESTART_NOTICE_KEY)).not.toBeNull();

      // The reloaded tab: a new app starts.
      TestBed.resetTestingModule();
      getMe.mockResolvedValueOnce({ me: meAs('u2') });
      const { auth } = setup();
      await auth.init();
      expect(toast.show).toHaveBeenCalledWith('這個瀏覽器換了另一位使用者登入，頁面已重新整理');
      expect(sessionStorage.getItem(RESTART_NOTICE_KEY)).toBeNull();
    });

    it('the same user: keeps everything, reloads nothing, says nothing', async () => {
      const { auth, cart, draft } = await tabOf('u1');
      leave();
      getMe.mockResolvedValueOnce({ me: meAs('u1') });
      await comeBack();

      expect(getMe).toHaveBeenCalledTimes(2);
      expect(cart.quantity('s')).toBe(2);
      expect(draft.pickup().recipientName).toBe('王小明');
      expect(sessionStorage.getItem(CART_STASH_KEY)).not.toBeNull();
      expect(reload).not.toHaveBeenCalled();
      expect(toast.show).not.toHaveBeenCalled();
      expect(auth.user()?.id).toBe('u1');
    });

    it('signed out elsewhere: drops everything and starts again as a guest', async () => {
      const { cart, draft } = await tabOf('u1');
      cart.sendOpening({ id: 'x', productId: 'box', pieces: [] });
      leave();
      getMe.mockResolvedValueOnce({});
      await comeBack();

      expect(cart.count()).toBe(0);
      expect(cart.sentOpening('box')).toBeUndefined();
      expect(draft.pickup().recipientName).toBe('');
      expect(reload).toHaveBeenCalledTimes(1);

      TestBed.resetTestingModule();
      getMe.mockResolvedValueOnce({});
      const { auth } = setup();
      await auth.init();
      expect(toast.show).toHaveBeenCalledWith('這個瀏覽器已登出，頁面已重新整理');
    });

    it('a guest tab where someone has since signed in starts again', async () => {
      const { cart } = await tabOf(null);
      leave();
      getMe.mockResolvedValueOnce({ me: meAs('u2') });
      await comeBack();

      expect(cart.count()).toBe(0);
      expect(reload).toHaveBeenCalledTimes(1);
    });

    it('asks GetMe once per return, never while hidden, not without leaving first', async () => {
      await tabOf('u1');
      getMe.mockResolvedValue({ me: meAs('u1') });

      // Focus and visibility events without having left: nothing to check.
      await comeBack();
      expect(getMe).toHaveBeenCalledTimes(1);

      // Hidden: nothing, however many events.
      leave();
      document.dispatchEvent(new Event('visibilitychange'));
      window.dispatchEvent(new Event('focus'));
      await settle();
      expect(getMe).toHaveBeenCalledTimes(1);

      // Back (visibilitychange, focus and pageshow all fire): one GetMe.
      visibility = 'visible';
      document.dispatchEvent(new Event('visibilitychange'));
      window.dispatchEvent(new Event('focus'));
      window.dispatchEvent(new PageTransitionEvent('pageshow', { persisted: true }));
      await settle();
      expect(getMe).toHaveBeenCalledTimes(2);

      // Another window used beside it (blur, then focus, still visible): one more.
      window.dispatchEvent(new Event('blur'));
      window.dispatchEvent(new Event('focus'));
      await settle();
      expect(getMe).toHaveBeenCalledTimes(3);
      expect(reload).not.toHaveBeenCalled();
    });

    it('keeps everything when the check cannot reach the server', async () => {
      const { auth, cart } = await tabOf('u1');
      leave();
      getMe.mockRejectedValueOnce(new ConnectError('down', Code.Unavailable));
      await comeBack();

      expect(auth.user()?.id).toBe('u1');
      expect(cart.quantity('s')).toBe(2);
      expect(reload).not.toHaveBeenCalled();
    });

    it('holds a write until the check on return answers, then lets it go for the same user', async () => {
      const { auth } = await tabOf('u1');
      leave();
      let answer: (v: unknown) => void = () => undefined;
      getMe.mockReturnValueOnce(new Promise((r) => (answer = r)));
      visibility = 'visible';
      document.dispatchEvent(new Event('visibilitychange'));

      let sent = false;
      const write = auth.beforeWrite().then(() => (sent = true));
      await settle();
      expect(sent).toBe(false);

      answer({ me: meAs('u1') });
      await write;
      expect(sent).toBe(true);
    });

    it("refuses a write while the session is someone else's, even before the check answers", async () => {
      const { auth } = await tabOf('u1');
      leave();
      let answer: (v: unknown) => void = () => undefined;
      getMe.mockReturnValueOnce(new Promise((r) => (answer = r)));
      visibility = 'visible';
      document.dispatchEvent(new Event('visibilitychange'));

      const write = auth.beforeWrite();
      answer({ me: meAs('u2') });
      await expect(write).rejects.toMatchObject({ code: Code.Aborted });
      // And every later write too, until the tab has started again.
      await expect(auth.beforeWrite()).rejects.toMatchObject({ code: Code.Aborted });
    });

    it('a refusal that shows another user signed in starts the tab again too', async () => {
      const { auth } = await tabOf('u1');
      getMe.mockResolvedValueOnce({ me: meAs('u2') });
      await auth.refresh();
      expect(reload).toHaveBeenCalledTimes(1);
      await expect(auth.beforeWrite()).rejects.toMatchObject({ code: Code.Aborted });
    });
  });
});
