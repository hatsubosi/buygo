import { Injectable, computed, inject, signal } from '@angular/core';
import { Router } from '@angular/router';
import { createClient } from '@connectrpc/connect';
import { type Me, UserRole, UserService } from '../api/gen/buygo/v1/user_pb';
import { UiToastService } from '../../shared/ui/toast/toast.service';
import { TransportToken } from '../providers/transport.token';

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
  private readonly client = createClient(UserService, inject(TransportToken));

  private readonly _user = signal<Me | null>(null);
  private readonly _loading = signal(true);
  private started: Promise<void> | null = null;
  private redirecting = false;

  readonly user = this._user.asReadonly();
  /** True until the startup GetMe has answered. */
  readonly isLoading = this._loading.asReadonly();
  readonly isAuthenticated = computed(() => this._user() !== null);
  readonly isManager = computed(() => {
    const role = this._user()?.role;
    return role === UserRole.ORGANIZER || role === UserRole.SYSADMIN;
  });

  /** Asks GetMe once; later calls return the same answer. */
  init(): Promise<void> {
    this.started ??= this.load().finally(() => this._loading.set(false));
    return this.started;
  }

  /** Resolves once the startup GetMe has answered (starting it if needed). */
  whenReady(): Promise<void> {
    return this.init();
  }

  /** Asks GetMe again, e.g. after a refusal that may mean the role changed. */
  refresh(): Promise<void> {
    return this.load();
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
    this.clear();
    await this.router.navigateByUrl('/');
    this.toast.show('已登出');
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
    } catch {
      // Unreachable server or a suspended user: treat as a guest. The error
      // interceptor has already shown or handled the failure.
      this._user.set(null);
    }
  }
}

function isLoginPage(url: string): boolean {
  return url === '/login' || url.startsWith('/login?') || url.startsWith('/login#');
}
