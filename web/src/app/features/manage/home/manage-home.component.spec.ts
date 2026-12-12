import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { afterEach, describe, expect, it } from 'vitest';

import { UserRole } from '../../../core/api/gen/buygo/v1/user_pb';
import { AuthService } from '../../../core/auth/auth.service';
import { EventService } from '../../../core/event/event.service';
import { GroupBuyService } from '../../../core/groupbuy/groupbuy.service';
import { ManageHomeComponent } from './manage-home.component';

async function setup() {
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: AuthService, useValue: { user: () => ({ id: 'u1', role: UserRole.ORGANIZER }) } },
      {
        provide: GroupBuyService,
        useValue: {
          managerGroupBuys: signal([]),
          managerTotal: signal(0),
          loadManagerGroupBuys: () => Promise.resolve(),
          clearManagerGroupBuys: () => undefined,
        },
      },
      {
        provide: EventService,
        useValue: {
          managerEvents: signal([]),
          managerTotal: signal(0),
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
    expect(primary[0].closest('.head')).not.toBeNull();
  });

  it('makes the 開新團購 and 開新活動 in the empty states secondary', async () => {
    const root = await setup();
    const inEmpty = Array.from(root.querySelectorAll('ui-empty a[uiButton], ui-empty a'));
    expect(inEmpty.map((b) => b.textContent?.trim())).toEqual(['開新團購', '開新活動']);
    for (const b of inEmpty) expect(b.classList).toContain('ui-btn--secondary');
  });
});
