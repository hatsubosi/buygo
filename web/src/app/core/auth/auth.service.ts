import {
  DOCUMENT,
  DestroyRef,
  InjectionToken,
  Injectable,
  computed,
  inject,
  signal,
} from '@angular/core';
import { Router } from '@angular/router';
import { Code, ConnectError, createClient } from '@connectrpc/connect';
import { type GetMeResponse, type Me, UserService } from '../api/gen/buygo/v1/user_pb';
import { UiToastService } from '../../shared/ui/toast/toast.service';
import { TransportToken } from '../providers/transport.token';
import { setDefaultTimeZone } from '../../shared/utils/local-time';
import { GroupBuyCart } from '../groupbuy/cart';
import { OrderDraft } from '../groupbuy/order-draft';
import { discardUnsavedChanges } from '../../shared/utils/unsaved-changes';

/** POST here ends the session (A-13); not an RPC. */
export const LOGOUT_URL = '/auth/logout';

/**
 * The sessionStorage key that tells a tab started again for another user
 * why (frontend.md「登入狀態」): `other` or `out`. Holds nothing else.
 */
export const RESTART_NOTICE_KEY = 'buygo.restarted';

const RESTART_NOTICES: Record<string, string> = {
  other: '這個瀏覽器換了另一位使用者登入，頁面已重新整理',
  out: '這個瀏覽器已登出，頁面已重新整理',
};

/** Loads the page again from the server; replaced in tests. */
export const TAB_RELOAD = new InjectionToken<() => void>('TAB_RELOAD', {
  providedIn: 'root',
  factory: () => {
    const location = inject(DOCUMENT).location;
    return () => location.reload();
  },
});

/**
 * Who is signed in (frontend.md「登入狀態」). The session lives in an
 * HttpOnly cookie the browser sends by itself; nothing about it is stored
 * here beyond the in-memory user. At startup `init` asks GetMe; route
 * guards wait for that answer through `whenReady`.
 *
 * The cookie is shared by every tab, so someone may sign out or in as
 * another user in another tab. Each time this tab comes back into view or
 * focus it asks GetMe once; if the user is not the one the tab shows, the tab
 * forgets the earlier user's things and starts again. Writes wait for that
 * answer and are refused once the users differ (`beforeWrite`).
 */
@Injectable({ providedIn: 'root' })
export class AuthService {
  private readonly router = inject(Router);
  private readonly toast = inject(UiToastService);
  private readonly cart = inject(GroupBuyCart);
  private readonly draft = inject(OrderDraft);
  private readonly client = createClient(UserService, inject(TransportToken));
  private readonly document = inject(DOCUMENT);
  private readonly reloadTab = inject(TAB_RELOAD);

  private readonly _user = signal<Me | null>(null);
  private readonly _loading = signal(true);
  private readonly _contactUrl = signal('');
  private started: Promise<void> | null = null;
  private redirecting = false;
  /** The check after a return to the tab, while it runs. */
  private checking: Promise<void> | null = null;
  /** Left the tab (hidden, or another window took focus) since the last check. */
  private away = false;
  /** Another user (or nobody) is signed in than the tab shows: the tab is starting again. */
  private restarting = false;

  constructor() {
    this.watchReturns();
  }

  readonly user = this._user.asReadonly();
  /** True until the startup GetMe has answered. */
  readonly isLoading = this._loading.asReadonly();
  /** Where visitors reach whoever runs the site (BUYGO_CONTACT_URL); '' until GetMe answers. */
  readonly contactUrl = this._contactUrl.asReadonly();
  readonly isAuthenticated = computed(() => this._user() !== null);

  /** Asks GetMe once; later calls return the same answer. */
  init(): Promise<void> {
    if (!this.started) this.sayWhyRestarted();
    // load() never rejects: a failed GetMe leaves a guest.
    this.started ??= this.load().then(() => this._loading.set(false));
    return this.started;
  }

  /** Resolves once the startup GetMe has answered (starting it if needed). */
  whenReady(): Promise<void> {
    return this.init();
  }

  /**
   * Asks GetMe again, e.g. after a refusal that may mean the role changed
   * (AU-07). If what the user may see changed, the current page's guards run
   * again, so a user who lost access to it is sent home (the guards' rule).
   */
  async refresh(): Promise<void> {
    const before = this._user();
    const answered = await this.load();
    const after = this._user();
    if (answered && this.restartIfSomeoneElse(before, after)) return;
    if (
      before?.role !== after?.role ||
      before?.managesAnything !== after?.managesAnything ||
      (before === null) !== (after === null)
    ) {
      const url = this.router.url;
      if (!isLoginPage(url)) {
        await this.router.navigateByUrl(url, { onSameUrlNavigation: 'reload' });
      }
    }
  }

  /** Takes the newer `Me` an RPC returned (UpdateMe, UnlinkIdentity), no extra GetMe. */
  setUser(me: Me): void {
    this._user.set(me);
  }

  /** Forgets the signed-in user (the cookie is the server's business). */
  clear(): void {
    this._user.set(null);
  }

  /** Ends the session, then goes home and says 已登出. */
  async logout(): Promise<void> {
    let ok: boolean;
    try {
      const res = await fetch(LOGOUT_URL, { method: 'POST', credentials: 'include' });
      ok = res.ok;
    } catch {
      ok = false;
    }
    if (!ok) {
      this.toast.error('登出失敗，請再試一次');
      return;
    }
    await this.leave('已登出');
  }

  /**
   * After the user deleted themselves. The server has ended every session
   * already; logging out here only drops the dead cookie, so a failure does
   * not matter.
   */
  async leaveDeleted(): Promise<void> {
    try {
      await fetch(LOGOUT_URL, { method: 'POST', credentials: 'include' });
    } catch {
      // The cookie signs nobody in any more.
    }
    await this.leave('已刪除你的資料');
  }

  private async leave(message: string): Promise<void> {
    this.clear();
    this.cart.clear();
    this.cart.forgetSentOpenings();
    this.cart.discardStash();
    this.draft.clear();
    await this.router.navigateByUrl('/');
    this.toast.show(message);
  }

  /**
   * A request came back Unauthenticated: send the user to /login with the
   * way back. If they thought they were signed in, their login expired:
   * forget them and say so. Many failing requests at once redirect once.
   */
  handleUnauthenticated(): void {
    const current = this.router.url;
    const expired = this.isAuthenticated();
    const owner = this._user()?.id ?? '';
    this.clear();
    if (this.redirecting || isLoginPage(current)) return;
    // The way back goes through a full-page login, which empties memory:
    // keep the selection being chosen, for this user only (frontend.md 登入狀態).
    this.cart.stash(owner);
    this.redirectTo(this.router.createUrlTree(['/login'], { queryParams: { redirect: current } }));
    if (expired) this.toast.error('登入已過期，請重新登入');
  }

  /**
   * A request was refused with SUSPENDED: forget the user and stay on
   * /login, which explains it (no toast, it would vanish).
   */
  handleSuspended(): void {
    this.clear();
    if (this.redirecting || this.router.url.startsWith('/login?error=suspended')) return;
    this.redirectTo(this.router.createUrlTree(['/login'], { queryParams: { error: 'suspended' } }));
  }

  private redirectTo(target: ReturnType<Router['createUrlTree']>): void {
    this.redirecting = true;
    void this.router.navigateByUrl(target).finally(() => (this.redirecting = false));
  }

  /**
   * For every write RPC (write-guard.interceptor.ts): waits for a check on
   * return to the tab, then refuses (Aborted, nothing sent) when the signed-in
   * user is no longer the one this tab shows.
   */
  async beforeWrite(): Promise<void> {
    if (this.checking) await this.checking;
    if (this.restarting) {
      throw new ConnectError('另一位使用者已在這個瀏覽器登入', Code.Aborted);
    }
  }

  /**
   * Coming back to the tab: `visibilitychange` to visible when a hidden tab
   * is shown again (switching tabs, un-minimising), `focus` when the window
   * is used again after another one (both visible side by side), and
   * `pageshow` from the back-forward cache. Leaving is `visibilitychange` to
   * hidden, `blur` and `pagehide`. One return fires several of these: only
   * the first after leaving checks.
   */
  private watchReturns(): void {
    const view = this.document.defaultView;
    if (!view) return;
    const leave = () => (this.away = true);
    const back = () => {
      if (!this.away || this.document.visibilityState !== 'visible') return;
      this.away = false;
      void this.check();
    };
    const visibility = () => (this.document.visibilityState === 'visible' ? back() : leave());
    const pageshow = (e: PageTransitionEvent) => {
      if (e.persisted) back();
    };
    this.document.addEventListener('visibilitychange', visibility);
    view.addEventListener('focus', back);
    view.addEventListener('blur', leave);
    view.addEventListener('pageshow', pageshow);
    view.addEventListener('pagehide', leave);
    inject(DestroyRef).onDestroy(() => {
      this.document.removeEventListener('visibilitychange', visibility);
      view.removeEventListener('focus', back);
      view.removeEventListener('blur', leave);
      view.removeEventListener('pageshow', pageshow);
      view.removeEventListener('pagehide', leave);
    });
  }

  /** One GetMe after a return; starts the tab again if someone else is signed in. */
  private check(): Promise<void> {
    this.checking ??= (async () => {
      // The startup GetMe is the check if it has not answered yet.
      if (!this.started) return;
      await this.started;
      const before = this._user();
      let res: GetMeResponse;
      try {
        res = await this.client.getMe({});
      } catch {
        // No answer: nothing is known to have changed; keep everything.
        return;
      }
      this.take(res);
      this.restartIfSomeoneElse(before, this._user());
    })().finally(() => (this.checking = null));
    return this.checking;
  }

  /**
   * When the user GetMe answered with is not the one the tab showed: forgets
   * every trace of the earlier one in this tab (selection, kept selection,
   * order draft, and with the reload everything else in memory, open forms
   * included) and loads the page again, whose guards decide where the new user
   * may be. Returns whether it did.
   */
  private restartIfSomeoneElse(before: Me | null, after: Me | null): boolean {
    if ((before?.id ?? '') === (after?.id ?? '')) return false;
    if (this.restarting) return true;
    this.restarting = true;
    this.cart.clear();
    this.cart.forgetSentOpenings();
    this.cart.discardStash();
    this.draft.clear();
    try {
      sessionStorage.setItem(RESTART_NOTICE_KEY, after ? 'other' : 'out');
    } catch {
      // Storage blocked: the tab starts again without the sentence.
    }
    discardUnsavedChanges(true);
    this.reloadTab();
    return true;
  }

  /** After a restart: says why, once, in a toast. */
  private sayWhyRestarted(): void {
    let notice: string | null;
    try {
      notice = sessionStorage.getItem(RESTART_NOTICE_KEY);
      sessionStorage.removeItem(RESTART_NOTICE_KEY);
    } catch {
      notice = null;
    }
    const text = notice ? RESTART_NOTICES[notice] : undefined;
    if (text) this.toast.show(text);
  }

  private take(res: GetMeResponse): void {
    this._user.set(res.me ?? null);
    this._contactUrl.set(res.contactUrl);
    if (res.defaultTimeZone) setDefaultTimeZone(res.defaultTimeZone);
  }

  /** Asks GetMe; returns whether it answered. */
  private async load(): Promise<boolean> {
    try {
      this.take(await this.client.getMe({}));
      return true;
    } catch (err) {
      // Treat as a guest. A suspended user was already handled by the error
      // interceptor; an unreachable server belongs to no button, so say so
      // here (frontend.md「提示訊息」).
      this._user.set(null);
      if (isUnreachable(err)) {
        this.toast.error('連不上伺服器，請稍後再試');
      }
      return false;
    }
  }
}

/** The request never got an answer from the API (rpc-error.ts treats these alike). */
function isUnreachable(err: unknown): boolean {
  return (
    !(err instanceof ConnectError) || err.code === Code.Unavailable || err.code === Code.Unknown
  );
}

function isLoginPage(url: string): boolean {
  return url === '/login' || url.startsWith('/login?') || url.startsWith('/login#');
}
