import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import {
  ActivatedRouteSnapshot,
  CanActivateFn,
  provideRouter,
  Router,
  RouterStateSnapshot,
  UrlTree,
} from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { describe, expect, it, vi } from 'vitest';
import { MeSchema, UserRole, type Me } from '../api/gen/buygo/v1/user_pb';
import { adminGuard, managerGuard, managesAnythingGuard } from './role.guard';
import { AuthService } from './auth.service';

function setup(guard: CanActivateFn) {
  let finish!: () => void;
  const ready = new Promise<void>((resolve) => (finish = resolve));
  const auth = { user: signal<Me | null>(null), whenReady: vi.fn(() => ready) };
  TestBed.configureTestingModule({
    providers: [provideRouter([]), { provide: AuthService, useValue: auth }],
  });
  const router = TestBed.inject(Router);
  const run = async () => {
    const r = (await TestBed.runInInjectionContext(() =>
      guard({} as ActivatedRouteSnapshot, {} as RouterStateSnapshot),
    )) as boolean | UrlTree;
    return r instanceof UrlTree ? router.serializeUrl(r) : r;
  };
  const as = (role: UserRole | null) =>
    auth.user.set(role === null ? null : create(MeSchema, { id: 'u1', role }));
  return { finish, run, as };
}

describe('managerGuard', () => {
  it('waits for the startup GetMe before deciding', async () => {
    const { finish, run, as } = setup(managerGuard);
    let settled = false;
    const result = run().then((r) => ((settled = true), r));
    await Promise.resolve();
    expect(settled).toBe(false);
    as(UserRole.ORGANIZER);
    finish();
    expect(await result).toBe(true);
  });

  it('lets organizers and sysadmins in and sends others home', async () => {
    const { finish, run, as } = setup(managerGuard);
    finish();
    as(UserRole.SYSADMIN);
    expect(await run()).toBe(true);
    as(UserRole.USER);
    expect(await run()).toBe('/');
    as(null);
    expect(await run()).toBe('/');
  });
});

describe('adminGuard', () => {
  it('lets only sysadmins in, after the startup GetMe', async () => {
    const { finish, run, as } = setup(adminGuard);
    finish();
    as(UserRole.SYSADMIN);
    expect(await run()).toBe(true);
    as(UserRole.ORGANIZER);
    expect(await run()).toBe('/');
    as(null);
    expect(await run()).toBe('/');
  });
});

describe('managesAnythingGuard', () => {
  it('lets in only users whose GetMe says manages_anything, after the startup GetMe', async () => {
    let finish!: () => void;
    const ready = new Promise<void>((resolve) => (finish = resolve));
    const auth = { user: signal<Me | null>(null), whenReady: vi.fn(() => ready) };
    TestBed.configureTestingModule({
      providers: [provideRouter([]), { provide: AuthService, useValue: auth }],
    });
    const router = TestBed.inject(Router);
    const run = async () => {
      const r = (await TestBed.runInInjectionContext(() =>
        managesAnythingGuard({} as ActivatedRouteSnapshot, {} as RouterStateSnapshot),
      )) as boolean | UrlTree;
      return r instanceof UrlTree ? router.serializeUrl(r) : r;
    };
    finish();
    auth.user.set(create(MeSchema, { id: 'u1', role: UserRole.USER, managesAnything: true }));
    expect(await run()).toBe(true);
    auth.user.set(create(MeSchema, { id: 'u1', role: UserRole.USER, managesAnything: false }));
    expect(await run()).toBe('/');
    auth.user.set(null);
    expect(await run()).toBe('/');
  });
});
