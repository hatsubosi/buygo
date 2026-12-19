import { Component, Injector, inject } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { create } from '@bufbuild/protobuf';
import { Code, ConnectError, createRouterTransport } from '@connectrpc/connect';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

import { MeSchema, UserService } from '../core/api/gen/buygo/v1/user_pb';
import { EventService as EventRpc } from '../core/api/gen/buygo/v1/event_pb';
import { GroupBuyService as GroupBuyRpc } from '../core/api/gen/buygo/v1/groupbuy_pb';
import { AuthService } from '../core/auth/auth.service';
import { errorInterceptor } from '../core/auth/error.interceptor';
import { TransportToken } from '../core/providers/transport.token';
import { UiToastService } from '../shared/ui/toast/toast.service';
import { EventPageComponent } from './event/event-page.component';
import { ProductPageComponent } from './groupbuy/product-page.component';
import { ShopPageComponent } from './groupbuy/shop-page.component';

@Component({ template: '<h1>登入</h1>' })
class LoginStubComponent {}

/** A group buy or event only signed-in people can see (GB-25, EV-07): the server's answer to a guest. */
const SIGN_IN = () => new ConnectError('unauthorized', Code.Unauthenticated);

describe('opening the link of a group buy or event for signed-in people only', () => {
  let signedIn: boolean;
  let reads: string[];
  let toast: { show: ReturnType<typeof vi.fn>; error: ReturnType<typeof vi.fn> };

  function setup() {
    TestBed.configureTestingModule({
      providers: [
        provideRouter([
          { path: 'login', component: LoginStubComponent },
          { path: 'g/:id', component: ShopPageComponent },
          { path: 'g/:id/p/:productId', component: ProductPageComponent },
          { path: 'e/:id', component: EventPageComponent },
        ]),
        { provide: UiToastService, useValue: toast },
        {
          provide: TransportToken,
          useFactory: () => {
            const injector = inject(Injector);
            return createRouterTransport(
              (router) => {
                router.service(UserService, {
                  getMe: () =>
                    signedIn ? { me: create(MeSchema, { id: 'u1', displayName: '小安' }) } : {},
                });
                router.service(GroupBuyRpc, {
                  getGroupBuy: (req) => {
                    reads.push(`getGroupBuy ${req.id}`);
                    throw SIGN_IN();
                  },
                  getMyGroupBuyOrder: () => ({}),
                });
                router.service(EventRpc, {
                  getEvent: (req) => {
                    reads.push(`getEvent ${req.id}`);
                    throw SIGN_IN();
                  },
                  getMyEventRegistration: () => ({}),
                });
              },
              { transport: { interceptors: [errorInterceptor(injector)] } },
            );
          },
        },
      ],
    });
    const navigations = vi.spyOn(TestBed.inject(Router), 'navigateByUrl');
    return { navigations, auth: TestBed.inject(AuthService) };
  }

  /** How many times the app sent the person to /login (not counting the test's own navigation). */
  const toSignIn = (spy: { mock: { calls: unknown[][] } }) =>
    spy.mock.calls.filter(
      ([target]) =>
        typeof target !== 'string' &&
        TestBed.inject(Router)
          .serializeUrl(target as never)
          .startsWith('/login'),
    ).length;

  const open = async (url: string) => {
    const harness = await RouterTestingHarness.create();
    await harness.navigateByUrl(url);
    // The read fails, the error interceptor sends the person on; wait for that to settle.
    await new Promise((r) => setTimeout(r, 20));
    await harness.fixture.whenStable();
    return harness;
  };

  beforeEach(() => {
    signedIn = false;
    reads = [];
    toast = { show: vi.fn(), error: vi.fn() };
    sessionStorage.clear();
  });
  afterEach(() => sessionStorage.clear());

  for (const [name, url, read] of [
    ['the group buy page', '/g/g1', 'getGroupBuy g1'],
    ['the product page', '/g/g1/p/shirt', 'getGroupBuy g1'],
    ['the event page', '/e/e1', 'getEvent e1'],
  ] as const) {
    describe(name, () => {
      it('takes a guest to the sign-in page, which brings them back to the same page', async () => {
        const { navigations, auth } = setup();
        const harness = await open(url);
        const router = TestBed.inject(Router);
        expect(reads).toEqual([read]);
        expect(router.url).toBe(`/login?redirect=${encodeURIComponent(url)}`);
        expect(harness.routeNativeElement?.textContent).toBe('登入');
        expect(auth.isAuthenticated()).toBe(false);
        expect(toast.error).not.toHaveBeenCalled();
        expect(toSignIn(navigations)).toBe(1);
      });

      it('shows nothing of the item while it waits: no title, no error, only the skeleton', async () => {
        const { auth } = setup();
        await auth.init();
        // Keep the redirect from leaving the page, so the page can be looked at.
        const handle = vi.spyOn(auth, 'handleUnauthenticated').mockImplementation(() => undefined);
        const harness = await RouterTestingHarness.create();
        await harness.navigateByUrl(url);
        await new Promise((r) => setTimeout(r, 20));
        harness.detectChanges();
        const text = harness.routeNativeElement?.textContent ?? '';
        expect(reads).toEqual([read]);
        expect(handle).toHaveBeenCalledTimes(1);
        expect(harness.routeNativeElement?.querySelector('.skeleton, ui-skeleton')).not.toBeNull();
        expect(text).not.toContain('讀取失敗');
        expect(text).not.toContain('找不到');
      });

      it('sends a person whose login just expired the same way, once, with no loop', async () => {
        signedIn = true;
        const { navigations, auth } = setup();
        await auth.init();
        expect(auth.isAuthenticated()).toBe(true);
        await open(url);
        const router = TestBed.inject(Router);
        expect(router.url).toBe(`/login?redirect=${encodeURIComponent(url)}`);
        expect(auth.isAuthenticated()).toBe(false);
        expect(toast.error).toHaveBeenCalledWith('登入已過期，請重新登入');
        await new Promise((r) => setTimeout(r, 50));
        expect(router.url).toBe(`/login?redirect=${encodeURIComponent(url)}`);
        expect(reads).toEqual([read]);
        expect(toSignIn(navigations)).toBe(1);
      });
    });
  }
});
