import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRouteSnapshot, Router, RouterStateSnapshot, UrlTree } from '@angular/router';
import { provideRouter } from '@angular/router';
import { describe, expect, it, vi } from 'vitest';
import { authGuard } from './auth.guard';
import { AuthService } from './auth.service';

describe('authGuard', () => {
  function setup() {
    let finish!: () => void;
    const ready = new Promise<void>((resolve) => (finish = resolve));
    const auth = { isAuthenticated: signal(false), whenReady: vi.fn(() => ready) };
    TestBed.configureTestingModule({
      providers: [provideRouter([]), { provide: AuthService, useValue: auth }],
    });
    const run = () =>
      TestBed.runInInjectionContext(() =>
        authGuard({} as ActivatedRouteSnapshot, { url: '/user/orders?x=1' } as RouterStateSnapshot),
      ) as Promise<boolean | UrlTree>;
    return { auth, finish, run, router: TestBed.inject(Router) };
  }

  it('waits for the startup GetMe before deciding', async () => {
    const { auth, finish, run } = setup();
    let settled = false;
    const result = run().then((r) => ((settled = true), r));
    await Promise.resolve();
    expect(settled).toBe(false);

    auth.isAuthenticated.set(true);
    finish();
    expect(await result).toBe(true);
  });

  it('sends a guest to /login with the page to come back to', async () => {
    const { finish, run, router } = setup();
    finish();
    const result = await run();
    expect(router.serializeUrl(result as UrlTree)).toBe('/login?redirect=%2Fuser%2Forders%3Fx%3D1');
  });
});
