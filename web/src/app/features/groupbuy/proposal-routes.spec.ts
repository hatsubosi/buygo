import { Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter, Router, type Route } from '@angular/router';
import { RouterTestingHarness } from '@angular/router/testing';
import { describe, expect, it } from 'vitest';

import { routes } from '../../app.routes';
import { AuthService } from '../../core/auth/auth.service';

@Component({ template: '' })
class StubComponent {}

const PAGES = routes.flatMap((r) => r.children ?? []);

/**
 * The route the app has at `path`, its page swapped for a stub: the letters
 * link to /g/:id/proposals and /g/:id/order (design 7.1).
 */
function route(path: string): Route {
  const found = PAGES.find((r) => r.path === path);
  if (!found) throw new Error(`no route ${path}`);
  return found;
}

describe('the pages a letter about a proposal links to', () => {
  async function open(url: string, signedIn: boolean) {
    const paths = ['g/:id/order', 'g/:id/proposals', 'g/:id/proposals/new'];
    paths.push('g/:id/proposals/:proposalId/edit');
    TestBed.configureTestingModule({
      providers: [
        provideRouter([
          { path: 'login', component: StubComponent },
          ...paths.map((p) => ({
            ...route(p),
            loadComponent: undefined,
            component: StubComponent,
          })),
        ]),
        {
          provide: AuthService,
          useValue: { whenReady: () => Promise.resolve(), isAuthenticated: () => signedIn },
        },
      ],
    });
    await (await RouterTestingHarness.create()).navigateByUrl(url);
    return TestBed.inject(Router).url;
  }

  it.each(['/g/g1/proposals', '/g/g1/order', '/g/g1/proposals/new', '/g/g1/proposals/p1/edit'])(
    'opens %s for a member, and sends a guest to sign in and back',
    async (url) => {
      expect(await open(url, true)).toBe(url);
      TestBed.resetTestingModule();
      expect(await open(url, false)).toBe(`/login?redirect=${encodeURIComponent(url)}`);
    },
  );

  it('loads the pages of their own', async () => {
    const load = async (path: string) => await route(path).loadComponent?.();
    expect(String(((await load('g/:id/proposals')) as { name: string }).name)).toContain(
      'ProposalsPageComponent',
    );
    expect(String(((await load('g/:id/proposals/new')) as { name: string }).name)).toContain(
      'ProposalFormPageComponent',
    );
  });
});
