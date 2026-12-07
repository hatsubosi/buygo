import { Location } from '@angular/common';
import { signal } from '@angular/core';
import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter, Router } from '@angular/router';
import { describe, expect, it, vi } from 'vitest';
import { AuthService } from '../../../core/auth/auth.service';
import { type LoginOptions, LoginOptionsService } from '../../../core/auth/login-options.service';
import { LoginComponent } from './login.component';

async function setup(opts: {
  options: LoginOptions | Error;
  query?: Record<string, string>;
  signedIn?: boolean;
}): Promise<{
  fixture: ComponentFixture<LoginComponent>;
  el: HTMLElement;
  location: { replaceState: ReturnType<typeof vi.fn> };
  navigate: ReturnType<typeof vi.spyOn>;
}> {
  const location = { replaceState: vi.fn() };
  const auth = {
    whenReady: () => Promise.resolve(),
    isAuthenticated: signal(opts.signedIn ?? false),
  };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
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
  fixture.detectChanges();
  return { fixture, el: fixture.nativeElement, location, navigate };
}

const links = (el: HTMLElement) =>
  Array.from(el.querySelectorAll<HTMLAnchorElement>('.methods a')).map((a) => [
    a.textContent?.trim(),
    a.getAttribute('href'),
  ]);

describe('LoginComponent', () => {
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
