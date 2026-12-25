import { Component, signal } from '@angular/core';
import { TestBed, type ComponentFixture } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { UserRole, MeSchema, type Me } from '../../api/gen/buygo/v1/user_pb';
import { AuthService } from '../../auth/auth.service';
import { avatarInitial, navItems } from './nav-items';
import { Shell } from './shell';

@Component({ template: '' })
class Blank {}

function user(role: UserRole, name = '小明', managesAnything = role !== UserRole.USER): Me {
  return create(MeSchema, { id: 'u1', displayName: name, role, managesAnything });
}

describe('navItems', () => {
  const labels = (u: Me | null, device: 'desktop' | 'mobile') =>
    navItems(u, device).map((i) => i.label);

  it('gives guests and regular users 首頁、我的訂單 (+ 個人 on phones)', () => {
    expect(labels(null, 'desktop')).toEqual(['首頁', '我的訂單']);
    expect(labels(null, 'mobile')).toEqual(['首頁', '我的訂單', '個人']);
    expect(labels(user(UserRole.USER), 'mobile')).toEqual(['首頁', '我的訂單', '個人']);
  });

  it('adds 我經營的 for creators and 系統管理 for system admins, in the fixed order', () => {
    expect(labels(user(UserRole.ORGANIZER), 'mobile')).toEqual([
      '首頁',
      '我的訂單',
      '我經營的',
      '個人',
    ]);
    expect(labels(user(UserRole.SYSADMIN), 'mobile')).toEqual([
      '首頁',
      '我的訂單',
      '我經營的',
      '系統管理',
      '個人',
    ]);
    expect(labels(user(UserRole.SYSADMIN), 'desktop')).toEqual([
      '首頁',
      '我的訂單',
      '我經營的',
      '系統管理',
    ]);
  });

  it('shows 我經營的 by manages_anything, not by role', () => {
    // A plain user invited to manage one group buy.
    expect(labels(user(UserRole.USER, '小明', true), 'desktop')).toEqual([
      '首頁',
      '我的訂單',
      '我經營的',
    ]);
    // An organizer who manages nothing yet.
    expect(labels(user(UserRole.ORGANIZER, '小明', false), 'desktop')).toEqual([
      '首頁',
      '我的訂單',
    ]);
    // A plain user: never 我經營的 or 系統管理.
    expect(labels(user(UserRole.USER), 'mobile')).not.toContain('我經營的');
    expect(labels(user(UserRole.USER), 'mobile')).not.toContain('系統管理');
  });

  it('links 我的訂單 to /orders', () => {
    expect(navItems(null, 'mobile').find((i) => i.label === '我的訂單')?.link).toBe('/orders');
  });

  it('links 系統管理 to /admin', () => {
    expect(
      navItems(user(UserRole.SYSADMIN), 'desktop').find((i) => i.label === '系統管理')?.link,
    ).toBe('/admin');
  });

  it('sends 個人 to /me', () => {
    expect(navItems(user(UserRole.USER), 'mobile').find((i) => i.label === '個人')?.link).toBe(
      '/me',
    );
  });

  it('takes the first character of the name for the avatar', () => {
    expect(avatarInitial('小安')).toBe('小');
    expect(avatarInitial('  Amy')).toBe('A');
    expect(avatarInitial('𠮷野家')).toBe('𠮷');
  });
});

describe('Shell', () => {
  let fixture: ComponentFixture<Shell>;
  let el: HTMLElement;
  const auth = {
    user: signal<Me | null>(null),
    isLoading: signal(false),
    logout: vi.fn(),
  };

  const topItems = () =>
    Array.from(el.querySelectorAll('nav[aria-label="主選單"] .top-item')).map((a) =>
      a.textContent?.trim(),
    );
  const bottomItems = () =>
    Array.from(el.querySelectorAll('nav[aria-label="主要導覽"] a')).map((a) =>
      a.textContent?.trim(),
    );

  beforeEach(async () => {
    auth.user.set(null);
    auth.isLoading.set(false);
    auth.logout.mockReset();
    TestBed.configureTestingModule({
      providers: [
        { provide: AuthService, useValue: auth },
        provideRouter([
          { path: '', component: Blank },
          { path: 'manage', component: Blank },
          { path: 'checkin/:code', component: Blank },
          { path: 'pickup/:code', component: Blank },
          { path: 'sub', component: Blank, data: { bottomNav: false } },
        ]),
      ],
    });
    fixture = TestBed.createComponent(Shell);
    el = fixture.nativeElement;
    await TestBed.inject(Router).navigateByUrl('/');
    fixture.detectChanges();
    await fixture.whenStable();
  });

  afterEach(() => {
    document.body.classList.remove('has-bottom-nav');
  });

  it('shows the frame but no items while the session check runs (no guest flash)', () => {
    auth.isLoading.set(true);
    fixture.detectChanges();
    expect(el.querySelector('nav[aria-label="主選單"] .brand')?.textContent).toContain('BuyGo');
    expect(topItems()).toEqual([]);
    expect(el.textContent).not.toContain('登入');
    expect(el.querySelector('nav[aria-label="主要導覽"]')).not.toBeNull();
    expect(bottomItems()).toEqual([]);
    expect(el.querySelector('main ui-skeleton')).not.toBeNull();
    expect(el.querySelector('main router-outlet')).toBeNull();
  });

  it('shows the page, not the loading state, once GetMe has answered', () => {
    expect(el.querySelector('main ui-skeleton')).toBeNull();
    expect(el.querySelector('main router-outlet')).not.toBeNull();
  });

  it('gives guests 首頁、我的訂單 and a 登入 button', () => {
    expect(topItems()).toEqual(['首頁', '我的訂單']);
    const login = el.querySelector<HTMLAnchorElement>('a.login')!;
    expect(login.textContent?.trim()).toBe('登入');
    expect(login.classList).toContain('ui-btn--secondary');
    expect(login.getAttribute('href')).toContain('/login?redirect=');
    expect(el.querySelector('.avatar')).toBeNull();
    expect(bottomItems()).toEqual(['首頁', '我的訂單', '個人']);
  });

  it('shows a system admin all items and an avatar with the first character', () => {
    auth.user.set(user(UserRole.SYSADMIN, '小安'));
    fixture.detectChanges();
    expect(topItems()).toEqual(['首頁', '我的訂單', '我經營的', '系統管理']);
    expect(el.querySelector('.avatar')?.textContent?.trim()).toBe('小');
    expect(el.querySelector('a.login')).toBeNull();
    expect(bottomItems()).toEqual(['首頁', '我的訂單', '我經營的', '系統管理', '個人']);
    const grid =
      el.querySelector<HTMLElement>('nav[aria-label="主要導覽"]')!.style.gridTemplateColumns;
    // jsdom 31+ serializes the 0 as 0px.
    expect(grid).toMatch(/^repeat\(5, minmax\(0(px)?, 1fr\)\)$/);
  });

  it('marks the current item active (bold + accent underline via .active)', () => {
    const home = el.querySelector('nav[aria-label="主選單"] .top-item');
    expect(home?.classList).toContain('active');
    expect(home?.getAttribute('aria-current')).toBe('page');
  });

  it('marks 我經營的 current on /manage, the check-in page and the pickup page, and only it', async () => {
    auth.user.set(user(UserRole.USER, '小明', true));
    const router = TestBed.inject(Router);
    const current = () =>
      ['nav[aria-label="主選單"] .top-item', 'nav[aria-label="主要導覽"] a'].map((sel) =>
        Array.from(el.querySelectorAll(sel))
          .filter((a) => a.classList.contains('active') || a.getAttribute('aria-current'))
          .map(
            (a) =>
              `${a.textContent?.trim()}:${a.classList.contains('active')}:${a.getAttribute('aria-current')}`,
          ),
      );
    for (const url of ['/manage', '/checkin/abc?x=1', '/pickup/abc']) {
      await router.navigateByUrl(url);
      fixture.detectChanges();
      await fixture.whenStable();
      expect(current(), url).toEqual([['我經營的:true:page'], ['我經營的:true:page']]);
    }
    await router.navigateByUrl('/');
    fixture.detectChanges();
    await fixture.whenStable();
    expect(current()).toEqual([['首頁:true:page'], ['首頁:true:page']]);
  });

  it('opens the avatar menu with the name, 個人 and 登出', async () => {
    auth.user.set(user(UserRole.USER, '小明'));
    fixture.detectChanges();
    el.querySelector<HTMLButtonElement>('.avatar')!.click();
    fixture.detectChanges();
    await fixture.whenStable();

    const menu = document.querySelector('[role="menu"]')!;
    expect(menu.querySelector('.menu-name')?.textContent).toContain('小明');
    const items = Array.from(menu.querySelectorAll('[role="menuitem"]')).map((m) =>
      m.textContent?.trim(),
    );
    expect(items).toEqual(['個人', '登出']);
    expect(menu.querySelector('a[role="menuitem"]')?.getAttribute('href')).toBe('/me');

    menu.querySelector<HTMLButtonElement>('.logout')!.click();
    expect(auth.logout).toHaveBeenCalled();
  });

  it('hides the bottom nav on pages that set bottomNav: false', async () => {
    expect(document.body.classList).toContain('has-bottom-nav');
    await TestBed.inject(Router).navigateByUrl('/sub');
    fixture.detectChanges();
    expect(el.querySelector('nav[aria-label="主要導覽"]')).toBeNull();
    expect(document.body.classList).not.toContain('has-bottom-nav');
  });
});
