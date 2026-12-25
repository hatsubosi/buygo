import { ChangeDetectionStrategy, Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { describe, expect, it, vi } from 'vitest';

import { UiTabs, type UiTabLink } from './tabs';

@Component({ template: '' })
class BlankPageComponent {}

@Component({
  imports: [UiTabs],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `<ui-tabs label="團購管理" [tabs]="tabs()" />`,
})
class Host {
  readonly tabs = signal<UiTabLink[]>([
    { label: '到貨進度', link: '/m/progress' },
    { label: '付款', link: '/m/payments' },
    { label: '設定', link: ['/m', 'settings'] },
  ]);
}

/**
 * Replaces a layout property with a settable value, since jsdom has no layout.
 * scrollLeft is held within the range, as a browser holds it.
 */
function stubProperty(
  el: HTMLElement,
  key: 'scrollLeft' | 'scrollWidth' | 'clientWidth',
  value: number,
) {
  let current = value;
  Object.defineProperty(el, key, {
    configurable: true,
    get: () => current,
    set: (v: number) =>
      (current =
        key === 'scrollLeft' ? Math.min(Math.max(v, 0), el.scrollWidth - el.clientWidth) : v),
  });
}

function rect(left: number, width: number): DOMRect {
  return {
    left,
    right: left + width,
    top: 0,
    bottom: 46,
    width,
    height: 46,
    x: left,
    y: 0,
  } as DOMRect;
}

async function setup() {
  TestBed.configureTestingModule({
    providers: [provideRouter([{ path: 'm/:tab', component: BlankPageComponent }])],
  });
  const fixture = TestBed.createComponent(Host);
  await TestBed.inject(Router).navigateByUrl('/m/settings');
  fixture.detectChanges();
  await fixture.whenStable();
  fixture.detectChanges();
  const el = fixture.nativeElement as HTMLElement;
  const nav = el.querySelector('nav') as HTMLElement;
  return { fixture, el, nav };
}

describe('UiTabs', () => {
  it('lists the tabs in order as links in a named row that scrolls sideways and never wraps', async () => {
    const { nav } = await setup();
    expect(nav.getAttribute('aria-label')).toBe('團購管理');
    const links = [...nav.querySelectorAll('a')];
    expect(links.map((a) => a.textContent?.trim())).toEqual(['到貨進度', '付款', '設定']);
    expect(links.map((a) => a.getAttribute('href'))).toEqual([
      '/m/progress',
      '/m/payments',
      '/m/settings',
    ]);
    expect(getComputedStyle(nav).overflowX).toBe('auto');
    expect(links.every((a) => getComputedStyle(a).whiteSpace === 'nowrap')).toBe(true);
  });

  it('marks the tab of the current page', async () => {
    const { nav } = await setup();
    const current = [...nav.querySelectorAll('a[aria-current="page"]')];
    expect(current.map((a) => a.textContent?.trim())).toEqual(['設定']);
  });

  it('shows a note on the tab that has one, and takes it away again', async () => {
    const { fixture, nav } = await setup();
    const payments = () => [...nav.querySelectorAll('a')][1];
    expect(nav.querySelector('ui-tag')).toBeNull();
    fixture.componentInstance.tabs.update((tabs) =>
      tabs.map((t) => (t.label === '付款' ? { ...t, note: '3 待確認' } : t)),
    );
    fixture.detectChanges();
    expect(payments().textContent?.replace(/\s+/g, '')).toBe('付款3待確認');
    expect(nav.querySelectorAll('ui-tag')).toHaveLength(1);
    fixture.componentInstance.tabs.update((tabs) =>
      tabs.map(({ label, link }) => ({ label, link })),
    );
    fixture.detectChanges();
    expect(nav.querySelector('ui-tag')).toBeNull();
  });

  it('scrolls the current tab into view when it starts off-screen', async () => {
    const { el, nav, fixture } = await setup();
    const active = el.querySelector<HTMLElement>('a[aria-current="page"]');
    expect(active?.textContent?.trim()).toBe('設定');

    // The row shows 0-200px; the last tab sits at 500-600px.
    stubProperty(nav, 'clientWidth', 200);
    stubProperty(nav, 'scrollWidth', 600);
    stubProperty(nav, 'scrollLeft', 0);
    nav.getBoundingClientRect = () => rect(0, 200);
    // The link moves left as the row scrolls, like a real layout.
    (active as HTMLElement).getBoundingClientRect = () => rect(500 - nav.scrollLeft, 100);

    // Leave and come back so the reveal runs again on NavigationEnd.
    await TestBed.inject(Router).navigateByUrl('/m/payments');
    await TestBed.inject(Router).navigateByUrl('/m/settings');
    fixture.detectChanges();
    await fixture.whenStable();

    // The row goes to its end: 400, short of the 432 the fade's inset asks for.
    expect(nav.scrollLeft).toBe(400);
  });

  it('scrolls to the current tab when the tabs are drawn after the navigation', async () => {
    TestBed.configureTestingModule({
      providers: [provideRouter([{ path: 'm/:tab', component: BlankPageComponent }])],
    });
    // The row shows 0-200px; the current tab starts at 500px, the others at 0.
    const layout = vi
      .spyOn(HTMLElement.prototype, 'getBoundingClientRect')
      .mockImplementation(function (this: HTMLElement) {
        if (this.tagName === 'NAV') return rect(0, 200);
        if (this.getAttribute('aria-current') !== 'page') return rect(0, 100);
        return rect(500 - (this.parentElement?.scrollLeft ?? 0), 100);
      });
    try {
      // A page reads its data first: its tabs appear when the router is done.
      await TestBed.inject(Router).navigateByUrl('/m/settings');
      const fixture = TestBed.createComponent(Host);
      fixture.detectChanges();
      await fixture.whenStable();
      const nav = (fixture.nativeElement as HTMLElement).querySelector('nav') as HTMLElement;
      // The link's right edge (600) comes 32px inside the row's (200). jsdom gives
      // the row no range to hold this to.
      expect(nav.scrollLeft).toBe(432);
    } finally {
      layout.mockRestore();
    }
  });

  it.each([
    // [current tab, its left in the row, its width, where the row starts, where it ends up]
    ['the last tab', 500, 100, 0, 400],
    ['a middle tab past the right edge', 250, 100, 0, 182],
    ['a middle tab past the left edge', 150, 100, 300, 118],
    ['the first tab', 0, 100, 300, 0],
  ])('keeps %s clear of the fade', async (_, left, width, from, to) => {
    const { el, nav, fixture } = await setup();
    const active = el.querySelector<HTMLElement>('a[aria-current="page"]') as HTMLElement;
    stubProperty(nav, 'clientWidth', 200);
    stubProperty(nav, 'scrollWidth', 600);
    stubProperty(nav, 'scrollLeft', from);
    nav.getBoundingClientRect = () => rect(0, 200);
    active.getBoundingClientRect = () => rect(left - nav.scrollLeft, width);

    await TestBed.inject(Router).navigateByUrl('/m/payments');
    await TestBed.inject(Router).navigateByUrl('/m/settings');
    fixture.detectChanges();
    await fixture.whenStable();

    expect(getComputedStyle(nav).getPropertyValue('--ui-tabs-fade').trim()).toBe('32px');
    expect(nav.scrollLeft).toBe(to);
  });

  it('takes the inset from --ui-tabs-fade', async () => {
    const { el, nav, fixture } = await setup();
    const active = el.querySelector<HTMLElement>('a[aria-current="page"]') as HTMLElement;
    stubProperty(nav, 'clientWidth', 200);
    stubProperty(nav, 'scrollWidth', 600);
    stubProperty(nav, 'scrollLeft', 0);
    nav.style.setProperty('--ui-tabs-fade', '10px');
    nav.getBoundingClientRect = () => rect(0, 200);
    active.getBoundingClientRect = () => rect(250 - nav.scrollLeft, 100);

    await TestBed.inject(Router).navigateByUrl('/m/payments');
    await TestBed.inject(Router).navigateByUrl('/m/settings');
    fixture.detectChanges();
    await fixture.whenStable();

    // The link's right edge (350) comes 10px inside the row's (200).
    expect(nav.scrollLeft).toBe(160);
  });

  it('fades at the left while scrolled away from the start, and at both ends between', async () => {
    const { el, nav, fixture } = await setup();
    const active = el.querySelector<HTMLElement>('a[aria-current="page"]') as HTMLElement;
    stubProperty(nav, 'clientWidth', 200);
    stubProperty(nav, 'scrollWidth', 600);
    stubProperty(nav, 'scrollLeft', 0);
    nav.getBoundingClientRect = () => rect(0, 200);
    active.getBoundingClientRect = () => rect(500 - nav.scrollLeft, 100);
    const fades = () => {
      fixture.detectChanges();
      return [nav.classList.contains('more-left'), nav.classList.contains('more-right')];
    };
    /** The widths the mask reads; '' for a side that sets none. */
    const widths = () =>
      ['--fade-left', '--fade-right'].map((p) => getComputedStyle(nav).getPropertyValue(p).trim());

    await TestBed.inject(Router).navigateByUrl('/m/payments');
    await TestBed.inject(Router).navigateByUrl('/m/settings');
    fixture.detectChanges();
    await fixture.whenStable();
    expect(fades()).toEqual([true, false]);
    expect(widths()).toEqual(['32px', '']);

    nav.scrollLeft = 0;
    nav.dispatchEvent(new Event('scroll'));
    expect(fades()).toEqual([false, true]);
    expect(widths()).toEqual(['', '32px']);

    nav.scrollLeft = 200;
    nav.dispatchEvent(new Event('scroll'));
    expect(fades()).toEqual([true, true]);
    expect(widths()).toEqual(['32px', '32px']);
  });

  it('fades at the right only while the row can still scroll that way', async () => {
    const { nav, fixture } = await setup();
    stubProperty(nav, 'clientWidth', 200);
    stubProperty(nav, 'scrollWidth', 600);
    stubProperty(nav, 'scrollLeft', 0);

    // The row's own scroll handler measures it again.
    nav.dispatchEvent(new Event('scroll'));
    fixture.detectChanges();
    expect(nav.classList.contains('more-right')).toBe(true);

    nav.scrollLeft = 400;
    nav.dispatchEvent(new Event('scroll'));
    fixture.detectChanges();
    expect(nav.classList.contains('more-right')).toBe(false);
    expect(nav.querySelectorAll('a')).toHaveLength(3);
  });
});
