import { signal } from '@angular/core';
import { create } from '@bufbuild/protobuf';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { afterEach, describe, expect, it } from 'vitest';

import { LifecycleStatus } from '../../../core/api/gen/buygo/v1/common_pb';
import { type ManagerEvent, ManagerEventSchema } from '../../../core/api/gen/buygo/v1/event_pb';
import {
  type ManagerGroupBuy,
  ManagerGroupBuySchema,
} from '../../../core/api/gen/buygo/v1/groupbuy_pb';
import { UserRole } from '../../../core/api/gen/buygo/v1/user_pb';
import { AuthService } from '../../../core/auth/auth.service';
import { EventService } from '../../../core/event/event.service';
import { GroupBuyService } from '../../../core/groupbuy/groupbuy.service';
import { ManageHomeComponent } from './manage-home.component';

async function setup(groupBuys: ManagerGroupBuy[] = [], events: ManagerEvent[] = []) {
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: AuthService, useValue: { user: () => ({ id: 'u1', role: UserRole.ORGANIZER }) } },
      {
        provide: GroupBuyService,
        useValue: {
          managerGroupBuys: signal(groupBuys),
          managerTotal: signal(groupBuys.length),
          loadManagerGroupBuys: () => Promise.resolve(),
          clearManagerGroupBuys: () => undefined,
        },
      },
      {
        provide: EventService,
        useValue: {
          managerEvents: signal(events),
          managerTotal: signal(events.length),
          loadManagerEvents: () => Promise.resolve(),
          clearManagerEvents: () => undefined,
        },
      },
    ],
  });
  const fixture = TestBed.createComponent(ManageHomeComponent);
  fixture.detectChanges();
  await fixture.whenStable();
  fixture.detectChanges();
  return fixture.nativeElement as HTMLElement;
}

describe('ManageHomeComponent', () => {
  afterEach(() => TestBed.resetTestingModule());

  it('has one primary button on an empty page: the header 開新團購', async () => {
    const root = await setup();
    const primary = Array.from(root.querySelectorAll('.ui-btn--primary'));
    expect(primary.map((b) => b.textContent?.trim())).toEqual(['開新團購']);
    expect(primary[0].closest('ui-page-header')).not.toBeNull();
    expect(root.querySelector('h1')?.textContent).toBe('我經營的');
  });

  it('makes the 開新團購 and 開新活動 in the empty states secondary', async () => {
    const root = await setup();
    const inEmpty = Array.from(root.querySelectorAll('ui-empty a[uiButton], ui-empty a'));
    expect(inEmpty.map((b) => b.textContent?.trim())).toEqual(['開新團購', '開新活動']);
    for (const b of inEmpty) expect(b.classList).toContain('ui-btn--secondary');
  });

  it('lists each group buy as one row that opens its management, with what waits under the name', async () => {
    const root = await setup([
      create(ManagerGroupBuySchema, {
        groupBuy: {
          id: 'g1',
          isCreator: true,
          effectiveStatus: LifecycleStatus.OPEN,
          settings: { title: '日本零食團購' },
        },
        orderCount: 3,
        itemQuantity: 10,
        pendingPaymentCount: 2,
        deliverableOrderCount: 1,
      }),
      create(ManagerGroupBuySchema, {
        groupBuy: {
          id: 'g2',
          effectiveStatus: LifecycleStatus.CLOSED,
          settings: { title: '韓國美妝' },
        },
      }),
    ]);
    const rows = Array.from(root.querySelectorAll('[data-testid="group-buy-card"]'));
    expect(rows).toHaveLength(2);
    const [first, second] = rows.map((r) => r.querySelector('a') as HTMLAnchorElement);
    // The row is the link: no button inside it.
    expect(first.getAttribute('href')).toBe('/manage/g/g1/settings');
    expect(first.querySelector('button, a')).toBeNull();
    expect(first.textContent).toContain('日本零食團購');
    expect(first.textContent).toContain('沒有截止時間');
    expect(first.textContent).toContain('創建者，訂單 3 人 · 10 件');
    const tags = (a: Element) =>
      Array.from(a.querySelectorAll('ui-tag'), (t) => t.textContent?.trim());
    expect(tags(first)).toEqual(['2 筆付款待確認', '1 人有貨可出', '開放中']);
    // Nothing waits: only the status is left, at the end of the row.
    expect(second.textContent).toContain('管理員，訂單 0 人 · 0 件');
    expect(tags(second)).toEqual(['已截止']);
    expect(second.querySelector('ui-tag')?.hasAttribute('uiRowEnd')).toBe(true);
  });

  it('lists each event as one row that opens its management', async () => {
    const root = await setup(
      [],
      [
        create(ManagerEventSchema, {
          event: {
            id: 'e1',
            isCreator: true,
            effectiveStatus: LifecycleStatus.OPEN,
            settings: { title: '桌遊聚會' },
          },
          registrationCount: 11,
          pendingPaymentCount: 1,
          itemsBelowMinimum: ['晚餐'],
        }),
      ],
    );
    const row = root.querySelector('[data-testid="event-card"] a') as HTMLAnchorElement;
    expect(row.getAttribute('href')).toBe('/manage/e/e1');
    expect(row.textContent).toContain('桌遊聚會');
    expect(row.textContent).toContain('沒有報名截止時間');
    expect(row.textContent).toContain('創建者，報名 11 筆');
    expect(Array.from(row.querySelectorAll('ui-tag'), (t) => t.textContent?.trim())).toEqual([
      '1 筆付款待確認',
      '晚餐未達下限',
      '開放中',
    ]);
  });
});
