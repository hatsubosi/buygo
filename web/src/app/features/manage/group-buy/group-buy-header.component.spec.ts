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
  const nav = el.querySelector<HTMLElement>('nav[aria-label="團購管理"]') as HTMLElement;
  return { fixture, el, nav };
}

// How the row scrolls and fades is ui-tabs' own business (shared/ui/tabs/tabs.spec.ts).
describe('GroupBuyHeaderComponent tab bar', () => {
  it('lists the six tabs in order, with the one of this page current', async () => {
    const { nav } = await setup();
    const links = [...nav.querySelectorAll<HTMLElement>('a')];
    expect(links.map((a) => a.textContent?.trim())).toEqual([
      '到貨進度',
      '訂單',
      '付款',
      '商品',
      '費用與獲利',
      '設定',
    ]);
    expect(nav.querySelector('a[aria-current="page"]')?.textContent?.trim()).toBe('設定');
  });

  it('shows the pending payment count on 付款 only, and only above 0', async () => {
    const { nav, fixture } = await setup();
    const texts = () =>
      [...nav.querySelectorAll<HTMLElement>('a')].map((a) => a.textContent?.replace(/\s+/g, ''));
    expect(texts()).toEqual(['到貨進度', '訂單', '付款', '商品', '費用與獲利', '設定']);

    fixture.componentRef.setInput('pendingPayments', 3);
    fixture.detectChanges();
    expect(texts()).toEqual(['到貨進度', '訂單', '付款3待確認', '商品', '費用與獲利', '設定']);

    fixture.componentRef.setInput('pendingPayments', 0);
    fixture.detectChanges();
    expect(texts()).toEqual(['到貨進度', '訂單', '付款', '商品', '費用與獲利', '設定']);
  });

  it('heads the page with the way back, the name and the status', async () => {
    const { el } = await setup();
    expect(el.querySelector('a[href="/manage"]')?.textContent).toContain('我經營的');
    expect(el.querySelector('h1')?.textContent).toBe('冬季代購');
    expect(el.querySelector('ui-tag')?.textContent?.trim()).toBe('開放中');
  });
});
