import { Location } from '@angular/common';
import { signal } from '@angular/core';
import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter, Router } from '@angular/router';
import { describe, expect, it, vi } from 'vitest';
import { AuthService } from '../../../core/auth/auth.service';
import { type LoginOptions, LoginOptionsService } from '../../../core/auth/login-options.service';
import { EventService } from '../../../core/event/event.service';
import { GroupBuyService } from '../../../core/groupbuy/groupbuy.service';
import { LoginComponent } from './login.component';

async function setup(opts: {
  options: LoginOptions | Error;
  query?: Record<string, string>;
  signedIn?: boolean;
  /** The title behind the redirect; an Error when it cannot be read. */
  title?: string | Error;
}): Promise<{
  fixture: ComponentFixture<LoginComponent>;
  el: HTMLElement;
  location: { replaceState: ReturnType<typeof vi.fn> };
  navigate: ReturnType<typeof vi.spyOn>;
  getGroupBuy: ReturnType<typeof vi.fn>;
  getEvent: ReturnType<typeof vi.fn>;
}> {
  const location = { replaceState: vi.fn() };
  const auth = {
    whenReady: () => Promise.resolve(),
    isAuthenticated: signal(opts.signedIn ?? false),
  };
  const read = () =>
    typeof opts.title === 'string'
      ? Promise.resolve({ settings: { title: opts.title } })
      : Promise.reject(opts.title ?? new Error('unreadable'));
  const getGroupBuy = vi.fn(async () => ({ groupBuy: await read() }));
  const getEvent = vi.fn(async () => ({ event: await read() }));
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: GroupBuyService, useValue: { getGroupBuy } },
      { provide: EventService, useValue: { getEvent } },
      { provide: Location, useValue: location },
      { provide: AuthService, useValue: auth },
      {
        provide: ActivatedRoute,
        useValue: { snapshot: { queryParamMap: convertToParamMap(opts.query ?? {}) } },
      },
      {
        provide: LoginOptionsService,
        useValue: {
          load: () =>
            opts.options instanceof Error
              ? Promise.reject(opts.options)
              : Promise.resolve(opts.options),
        },
      },
    ],
  });
  const navigate = vi.spyOn(TestBed.inject(Router), 'navigateByUrl').mockResolvedValue(true);
  const fixture = TestBed.createComponent(LoginComponent);
  fixture.detectChanges();
  await fixture.whenStable();
  await new Promise((r) => setTimeout(r));
  fixture.detectChanges();
  return { fixture, el: fixture.nativeElement, location, navigate, getGroupBuy, getEvent };
}

const links = (el: HTMLElement) =>
  Array.from(el.querySelectorAll<HTMLAnchorElement>('.methods a')).map((a) => [
    a.textContent?.trim(),
    a.getAttribute('href'),
  ]);

describe('LoginComponent', () => {
  const options: LoginOptions = { providers: ['line'], devLogin: false };

  it('links the privacy policy and the terms', async () => {
    const { el } = await setup({ options });
    for (const path of ['/privacy', '/terms']) {
      expect(el.querySelector(`a[href="${path}"]`)).not.toBeNull();
    }
  });

  it('names the group buy or event the visitor came from', async () => {
    const g = await setup({ options, query: { redirect: '/g/g-7/order?x=1' }, title: '冬季代購' });
    expect(g.el.querySelector('[data-testid="destination"]')?.textContent).toContain('冬季代購');
    expect(g.getGroupBuy).toHaveBeenCalledWith('g-7');
    TestBed.resetTestingModule();
    const e = await setup({ options, query: { redirect: '/e/e-7' }, title: '桌遊聚會' });
    expect(e.el.querySelector('[data-testid="destination"]')?.textContent).toContain('桌遊聚會');
    expect(e.getEvent).toHaveBeenCalledWith('e-7');
  });

  it('shows no destination for other pages, or when its name cannot be read', async () => {
    const home = await setup({ options, query: { redirect: '/orders' } });
    expect(home.el.querySelector('[data-testid="destination"]')).toBeNull();
    expect(home.getGroupBuy).not.toHaveBeenCalled();
    TestBed.resetTestingModule();
    const gone = await setup({ options, query: { redirect: '/g/gone' } });
    expect(gone.el.querySelector('[data-testid="destination"]')).toBeNull();
    expect(gone.el.querySelector('.methods a')).not.toBeNull();
  });

  it('talks of linking another login only when there is another one', async () => {
    const note = (el: HTMLElement) => el.querySelector('.note')?.textContent ?? '';
    const one = await setup({ options });
    expect(note(one.el)).toContain('第一次登入會自動幫你建立資料');
    expect(note(one.el)).not.toContain('登入方式');
    TestBed.resetTestingModule();
    const two = await setup({ options: { providers: ['line', 'google'], devLogin: false } });
    expect(note(two.el)).toContain('綁定另一種登入方式');
    TestBed.resetTestingModule();
    // The fake login cannot be linked to anything.
    const dev = await setup({ options: { providers: ['line'], devLogin: true } });
    expect(note(dev.el)).not.toContain('登入方式');
  });

  it('lists only the enabled providers, Discord then LINE then Google, as links with the redirect', async () => {
    const { el } = await setup({
      options: { providers: ['discord', 'line', 'google'], devLogin: false },
      query: { redirect: '/groupbuy/7' },
    });
    expect(links(el)).toEqual([
      ['用 Discord 登入', '/auth/discord/start?redirect=%2Fgroupbuy%2F7'],
      ['用 LINE 登入', '/auth/line/start?redirect=%2Fgroupbuy%2F7'],
      ['用 Google 登入', '/auth/google/start?redirect=%2Fgroupbuy%2F7'],
    ]);
  });

  it('hides providers the backend did not enable, and sends a bad redirect home', async () => {
    const { el } = await setup({
      options: { providers: ['google'], devLogin: false },
      query: { redirect: '//evil.example' },
    });
    expect(links(el)).toEqual([['用 Google 登入', '/auth/google/start?redirect=%2F']]);
    expect(el.textContent).not.toContain('Discord');
    expect(el.textContent).not.toContain('開發用假登入');
  });

  it('shows the dev-login block only when the backend has it, linking name, role and redirect', async () => {
    const { fixture, el } = await setup({
      options: { providers: [], devLogin: true },
      query: { redirect: '/me' },
    });
    expect(el.textContent).toContain('開發用假登入');
    const name = el.querySelector<HTMLInputElement>('.dev input')!;
    name.value = 'organizer1';
    name.dispatchEvent(new Event('input'));
    const role = el.querySelector<HTMLSelectElement>('.dev select')!;
    role.value = role.querySelector<HTMLOptionElement>('option:nth-child(2)')!.value;
    role.dispatchEvent(new Event('change'));
    fixture.detectChanges();
    const href = el.querySelector<HTMLAnchorElement>('.dev a')!.getAttribute('href')!;
    const url = new URL(href, 'http://x');
    expect(url.pathname).toBe('/auth/dev/login');
    expect(Object.fromEntries(url.searchParams)).toEqual({
      name: 'organizer1',
      role: 'organizer',
      redirect: '/me',
    });
  });

  it('explains a known error code, removes it from the address, and says the generic thing for an unknown one', async () => {
    const known = await setup({
      options: { providers: ['discord'], devLogin: false },
      query: { error: 'suspended' },
    });
    expect(known.el.querySelector('[role="alert"]')?.textContent).toContain(
      '這位使用者已被停權，無法登入',
    );
    expect(known.location.replaceState).toHaveBeenCalledTimes(1);
    TestBed.resetTestingModule();

    const unknown = await setup({
      options: { providers: ['discord'], devLogin: false },
      query: { error: 'whatever' },
    });
    expect(unknown.el.querySelector('[role="alert"]')?.textContent).toContain(
      '登入失敗，請再試一次',
    );
  });

  it('says so when no login method is available, and offers a retry when loading fails', async () => {
    const none = await setup({ options: { providers: [], devLogin: false } });
    expect(none.el.textContent).toContain('目前沒有可以使用的登入方式');
    TestBed.resetTestingModule();
    const failed = await setup({ options: new Error('down') });
    expect(failed.el.textContent).toContain('讀取失敗');
    expect(failed.el.textContent).toContain('再試一次');
  });

  it('sends a signed-in user on to the redirect, unless there is an error to read', async () => {
    const gone = await setup({
      options: { providers: ['discord'], devLogin: false },
      query: { redirect: '/me' },
      signedIn: true,
    });
    expect(gone.navigate).toHaveBeenCalledWith('/me', { replaceUrl: true });
    TestBed.resetTestingModule();
    const stays = await setup({
      options: { providers: ['discord'], devLogin: false },
      query: { error: 'link_session_mismatch' },
      signedIn: true,
    });
    expect(stays.navigate).not.toHaveBeenCalled();
  });
});
