import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter, Router, RouterOutlet } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { describe, expect, it, vi } from 'vitest';
import {
  GroupBuySchema,
  GroupBuySettingsSchema,
  type GroupBuy,
} from '../../../core/api/gen/buygo/v1/groupbuy_pb';
import type { FrameFailure } from '../../../shared/utils/frame-failure';
import { ManagerService } from '../../../core/manager/manager.service';
import { SUB_PAGE_DATA_KEY } from '../sub-page';
import { GroupBuyFrameComponent } from './group-buy-frame.component';

@Component({ template: '<p class="tab-page">tab page</p>' })
class TabPageComponent {}

@Component({ imports: [RouterOutlet], template: '<router-outlet />' })
class HostComponent {}

function gb(id: string, title: string) {
  return create(GroupBuySchema, { id, settings: create(GroupBuySettingsSchema, { title }) });
}

async function setup() {
  const shown = signal<GroupBuy | null>(null);
  const pending = signal<number | null>(null);
  const proposals = signal<number | null>(null);
  const failure = signal<FrameFailure>('');
  const manager = {
    frameFailure: failure.asReadonly(),
    groupBuy: shown.asReadonly(),
    pendingPaymentCount: pending.asReadonly(),
    pendingProposalCount: proposals.asReadonly(),
    openGroupBuy: vi.fn().mockResolvedValue(undefined),
    closeGroupBuy: vi.fn(),
  };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([
        {
          path: 'manage/g/:id',
          component: GroupBuyFrameComponent,
          children: [
            { path: ':tab', component: TabPageComponent },
            {
              path: 'progress/batch',
              component: TabPageComponent,
              data: { [SUB_PAGE_DATA_KEY]: true },
            },
          ],
        },
        { path: 'elsewhere', component: TabPageComponent },
      ]),
      { provide: ManagerService, useValue: manager },
    ],
  });
  const fixture = TestBed.createComponent(HostComponent);
  const router = TestBed.inject(Router);
  const go = async (url: string) => {
    await router.navigateByUrl(url);
    fixture.detectChanges();
    await fixture.whenStable();
    fixture.detectChanges();
  };
  return {
    fixture,
    el: fixture.nativeElement as HTMLElement,
    manager,
    shown,
    pending,
    proposals,
    failure,
    go,
  };
}

describe('GroupBuyFrameComponent', () => {
  it('reads the group buy of the URL and shows its head above the tab page', async () => {
    const t = await setup();
    await t.go('/manage/g/g1/settings');
    expect(t.manager.openGroupBuy).toHaveBeenCalledWith('g1');
    // The way back and the tabs are there before the name is.
    expect(t.el.querySelector('h1')).toBeNull();
    expect(t.el.querySelector('ui-tag')).toBeNull();
    expect(t.el.querySelector('a[href="/manage"]')?.textContent).toContain('我經營的');
    expect(t.el.querySelectorAll('nav[aria-label="團購管理"] a').length).toBe(6);
    expect(t.el.querySelector('.tab-page')).not.toBeNull();

    t.shown.set(gb('g1', '冬季代購'));
    t.pending.set(2);
    t.fixture.detectChanges();
    expect(t.el.querySelector('h1')?.textContent).toBe('冬季代購');
    expect(t.el.querySelector('nav[aria-label="團購管理"]')?.textContent).toContain('2 待確認');
    // The head comes first, the tab page after it.
    const head = t.el.querySelector('app-group-buy-header') as Element;
    const page = t.el.querySelector('.tab-page') as Element;
    expect(head.compareDocumentPosition(page) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
  });

  it('never shows another group buy, and reads the next one on a new URL', async () => {
    const t = await setup();
    await t.go('/manage/g/g1/settings');
    t.shown.set(gb('g1', '冬季代購'));
    await t.go('/manage/g/g2/products');
    expect(t.manager.openGroupBuy).toHaveBeenLastCalledWith('g2');
    expect(t.el.querySelector('h1')).toBeNull();
    expect(t.el.querySelector('nav[aria-label="團購管理"] a')?.getAttribute('href')).toBe(
      '/manage/g/g2/progress',
    );
  });

  it('keeps the way back and the tabs when the group buy cannot be read', async () => {
    const t = await setup();
    await t.go('/manage/g/g1/orders');
    t.failure.set('failed');
    t.fixture.detectChanges();
    expect(t.el.querySelector('a[href="/manage"]')).not.toBeNull();
    expect(t.el.querySelectorAll('nav[aria-label="團購管理"] a').length).toBe(6);
    expect(t.el.querySelector('h1')).toBeNull();
  });

  it('leaves only the link to 我經營的 when there is no such group buy', async () => {
    const t = await setup();
    await t.go('/manage/g/g1/orders');
    t.failure.set('missing');
    t.fixture.detectChanges();
    expect(t.el.querySelector('a[href="/manage"]')?.textContent).toContain('我經營的');
    expect(t.el.querySelector('nav')).toBeNull();
    expect(t.el.querySelector('h1')).toBeNull();
    expect(t.el.querySelector('ui-tag')).toBeNull();
  });

  it('marks the head of a sub-page, which phones hide', async () => {
    const t = await setup();
    await t.go('/manage/g/g1/progress');
    expect(t.el.querySelector('.frame--sub')).toBeNull();
    await t.go('/manage/g/g1/progress/batch');
    expect(t.el.querySelector('.frame--sub app-group-buy-header')).not.toBeNull();
    // Not there: the head's 我經營的 is the only way back, on phones too.
    t.failure.set('missing');
    t.fixture.detectChanges();
    expect(t.el.querySelector('.frame--sub')).toBeNull();
    t.failure.set('');
    await t.go('/manage/g/g1/progress');
    expect(t.el.querySelector('.frame--sub')).toBeNull();
  });

  it('forgets the group buy when management is left', async () => {
    const t = await setup();
    await t.go('/manage/g/g1/settings');
    await t.go('/elsewhere');
    expect(t.manager.closeGroupBuy).toHaveBeenCalled();
  });

  it('marks the 商品 tab with the proposals waiting for review', async () => {
    const t = await setup();
    await t.go('/manage/g/g1/products');
    t.shown.set(gb('g1', '冬季代購'));
    const tab = () => t.el.querySelector('a[href="/manage/g/g1/products"]')?.textContent;
    t.proposals.set(0);
    t.fixture.detectChanges();
    expect(tab()).not.toContain('待審核');
    t.proposals.set(3);
    t.fixture.detectChanges();
    expect(tab()).toContain('3 待審核');
  });
});
