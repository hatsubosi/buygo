import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { describe, expect, it } from 'vitest';
import { LifecycleStatus } from '../../../core/api/gen/buygo/v1/common_pb';
import { ManagerEventSchema } from '../../../core/api/gen/buygo/v1/event_pb';
import { toEventRow } from './event-row';

const now = new Date('2026-12-16T04:00:00Z');

describe('toEventRow', () => {
  it('shows registrations and what waits: payments and items below their minimum', () => {
    const row = toEventRow(
      create(ManagerEventSchema, {
        event: {
          id: 'e1',
          isCreator: true,
          effectiveStatus: LifecycleStatus.OPEN,
          settings: {
            title: '12/20 桌遊聚會',
            registrationDeadline: timestampFromDate(new Date('2026-12-18T15:59:00Z')),
          },
        },
        registrationCount: 11,
        pendingPaymentCount: 2,
        itemsBelowMinimum: ['紀念骰子'],
      }),
      now,
    );
    expect(row).toMatchObject({
      id: 'e1',
      name: '12/20 桌遊聚會',
      statusLabel: '開放中',
      identity: '創建者',
      registrations: '11 筆',
    });
    expect(row.deadlineText).toContain('12/18（五）23:59 截止報名');
    expect(row.pending.map((p) => p.text)).toEqual(['2 筆付款待確認', '紀念骰子未達下限']);
  });

  it('says 沒有 when nothing waits', () => {
    const row = toEventRow(create(ManagerEventSchema, { event: { id: 'e2' } }), now);
    expect(row.identity).toBe('管理員');
    expect(row.pending.map((p) => p.text)).toEqual(['沒有']);
    expect(row.deadlineText).toBe('沒有報名截止時間');
  });
});
