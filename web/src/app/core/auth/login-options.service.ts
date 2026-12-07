import { Injectable } from '@angular/core';
import { LOGIN_PROVIDERS, type LoginProviderName } from './login-providers';

/** GET /auth/providers: which login methods the backend has set up (A-13). */
export const PROVIDERS_URL = '/auth/providers';

export interface LoginOptions {
  /** Enabled login methods, in the backend's display order. */
  providers: LoginProviderName[];
  /** True when GET /auth/dev/login exists (development only). */
  devLogin: boolean;
}

/** The plain-HTTP side of login: the provider list, and starting a link. */
@Injectable({ providedIn: 'root' })
export class LoginOptionsService {
  /** Rejects when the server cannot be reached or answers badly. */
  async load(): Promise<LoginOptions> {
    const res = await fetch(PROVIDERS_URL, { credentials: 'include' });
    if (!res.ok) throw new Error(`providers: HTTP ${res.status}`);
    const body = (await res.json()) as { providers?: unknown; dev_login?: unknown };
    const known = new Set<string>(LOGIN_PROVIDERS.map((p) => p.name));
    const listed = Array.isArray(body.providers) ? body.providers : [];
    return {
      providers: listed.filter(
        (p): p is LoginProviderName => typeof p === 'string' && known.has(p),
      ),
      devLogin: body.dev_login === true,
    };
  }

  /**
   * Asks the backend to start linking another login method to the signed-in
   * user (POST /auth/{provider}/link). Resolves to the provider's URL, which
   * the caller sends the browser to.
   */
  async startLink(provider: LoginProviderName): Promise<string> {
    const res = await fetch(`/auth/${provider}/link`, { method: 'POST', credentials: 'include' });
    if (!res.ok) throw new Error(`link: HTTP ${res.status}`);
    const body = (await res.json()) as { url?: unknown };
    if (typeof body.url !== 'string' || body.url === '') throw new Error('link: no url');
    return body.url;
  }

  /** Sends the browser to a provider's page (full page load, as A-13 needs). */
  navigate(url: string): void {
    window.location.assign(url);
  }
}

/**
 * Only an in-site path may be a `redirect` (same rule as the backend's
 * safeRedirect, A-13): one leading "/", no "//", no backslash, no control
 * character. Anything else is "/".
 */
export function safeRedirect(path: string | null | undefined): string {
  if (!path || !path.startsWith('/') || path.includes('//') || path.includes('\\')) return '/';
  // eslint-disable-next-line no-control-regex
  return /[\u0000-\u001f\u007f]/.test(path) ? '/' : path;
}
