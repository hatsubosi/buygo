import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { LifecycleStatus } from '../../../core/api/gen/buygo/v1/common_pb';
import { EventSchema } from '../../../core/api/gen/buygo/v1/event_pb';
import { EventService } from '../../../core/event/event.service';
import { formatDate } from '../../../shared/utils/local-time';
import { AllEventsComponent, toEventRow } from './all-events.component';

const created = new Date('2026-12-10T03:00:00Z');

function ev(overrides: Record<string, unknown> = {}) {
  return create(EventSchema, {
    id: 'e1',
    status: LifecycleStatus.DRAFT,
    effectiveStatus: LifecycleStatus.DRAFT,
    settings: { title: '春酒派對' },
    creator: { id: 'u1', displayName: '主辦小華' },
    registrationCount: 9,
    createdAt: timestampFromDate(created),
    ...overrides,
  });
}

describe('toEventRow', () => {
  it('shows a draft as 草稿 and an archived event as 已封存', () => {
    expect(toEventRow(ev()).statusLabel).toBe('草稿');
    const archived = ev({
      status: LifecycleStatus.ARCHIVED,
      effectiveStatus: LifecycleStatus.ARCHIVED,
    });
    expect(toEventRow(archived).statusLabel).toBe('已封存');
  });

  it('takes the name, the registration count, the creator and the date, and links to 管理', () => {
    const row = toEventRow(ev());
    expect(row).toMatchObject({
      id: 'e1',
      name: '春酒派對',
      creator: '主辦小華',
      count: 9,
      created: formatDate(created),
      link: ['/manage/e', 'e1'],
    });
  });

  it('shows a dash for a missing creator and a missing date', () => {
    const row = toEventRow(ev({ creator: undefined, createdAt: undefined }));
    expect(row.creator).toBe('—');
    expect(row.created).toBe('—');
  });
});

describe('AllEventsComponent', () => {
  afterEach(() => {
    TestBed.resetTestingModule();
  });

  it('lists drafts and archived events from the sysadmin list with the query', async () => {
    const listAllEvents = vi.fn<EventService['listAllEvents']>(() =>
      Promise.resolve({
        events: [
          ev(),
          ev({
            id: 'e2',
            status: LifecycleStatus.ARCHIVED,
            effectiveStatus: LifecycleStatus.ARCHIVED,
            settings: { title: '舊活動' },
          }),
        ],
        total: 2,
      }),
    );
    TestBed.configureTestingModule({
      providers: [
        provideRouter([{ path: '**', children: [] }]),
        { provide: EventService, useValue: { listAllEvents } },
      ],
    });
    await TestBed.inject(Router).navigateByUrl('/admin/events');
    const fixture = TestBed.createComponent(AllEventsComponent);
    fixture.detectChanges();
    await fixture.whenStable();
    await new Promise((r) => setTimeout(r, 0));
    fixture.detectChanges();
    const el = fixture.nativeElement as HTMLElement;
    expect(listAllEvents).toHaveBeenCalledWith('', 20, 0);
    expect(el.querySelector('[aria-current="page"]')?.textContent?.trim()).toBe('所有活動');
    const rows = el.querySelectorAll<HTMLAnchorElement>('[data-testid="item-row"]');
    expect(rows[0].textContent).toContain('草稿');
    expect(rows[1].textContent).toContain('已封存');
    expect(rows[1].getAttribute('href')).toBe('/manage/e/e2');
    expect(el.querySelector('input[type="search"]')?.getAttribute('placeholder')).toBe(
      '搜尋活動名稱',
    );
  });
});
