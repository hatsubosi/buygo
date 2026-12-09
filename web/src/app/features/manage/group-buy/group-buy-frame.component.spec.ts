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
import { ManagerService } from '../../../core/manager/manager.service';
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
  const manager = {
    groupBuy: shown.asReadonly(),
    pendingPaymentCount: pending.asReadonly(),
    openGroupBuy: vi.fn().mockResolvedValue(undefined),
    closeGroupBuy: vi.fn(),
  };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([
        {
          path: 'manage/g/:id',
          component: GroupBuyFrameComponent,
          children: [{ path: ':tab', component: TabPageComponent }],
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
  return { fixture, el: fixture.nativeElement as HTMLElement, manager, shown, pending, go };
}

describe('GroupBuyFrameComponent', () => {
  it('reads the group buy of the URL and shows its head above the tab page', async () => {
    const t = await setup();
    await t.go('/manage/g/g1/settings');
    expect(t.manager.openGroupBuy).toHaveBeenCalledWith('g1');
    expect(t.el.querySelector('app-group-buy-header')).toBeNull();
    expect(t.el.querySelector('ui-skeleton')).not.toBeNull();
    expect(t.el.querySelector('.tab-page')).not.toBeNull();

    t.shown.set(gb('g1', '冬季代購'));
    t.pending.set(2);
    t.fixture.detectChanges();
    expect(t.el.querySelector('ui-skeleton')).toBeNull();
    expect(t.el.querySelector('h1')?.textContent).toBe('冬季代購');
    expect(t.el.querySelector('nav.tabs .count')?.textContent).toContain('2');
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
    expect(t.el.querySelector('app-group-buy-header')).toBeNull();
    expect(t.el.querySelector('ui-skeleton')).not.toBeNull();
  });

  it('shows no skeleton when opening the group buy failed', async () => {
    const t = await setup();
    t.manager.openGroupBuy.mockRejectedValueOnce(new Error('boom'));
    await t.go('/manage/g/g1/settings');
    expect(t.el.querySelector('ui-skeleton')).toBeNull();
    expect(t.el.querySelector('app-group-buy-header')).toBeNull();
  });

  it('forgets the group buy when management is left', async () => {
    const t = await setup();
    await t.go('/manage/g/g1/settings');
    await t.go('/elsewhere');
    expect(t.manager.closeGroupBuy).toHaveBeenCalled();
  });
});
