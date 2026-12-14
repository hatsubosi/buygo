import { Injectable, computed, inject, signal } from '@angular/core';
import { Router } from '@angular/router';
import { Code, ConnectError, createClient } from '@connectrpc/connect';
import { type Me, UserService } from '../api/gen/buygo/v1/user_pb';
import { UiToastService } from '../../shared/ui/toast/toast.service';
import { TransportToken } from '../providers/transport.token';
import { setDefaultTimeZone } from '../../shared/utils/local-time';
import { GroupBuyCart } from '../groupbuy/cart';
import { OrderDraft } from '../groupbuy/order-draft';

/** POST here ends the session (A-13); not an RPC. */
export const LOGOUT_URL = '/auth/logout';

/**
 * Who is signed in (frontend.md「登入狀態」). The session lives in an
 * HttpOnly cookie the browser sends by itself; nothing about it is stored
 * here beyond the in-memory user. At startup `init` asks GetMe; route
 * guards wait for that answer through `whenReady`.
 */
@Injectable({ providedIn: 'root' })
export class AuthService {
  private readonly router = inject(Router);
  private readonly toast = inject(UiToastService);
  private readonly cart = inject(GroupBuyCart);
  private readonly draft = inject(OrderDraft);
  private readonly client = createClient(UserService, inject(TransportToken));

  private readonly _user = signal<Me | null>(null);
  private readonly _loading = signal(true);
  private readonly _contactUrl = signal('');
  private started: Promise<void> | null = null;
  private redirecting = false;

  readonly user = this._user.asReadonly();
  /** True until the startup GetMe has answered. */
  readonly isLoading = this._loading.asReadonly();
  /** Where visitors reach whoever runs the site (BUYGO_CONTACT_URL); '' until GetMe answers. */
  readonly contactUrl = this._contactUrl.asReadonly();
  readonly isAuthenticated = computed(() => this._user() !== null);

  /** Asks GetMe once; later calls return the same answer. */
  init(): Promise<void> {
    this.started ??= this.load().finally(() => this._loading.set(false));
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
    await this.load();
    const after = this._user();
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
    this.clear();
    if (this.redirecting || isLoginPage(current)) return;
    // The way back goes through a full-page login, which empties memory:
    // keep the selection being chosen (frontend.md 登入狀態, 3-9).
    this.cart.stash();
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

  private async load(): Promise<void> {
    try {
      const res = await this.client.getMe({});
      this._user.set(res.me ?? null);
      this._contactUrl.set(res.contactUrl);
      if (res.defaultTimeZone) setDefaultTimeZone(res.defaultTimeZone);
    } catch (err) {
      // Treat as a guest. A suspended user was already handled by the error
      // interceptor; an unreachable server belongs to no button, so say so
      // here (frontend.md「提示訊息」).
      this._user.set(null);
      if (isUnreachable(err)) {
        this.toast.error('連不上伺服器，請稍後再試');
      }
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
