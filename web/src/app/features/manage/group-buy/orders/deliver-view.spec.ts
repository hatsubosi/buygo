import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { describe, expect, it } from 'vitest';
import { UserRefSchema } from '../../../../core/api/gen/buygo/v1/common_pb';
import {
  OrderItemSchema,
  OrderItemStatus as S,
  OrderSchema,
  PickupSchema,
  PickupType,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import {
  defaultSelection,
  deliverRows,
  nextLine,
  nextOrder,
  pickupDetail,
  recipientText,
  selectedIds,
  tickedPieces,
  withoutOverseas,
} from './deliver-view';

const item = (id: string, quantity: number, status: S) =>
  create(OrderItemSchema, { id, quantity, status, productName: id });

const order = (id: string, minute: number, items = [item('a', 1, S.ARRIVED_DOMESTIC)], name = id) =>
  create(OrderSchema, {
    id,
    items,
    user: create(UserRefSchema, { id: `u-${id}`, displayName: name }),
    createdAt: timestampFromDate(new Date(Date.UTC(2026, 10, 1, 0, minute))),
  });

const MIXED = order('o', 0, [
  item('dom', 2, S.ARRIVED_DOMESTIC),
  item('ord', 1, S.ORDERED),
  item('ovs', 3, S.ARRIVED_OVERSEAS),
  item('shp', 1, S.SHIPPED_OVERSEAS),
  item('un', 1, S.UNORDERED),
  item('fail', 1, S.FAILED),
  item('done', 1, S.DELIVERED),
]);

describe('deliverRows', () => {
  it('lists items not delivered yet and makes only the ones in Taiwan checkable while 海外交付 is off', () => {
    const rows = deliverRows(MIXED, false);
    expect(rows.map((r) => r.item.id)).toEqual(['dom', 'ord', 'ovs', 'shp']);
    expect(rows.map((r) => r.checkable)).toEqual([true, false, false, false]);
    expect(rows[1].note).toBe('還沒到台灣，現在不能交給他');
    expect(rows[0].note).toBe('');
  });

  it('makes the overseas ones checkable with 海外交付, never unordered, failed or delivered', () => {
    const rows = deliverRows(MIXED, true);
    expect(rows.map((r) => r.checkable)).toEqual([true, true, true, true]);
    expect(rows[1].note).toBe('海外交付');
    expect(rows.some((r) => ['un', 'fail', 'done'].includes(r.item.id))).toBe(false);
  });
});

describe('deliverRows order', () => {
  const MIX = order('m', 0, [
    item('ovs', 1, S.ARRIVED_OVERSEAS),
    item('dom1', 1, S.ARRIVED_DOMESTIC),
    item('shp', 1, S.SHIPPED_OVERSEAS),
    item('dom2', 1, S.ARRIVED_DOMESTIC),
  ]);

  it('lists the items that can be handed over now first, keeping the order inside each group', () => {
    expect(deliverRows(MIX, false).map((r) => r.item.id)).toEqual(['dom1', 'dom2', 'ovs', 'shp']);
  });

  it('puts everything in the original order when 海外交付 makes all of them handable', () => {
    expect(deliverRows(MIX, true).map((r) => r.item.id)).toEqual(['ovs', 'dom1', 'shp', 'dom2']);
  });
});

describe('selection', () => {
  it('starts with the items in Taiwan ticked', () => {
    expect([...defaultSelection(MIXED)]).toEqual(['dom']);
  });

  it('drops overseas ticks when 海外交付 goes off', () => {
    expect([...withoutOverseas(MIXED, new Set(['dom', 'ovs']))]).toEqual(['dom']);
  });

  it('sends only ticked, checkable items and counts their pieces', () => {
    const ticked = new Set(['dom', 'ovs', 'un']);
    expect(selectedIds(MIXED, ticked, false)).toEqual(['dom']);
    expect(tickedPieces(MIXED, ticked, false)).toBe(2);
    expect(selectedIds(MIXED, ticked, true)).toEqual(['dom', 'ovs']);
    expect(tickedPieces(MIXED, ticked, true)).toBe(5);
    expect(selectedIds(MIXED, new Set(), true)).toEqual([]);
    expect(tickedPieces(MIXED, new Set(), true)).toBe(0);
  });
});

describe('nextOrder', () => {
  const list = [order('a', 1), order('b', 2), order('c', 3)];

  it('takes the first order after the current one in the list', () => {
    expect(nextOrder(list, order('a', 1))?.id).toBe('b');
    expect(nextOrder(list, order('b', 2))?.id).toBe('c');
  });

  it('takes the first one created later when the current one left the list', () => {
    expect(nextOrder(list, order('x', 2))?.id).toBe('c');
    expect(nextOrder(list, order('x', 0))?.id).toBe('a');
  });

  it('goes back to the oldest order when nobody comes later', () => {
    expect(nextOrder(list, order('c', 3))?.id).toBe('a');
    expect(nextOrder(list, order('x', 9))?.id).toBe('a');
  });

  it('never names the current order itself', () => {
    expect(nextOrder([order('a', 1)], order('a', 1))).toBeUndefined();
    expect(nextOrder([], order('x', 9))).toBeUndefined();
  });

  it('breaks a created_at tie by ID', () => {
    const tied = [order('b', 5), order('d', 5)];
    expect(nextOrder(tied, order('c', 5))?.id).toBe('d');
  });

  it('takes the first of the list when there is no current order', () => {
    expect(nextOrder(list, null)?.id).toBe('a');
    expect(nextOrder([], null)).toBeUndefined();
  });
});

describe('texts', () => {
  it('previews the next person with their pieces in Taiwan', () => {
    const next = order('b', 2, [item('x', 1, S.ARRIVED_DOMESTIC), item('y', 4, S.ORDERED)], 'Mia');
    expect(nextLine(next)).toBe('下一位：Mia（1 件已到國內）');
    expect(nextLine(undefined)).toBe('');
  });

  it('describes the pickup and the recipient', () => {
    const store = create(OrderSchema, {
      pickup: create(PickupSchema, {
        type: PickupType.STORE,
        storeBrand: '7-ELEVEN',
        storeName: '松江門市',
        recipientName: '王小明',
        recipientPhone: '0912-345-678',
      }),
    });
    expect(pickupDetail(store)).toBe('店到店・7-ELEVEN 松江門市');
    expect(recipientText(store)).toBe('王小明・0912-345-678');
    const self = create(OrderSchema, { pickup: create(PickupSchema, { type: PickupType.SELF }) });
    expect(pickupDetail(self)).toBe('自取');
    expect(recipientText(self)).toBe('');
    expect(pickupDetail(create(OrderSchema))).toBe('還沒選取貨方式');
    const cleared = create(OrderSchema, {
      pickup: create(PickupSchema, { type: PickupType.HOME }),
    });
    expect(pickupDetail(cleared)).toBe('宅配');
    expect(recipientText(cleared)).toBe('收件資料已清掉（封存滿 90 天）');
  });
});
