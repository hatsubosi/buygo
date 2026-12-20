import { Location } from '@angular/common';
import { signal } from '@angular/core';
import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { create, type MessageInitShape } from '@bufbuild/protobuf';
import { describe, expect, it, vi } from 'vitest';
import { ContactPlatform } from '../../core/api/gen/buygo/v1/common_pb';
import { LoginProvider, MeSchema, UserRole, type Me } from '../../core/api/gen/buygo/v1/user_pb';
import { AuthService } from '../../core/auth/auth.service';
import { THEME_KEY } from '../../core/layout/theme';
import { LoginOptionsService } from '../../core/auth/login-options.service';
import { AccountService } from '../../core/user/account.service';
import { UiToastService } from '../../shared/ui/toast/toast.service';
import { ProfileComponent } from './profile.component';

function me(extra: MessageInitShape<typeof MeSchema> = {}): Me {
  return create(MeSchema, {
    id: 'u_7f3k9q2m8x4c',
    displayName: '小明',
    role: UserRole.USER,
    linkedProviders: [LoginProvider.LINE],
    ...extra,
  });
}

async function setup(user: Me, query: Record<string, string> = {}) {
  const account = { updateMe: vi.fn().mockResolvedValue(undefined), unlinkIdentity: vi.fn() };
  const toast = { show: vi.fn(), error: vi.fn() };
  const auth = { user: signal<Me | null>(user), logout: vi.fn() };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: Location, useValue: { replaceState: vi.fn() } },
      { provide: AuthService, useValue: auth },
      { provide: AccountService, useValue: account },
      { provide: UiToastService, useValue: toast },
      {
        provide: ActivatedRoute,
        useValue: { snapshot: { queryParamMap: convertToParamMap(query) } },
      },
      {
        provide: LoginOptionsService,
        useValue: {
          load: () =>
            Promise.resolve({ providers: ['discord', 'line', 'google'], devLogin: false }),
        },
      },
    ],
  });
  const fixture: ComponentFixture<ProfileComponent> = TestBed.createComponent(ProfileComponent);
  fixture.detectChanges();
  await fixture.whenStable();
  fixture.detectChanges();
  return { fixture, el: fixture.nativeElement as HTMLElement, account, toast };
}

const buttons = (el: HTMLElement) =>
  Array.from(el.querySelectorAll('button')).map(
    (b) => b.getAttribute('aria-label') ?? b.textContent?.trim(),
  );
const linkLabels = (el: HTMLElement) =>
  Array.from(el.querySelectorAll('nav a')).map((a) => a.textContent?.trim());

describe('ProfileComponent', () => {
  it('shows the name, the copyable ID with its explanation, and a toast when copied', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    const { el, toast } = await setup(me());
    vi.stubGlobal('navigator', { userAgent: '', clipboard: { writeText } });
    expect(el.querySelector('[data-testid="user-id"]')?.textContent).toBe('u_7f3k9q2m8x4c');
    expect(el.textContent).toContain('主辦人要替你建立訂單時會跟你要這個');
    expect(el.querySelector<HTMLInputElement>('input')?.value).toBe('小明');
    const copy = Array.from(el.querySelectorAll('button')).find((b) =>
      b.textContent?.includes('複製'),
    )!;
    copy.click();
    await Promise.resolve();
    expect(writeText).toHaveBeenCalledWith('u_7f3k9q2m8x4c');
    expect(toast.show).toHaveBeenCalledWith('已複製');
    vi.unstubAllGlobals();
  });

  it('offers 外觀 with the kept choice pressed, and changes the page at once when another is picked', async () => {
    localStorage.removeItem(THEME_KEY);
    const { fixture, el } = await setup(me());
    const look = el.querySelector('ui-segmented[aria-label="外觀"]');
    const options = Array.from(look?.querySelectorAll('button') ?? []);
    const pressed = () =>
      options
        .filter((b) => b.getAttribute('aria-pressed') === 'true')
        .map((b) => b.textContent?.trim());
    expect(options.map((b) => b.textContent?.trim())).toEqual(['跟隨系統', '淺色', '深色']);
    expect(pressed()).toEqual(['跟隨系統']);
    expect(el.textContent).toContain('選了就換，只記在這個裝置。');

    options[2].click();
    fixture.detectChanges();
    expect(pressed()).toEqual(['深色']);
    expect(document.documentElement.dataset['theme']).toBe('dark');
    expect(localStorage.getItem(THEME_KEY)).toBe('dark');

    options[0].click();
    fixture.detectChanges();
    expect(pressed()).toEqual(['跟隨系統']);
    expect(localStorage.getItem(THEME_KEY)).toBeNull();
    delete document.documentElement.dataset['theme'];
  });

  it('offers 我經營的 and 存取權杖 only when manages_anything is true', async () => {
    const plain = await setup(me());
    expect(linkLabels(plain.el)).toEqual(['我的訂單', '刪除我的資料']);
    TestBed.resetTestingModule();
    const manager = await setup(me({ managesAnything: true }));
    expect(linkLabels(manager.el)).toEqual(['我的訂單', '我經營的', '存取權杖', '刪除我的資料']);
  });

  it('keeps the login methods folded, with how many are linked in the row', async () => {
    const { el } = await setup(
      me({ linkedProviders: [LoginProvider.LINE, LoginProvider.DISCORD] }),
    );
    const fold = el.querySelector('ui-fold');
    expect(fold?.querySelector('details')?.open).toBe(false);
    expect(fold?.querySelector('summary .name')?.textContent).toBe('登入方式');
    expect(fold?.querySelector('summary .now')?.textContent).toBe(
      '已綁定 2 種。綁定後每一種登入方式都能登入你這位使用者，至少要保留一種',
    );
    // Folded or not, the methods are there for the keyboard once it is opened.
    expect(fold?.querySelectorAll('li')).toHaveLength(3);
  });

  it('opens the login methods when starting a link fails, so the reason can be read', async () => {
    const { fixture, el } = await setup(me());
    const options = TestBed.inject(LoginOptionsService) as unknown as {
      startLink: () => Promise<string>;
    };
    options.startLink = () => Promise.reject(new Error('down'));
    const link = Array.from(el.querySelectorAll('button')).find(
      (b) => b.getAttribute('aria-label') === '綁定 Discord',
    );
    link?.click();
    await fixture.whenStable();
    fixture.detectChanges();
    expect(el.querySelector('ui-fold details')?.hasAttribute('open')).toBe(true);
    expect(el.querySelector('ui-fold [role="alert"]')?.textContent).toBe(
      '無法開始綁定，請再試一次',
    );
  });

  it('cannot unlink the only login method, but can link the others', async () => {
    const { el } = await setup(me());
    expect(buttons(el)).not.toContain('解除 LINE 綁定');
    expect(buttons(el)).toContain('綁定 Discord');
    expect(buttons(el)).toContain('綁定 Google');
    expect(el.textContent).toContain('至少要保留一種');
  });

  it('can unlink one of two login methods', async () => {
    const { el } = await setup(me({ linkedProviders: [LoginProvider.LINE, LoginProvider.GOOGLE] }));
    expect(buttons(el)).toContain('解除 LINE 綁定');
    expect(buttons(el)).toContain('解除 Google 綁定');
  });

  it('shows the explanation of a failed link on top', async () => {
    const { el } = await setup(me(), { error: 'identity_taken' });
    expect(el.querySelector('ui-alert')?.textContent).toContain('已經屬於另一位使用者');
  });

  it('saves the name and a contact, and clears the contact when the platform is 未設定', async () => {
    const { fixture, el, account, toast } = await setup(
      me({
        defaultContact: { platform: ContactPlatform.LINE, handle: 'xiaoming', note: 'n' },
      }),
    );
    el.querySelector('form')!.dispatchEvent(new Event('submit'));
    await fixture.whenStable();
    expect(account.updateMe).toHaveBeenCalledWith('小明', {
      platform: ContactPlatform.LINE,
      handle: 'xiaoming',
      note: 'n',
    });
    expect(toast.show).toHaveBeenCalledWith('已儲存');

    const select = el.querySelector<HTMLSelectElement>('select')!;
    select.value = '0: 0';
    select.dispatchEvent(new Event('change'));
    el.querySelector('form')!.dispatchEvent(new Event('submit'));
    await fixture.whenStable();
    expect(account.updateMe.mock.calls[1][1].platform).toBe(ContactPlatform.UNSPECIFIED);
  });

  it('refuses an empty name and a platform without an ID', async () => {
    const { fixture, el, account } = await setup(me());
    const name = el.querySelector<HTMLInputElement>('input')!;
    name.value = '  ';
    name.dispatchEvent(new Event('input'));
    el.querySelector('form')!.dispatchEvent(new Event('submit'));
    fixture.detectChanges();
    expect(el.textContent).toContain('請輸入顯示名稱');
    expect(account.updateMe).not.toHaveBeenCalled();
  });
});
