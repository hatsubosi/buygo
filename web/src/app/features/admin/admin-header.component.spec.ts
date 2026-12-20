import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { describe, expect, it } from 'vitest';
import { ADMIN_TABS, AdminHeaderComponent } from './admin-header.component';

/** Renders the header with the router on `url`, as the page at that address would. */
async function render(url: string) {
  TestBed.configureTestingModule({ providers: [provideRouter([{ path: '**', children: [] }])] });
  await TestBed.inject(Router).navigateByUrl(url);
  const fixture = TestBed.createComponent(AdminHeaderComponent);
  fixture.detectChanges();
  await fixture.whenStable();
  fixture.detectChanges();
  return fixture.nativeElement as HTMLElement;
}

describe('AdminHeaderComponent', () => {
  it('has the heading and all five tabs, in the fixed order', async () => {
    const el = await render('/admin/users');
    expect(el.querySelector('h1')?.textContent).toBe('系統管理');
    const links = Array.from(el.querySelectorAll('nav[aria-label="系統管理分頁"] a'));
    expect(links.map((a) => a.textContent?.trim())).toEqual([
      '使用者',
      '所有團購',
      '所有活動',
      '模板',
      '公告',
    ]);
    expect(links.map((a) => a.getAttribute('href'))).toEqual([
      '/admin/users',
      '/admin/group-buys',
      '/admin/events',
      '/admin/templates',
      '/admin/announcements',
    ]);
  });

  it('marks the current page, and only it', async () => {
    const el = await render('/admin/announcements');
    const current = el.querySelectorAll('[aria-current="page"]');
    expect(current).toHaveLength(1);
    expect(current[0].textContent?.trim()).toBe('公告');
  });

  it('lists the five tabs in the order 使用者、所有團購、所有活動、模板、公告', () => {
    expect(ADMIN_TABS.map((t) => t.label)).toEqual([
      '使用者',
      '所有團購',
      '所有活動',
      '模板',
      '公告',
    ]);
  });
});
