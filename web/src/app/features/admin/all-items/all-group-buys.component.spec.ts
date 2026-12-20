import { TestBed } from '@angular/core/testing';
import { provideRouter, Router } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { LifecycleStatus } from '../../../core/api/gen/buygo/v1/common_pb';
import { GroupBuySchema } from '../../../core/api/gen/buygo/v1/groupbuy_pb';
import { GroupBuyService } from '../../../core/groupbuy/groupbuy.service';
import { formatDate } from '../../../shared/utils/local-time';
import { AllGroupBuysComponent, toGroupBuyRow } from './all-group-buys.component';

const created = new Date('2026-12-10T03:00:00Z');

function gb(overrides: Record<string, unknown> = {}) {
  return create(GroupBuySchema, {
    id: 'g1',
    status: LifecycleStatus.DRAFT,
    effectiveStatus: LifecycleStatus.DRAFT,
    settings: { title: '春酒團購' },
    creator: { id: 'u1', displayName: '主辦小華' },
    orderCount: 4,
    createdAt: timestampFromDate(created),
    ...overrides,
  });
}

describe('toGroupBuyRow', () => {
  it('shows a draft as 草稿 and an archived one as 已封存', () => {
    expect(toGroupBuyRow(gb()).statusLabel).toBe('草稿');
    expect(toGroupBuyRow(gb()).statusTone).toBe('neutral');
    const archived = gb({
      status: LifecycleStatus.ARCHIVED,
      effectiveStatus: LifecycleStatus.ARCHIVED,
    });
    expect(toGroupBuyRow(archived).statusLabel).toBe('已封存');
  });

  it('shows the effective status, so an open one past its deadline is 已截止', () => {
    const closed = gb({
      status: LifecycleStatus.OPEN,
      effectiveStatus: LifecycleStatus.CLOSED,
    });
    expect(toGroupBuyRow(closed).statusLabel).toBe('已截止');
    expect(toGroupBuyRow(gb({ effectiveStatus: LifecycleStatus.OPEN })).statusTone).toBe(
      'selected',
    );
  });

  it('takes the name, the order count, the creator and the date, and links to 管理', () => {
    const row = toGroupBuyRow(gb());
    expect(row).toMatchObject({
      id: 'g1',
      name: '春酒團購',
      creator: '主辦小華',
      count: 4,
      created: formatDate(created),
      link: ['/manage/g', 'g1'],
    });
  });

  it('shows a dash for a missing creator and a missing date', () => {
    const row = toGroupBuyRow(gb({ creator: undefined, createdAt: undefined }));
    expect(row.creator).toBe('—');
    expect(row.created).toBe('—');
  });
});

describe('AllGroupBuysComponent', () => {
  afterEach(() => {
    TestBed.resetTestingModule();
  });

  it('lists drafts and archived group buys from the sysadmin list with the query', async () => {
    const listAllGroupBuys = vi.fn<GroupBuyService['listAllGroupBuys']>(() =>
      Promise.resolve({
        groupBuys: [
          gb(),
          gb({
            id: 'g2',
            status: LifecycleStatus.ARCHIVED,
            effectiveStatus: LifecycleStatus.ARCHIVED,
            settings: { title: '舊團' },
          }),
        ],
        total: 2,
      }),
    );
    TestBed.configureTestingModule({
      providers: [
        provideRouter([{ path: '**', children: [] }]),
        { provide: GroupBuyService, useValue: { listAllGroupBuys } },
      ],
    });
    await TestBed.inject(Router).navigateByUrl('/admin/group-buys');
    const fixture = TestBed.createComponent(AllGroupBuysComponent);
    fixture.detectChanges();
    await fixture.whenStable();
    await new Promise((r) => setTimeout(r, 0));
    fixture.detectChanges();
    const el = fixture.nativeElement as HTMLElement;
    expect(listAllGroupBuys).toHaveBeenCalledWith('', 20, 0);
    expect(el.querySelector('h1')?.textContent).toBe('系統管理');
    expect(el.querySelector('[aria-current="page"]')?.textContent?.trim()).toBe('所有團購');
    const rows = el.querySelectorAll<HTMLAnchorElement>('[data-testid="item-row"]');
    expect(rows[0].textContent).toContain('草稿');
    expect(rows[1].textContent).toContain('已封存');
    expect(rows[0].getAttribute('href')).toBe('/manage/g/g1');
    expect(el.querySelector('input[type="search"]')?.getAttribute('placeholder')).toBe(
      '搜尋團購名稱',
    );
  });
});
