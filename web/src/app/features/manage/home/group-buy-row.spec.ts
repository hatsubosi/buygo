import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { describe, expect, it } from 'vitest';
import { LifecycleStatus } from '../../../core/api/gen/buygo/v1/common_pb';
import {
  GroupBuySchema,
  GroupBuySettingsSchema,
  ManagerGroupBuySchema,
} from '../../../core/api/gen/buygo/v1/groupbuy_pb';
import { deadlineText, toGroupBuyRow } from './group-buy-row';

const now = new Date('2026-11-15T00:00:00Z');

function item(over: {
  status?: LifecycleStatus;
  isCreator?: boolean;
  deadline?: Date;
  pending?: number;
  deliverable?: number;
}) {
  return create(ManagerGroupBuySchema, {
    groupBuy: create(GroupBuySchema, {
      id: 'g1',
      effectiveStatus: over.status ?? LifecycleStatus.OPEN,
      isCreator: over.isCreator ?? true,
      settings: create(GroupBuySettingsSchema, {
        title: '冬季代購',
        deadline: over.deadline ? timestampFromDate(over.deadline) : undefined,
      }),
    }),
    orderCount: 14,
    itemQuantity: 59,
    pendingPaymentCount: over.pending ?? 0,
    deliverableOrderCount: over.deliverable ?? 0,
  });
}

describe('toGroupBuyRow', () => {
  it('says 沒有 when nothing is waiting', () => {
    const row = toGroupBuyRow(item({}), now);
    expect(row.pending).toEqual([{ text: '沒有', tone: 'neutral' }]);
    expect(row.orders).toBe('14 人 · 59 件');
  });

  it('lists only the pending counts that are above zero', () => {
    expect(toGroupBuyRow(item({ pending: 3 }), now).pending.map((p) => p.text)).toEqual([
      '3 筆付款待確認',
    ]);
    expect(
      toGroupBuyRow(item({ pending: 3, deliverable: 9 }), now).pending.map((p) => p.text),
    ).toEqual(['3 筆付款待確認', '9 人有貨可出']);
  });

  it('uses the effective status and tells creator from co-manager', () => {
    const closed = toGroupBuyRow(item({ status: LifecycleStatus.CLOSED, isCreator: false }), now);
    expect(closed.statusLabel).toBe('已截止');
    expect(closed.statusTone).toBe('sunken');
    expect(closed.identity).toBe('管理員');
    expect(toGroupBuyRow(item({}), now).identity).toBe('創建者');
  });
});

describe('deadlineText', () => {
  const deadline = new Date('2026-11-30T15:59:00Z');
  it('counts the days left only while open', () => {
    expect(deadlineText('開放中', deadline, now)).toBe('還有 15 天 · 11/30（一）23:59 截止');
    expect(deadlineText('已截止', deadline, now)).toBe('11/30（一）23:59 截止');
  });
  it('counts hours in the last day and handles no deadline', () => {
    expect(deadlineText('開放中', new Date('2026-11-15T05:30:00Z'), now)).toContain('還有 6 小時');
    expect(deadlineText('草稿', undefined, now)).toBe('沒有截止時間');
  });
});
