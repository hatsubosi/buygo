import { Injectable, inject, signal, computed } from '@angular/core';
import { Router } from '@angular/router';
import { fromJson, toJson, type JsonValue } from '@bufbuild/protobuf';
import { type Me, MeSchema, UserRole } from '../api/gen/buygo/v1/user_pb';

@Injectable({ providedIn: 'root' })
export class AuthService {
  private router = inject(Router);

  // State
  readonly user = signal<Me | null>(null);
  readonly token = signal<string | null>(null);
  readonly isLoading = signal(true);
  readonly error = signal<string | null>(null);

  // Derived
  readonly isAuthenticated = computed(() => !!this.user());
  readonly isManager = computed(() => {
    const role = this.user()?.role;
    return role === UserRole.ORGANIZER || role === UserRole.SYSADMIN;
  });

  logout(): void {
    localStorage.removeItem('auth_token');
    localStorage.removeItem('auth_user');
    this.user.set(null);
    this.token.set(null);
    this.error.set(null);

    const currentUrl = this.router.url;
    const isProtected =
      currentUrl.startsWith('/user') ||
      currentUrl.startsWith('/manager') ||
      currentUrl.includes('/checkout') ||
      currentUrl.includes('/order-confirmation');

    if (isProtected) {
      this.router.navigate(['/']);
    } else {
      window.location.reload();
    }
  }

  /** Called once at app init to restore session from localStorage. */
  checkSession(): void {
    const storedToken = localStorage.getItem('auth_token');
    const userJson = localStorage.getItem('auth_user');

    if (storedToken && userJson) {
      try {
        const payload = JSON.parse(atob(storedToken.split('.')[1]));
        if (payload.exp && payload.exp * 1000 < Date.now()) {
          localStorage.removeItem('auth_token');
          localStorage.removeItem('auth_user');
          this.isLoading.set(false);
          return;
        }
        const userObj = JSON.parse(userJson) as JsonValue;
        const user = fromJson(MeSchema, userObj);
        this._setSession(user, storedToken, /* persist */ false);
      } catch {
        localStorage.removeItem('auth_user');
      }
    }
    this.isLoading.set(false);
  }

  private _setSession(user: Me, accessToken: string, persist = true): void {
    this.user.set(user);
    this.token.set(accessToken);
    if (persist) {
      localStorage.setItem('auth_token', accessToken);
      localStorage.setItem('auth_user', JSON.stringify(toJson(MeSchema, user)));
    }
  }
}
