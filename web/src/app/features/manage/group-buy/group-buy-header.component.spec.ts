import { Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { describe, expect, it } from 'vitest';
import { LifecycleStatus } from '../../../core/api/gen/buygo/v1/common_pb';
import { GroupBuySchema, GroupBuySettingsSchema } from '../../../core/api/gen/buygo/v1/groupbuy_pb';
import { GroupBuyHeaderComponent } from './group-buy-header.component';

@Component({ template: '' })
class BlankPageComponent {}

/** Replaces a layout property with a settable value, since jsdom has no layout. */
function stubProperty(
  el: HTMLElement,
  key: 'scrollLeft' | 'scrollWidth' | 'clientWidth',
  value: number,
) {
  let current = value;
  Object.defineProperty(el, key, {
    configurable: true,
    get: () => current,
    set: (v: number) => (current = v),
  });
}

function rect(left: number, width: number): DOMRect {
  return {
    left,
    right: left + width,
    top: 0,
    bottom: 44,
    width,
    height: 44,
    x: left,
    y: 0,
  } as DOMRect;
}

async function setup() {
  TestBed.configureTestingModule({
    providers: [provideRouter([{ path: 'manage/g/:id/:tab', component: BlankPageComponent }])],
  });
  const fixture = TestBed.createComponent(GroupBuyHeaderComponent);
  fixture.componentRef.setInput('id', 'g1');
  fixture.componentRef.setInput(
    'groupBuy',
    create(GroupBuySchema, {
      id: 'g1',
      status: LifecycleStatus.OPEN,
      effectiveStatus: LifecycleStatus.OPEN,
      settings: create(GroupBuySettingsSchema, { title: '冬季代購' }),
    }),
  );
  const router = TestBed.inject(Router);
  await router.navigateByUrl('/manage/g/g1/settings');
  fixture.detectChanges();
  await fixture.whenStable();
  fixture.detectChanges();
  const el = fixture.nativeElement as HTMLElement;
  const nav = el.querySelector<HTMLElement>('nav.tabs') as HTMLElement;
  return { fixture, el, nav };
}

describe('GroupBuyHeaderComponent tab bar', () => {
  it('lists the six tabs in order in a bar that scrolls sideways', async () => {
    const { nav } = await setup();
    expect(nav.classList.contains('overflow-x-auto')).toBe(true);
    const links = [...nav.querySelectorAll<HTMLElement>('a')];
    expect(links.map((a) => a.textContent?.trim())).toEqual([
      '到貨進度',
      '訂單',
      '付款',
      '商品',
      '費用與獲利',
      '設定',
    ]);
    expect(links.every((a) => a.classList.contains('whitespace-nowrap'))).toBe(true);
  });

  it('shows the pending payment count on 付款 only, and only above 0', async () => {
    const { nav, fixture } = await setup();
    const payments = () => [...nav.querySelectorAll<HTMLElement>('a')][2];
    expect(payments().querySelector('.count')).toBeNull();

    fixture.componentRef.setInput('pendingPayments', 3);
    fixture.detectChanges();
    expect(payments().textContent?.replace(/\s+/g, '')).toBe('付款3待確認');
    expect(nav.querySelectorAll('.count').length).toBe(1);

    fixture.componentRef.setInput('pendingPayments', 0);
    fixture.detectChanges();
    expect(nav.querySelector('.count')).toBeNull();
  });

  it('scrolls the active settings tab into view when it starts off-screen', async () => {
    const { el, nav, fixture } = await setup();
    const active = el.querySelector<HTMLElement>('a[aria-current="page"]');
    expect(active?.textContent?.trim()).toBe('設定');

    // Bar shows 0-200px; the last tab sits at 500-600px.
    stubProperty(nav, 'clientWidth', 200);
    stubProperty(nav, 'scrollWidth', 600);
    stubProperty(nav, 'scrollLeft', 0);
    nav.getBoundingClientRect = () => rect(0, 200);
    // The link moves left as the bar scrolls, like a real layout.
    (active as HTMLElement).getBoundingClientRect = () => rect(500 - nav.scrollLeft, 100);

    // Navigate away and back so the reveal runs again on NavigationEnd.
    await TestBed.inject(Router).navigateByUrl('/manage/g/g1/products');
    await TestBed.inject(Router).navigateByUrl('/manage/g/g1/settings');
    fixture.detectChanges();
    await fixture.whenStable();

    // Active link right edge (600) must land on the bar's right edge (200).
    expect(nav.scrollLeft).toBe(400);
  });

  it('shows the right fade only while the bar can still scroll right', async () => {
    const { el, nav, fixture } = await setup();
    stubProperty(nav, 'clientWidth', 200);
    stubProperty(nav, 'scrollWidth', 600);
    stubProperty(nav, 'scrollLeft', 0);

    // The bar's own scroll handler re-measures it.
    nav.dispatchEvent(new Event('scroll'));
    fixture.detectChanges();
    expect(nav.classList.contains('more-right')).toBe(true);

    nav.scrollLeft = 400;
    nav.dispatchEvent(new Event('scroll'));
    fixture.detectChanges();
    expect(nav.classList.contains('more-right')).toBe(false);
    expect(el.querySelectorAll('nav.tabs a').length).toBe(6);
  });
});
