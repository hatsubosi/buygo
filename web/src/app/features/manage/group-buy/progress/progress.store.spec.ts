import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { describe, expect, it } from 'vitest';
import { UserRefSchema } from '../../../../core/api/gen/buygo/v1/common_pb';
import {
  AllocationSchema,
  OrderItemStatus as S,
  SpecSummaryRowSchema,
  StatusQuantitySchema,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import {
  allocationNote,
  buildSelection,
  canEnd,
  canStart,
  carrySelection,
  changedSpecs,
  defaultFromTo,
  fromOptions,
  linesToSend,
  moveStops,
  nextAfter,
  peopleIn,
  overviewCards,
  prefill,
  rowName,
  rowsIn,
  summarise,
  toOptions,
} from './progress.store';

function row(
  specId: string,
  quantities: Partial<Record<S, number>>,
  o: { product?: string; spec?: string; isDefault?: boolean } = {},
) {
  return create(SpecSummaryRowSchema, {
    productId: `p-${o.product ?? 'HEATTECH'}`,
    productName: o.product ?? 'HEATTECH',
    specId,
    specName: o.spec ?? specId,
    isDefault: o.isDefault ?? false,
    quantities: Object.entries(quantities).map(([status, quantity]) =>
      create(StatusQuantitySchema, { status: Number(status) as S, quantity }),
    ),
  });
}

const ROWS = [
  row(
    'cookie',
    { [S.ARRIVED_DOMESTIC]: 12, [S.DELIVERED]: 8 },
    { product: '白色戀人', isDefault: true },
  ),
  row('s', { [S.ARRIVED_OVERSEAS]: 6 }),
  row('m', { [S.ORDERED]: 6, [S.ARRIVED_OVERSEAS]: 4 }),
  row('l', { [S.ARRIVED_OVERSEAS]: 3, [S.FAILED]: 1 }),
  row('gm', { [S.SHIPPED_OVERSEAS]: 8 }),
  row('mild', { [S.UNORDERED]: 8 }, { product: '無印良品', spec: '滋潤型 200ml' }),
];

describe('progress store', () => {
  it('filters rows by from status', () => {
    expect(rowsIn(ROWS, S.ARRIVED_OVERSEAS).map((r) => r.specId)).toEqual(['s', 'm', 'l']);
    expect(rowsIn(ROWS, S.UNORDERED).map((r) => r.specId)).toEqual(['mild']);
    expect(rowsIn(ROWS, S.ARRIVED_DOMESTIC).map((r) => r.specId)).toEqual(['cookie']);
  });

  it('prefills quantities', () => {
    const q = prefill(ROWS, S.ARRIVED_OVERSEAS);
    expect(Object.fromEntries(q)).toEqual({ s: 6, m: 4, l: 3 });
    const sel = buildSelection(ROWS, S.ARRIVED_OVERSEAS);
    expect([...sel.values()].every((s) => s.checked)).toBe(true);
    expect(sel.get('m')).toEqual({ checked: true, quantity: 4, max: 4 });
  });

  it('marks changed rows', () => {
    const sel = buildSelection(ROWS, S.ARRIVED_OVERSEAS);
    sel.set('m', { checked: true, quantity: 2, max: 4 });
    sel.set('l', { checked: false, quantity: 3, max: 3 });
    // Only a changed quantity marks a row; unticking does not.
    expect(changedSpecs(sel)).toEqual(new Set(['m']));
    sel.set('s', { checked: true, quantity: 0, max: 6 });
    expect(changedSpecs(sel)).toEqual(new Set(['m', 's']));
  });

  it('builds from and to options', () => {
    expect(fromOptions(ROWS)).toEqual([
      { status: S.UNORDERED, label: '未下單', count: 8 },
      { status: S.ORDERED, label: '下單完成', count: 6 },
      { status: S.ARRIVED_OVERSEAS, label: '海外抵達', count: 13 },
      { status: S.SHIPPED_OVERSEAS, label: '海外發送', count: 8 },
      { status: S.ARRIVED_DOMESTIC, label: '國內抵達', count: 12 },
    ]);
    expect(toOptions(S.UNORDERED).map((o) => o.label)).toEqual([
      '下單完成',
      '海外抵達',
      '海外發送',
      '國內抵達',
      '失敗',
    ]);
    expect(toOptions(S.SHIPPED_OVERSEAS).map((o) => o.label)).toEqual(['國內抵達', '失敗']);
    // 國內抵達 goes only to 失敗; 發送完成 is never offered (IT-13).
    expect(toOptions(S.ARRIVED_DOMESTIC).map((o) => o.status)).toEqual([S.FAILED]);
    for (const from of [
      S.UNORDERED,
      S.ORDERED,
      S.ARRIVED_OVERSEAS,
      S.SHIPPED_OVERSEAS,
      S.ARRIVED_DOMESTIC,
    ]) {
      expect(toOptions(from).some((o) => o.status === S.DELIVERED)).toBe(false);
    }
    // 發送完成 and 失敗 are never sources.
    expect(fromOptions([row('x', { [S.DELIVERED]: 3, [S.FAILED]: 2 })])).toEqual([]);
  });

  it('lays out the route a move is picked on, and what each stop can be', () => {
    const at = (q: Partial<Record<S, number>>) => (status: S) => q[status] ?? 0;
    const stops = moveStops(at({ [S.ORDERED]: 5, [S.ARRIVED_DOMESTIC]: 3, [S.DELIVERED]: 2 }));
    expect(stops.map((s) => `${s.label} ${s.count}`)).toEqual([
      '未下單 0',
      '下單完成 5',
      '海外抵達 0',
      '海外發送 0',
      '國內抵達 3',
      '發送完成 2',
    ]);
    // A start holds goods; 發送完成 never is one.
    expect(stops.filter(canStart).map((s) => s.label)).toEqual(['下單完成', '國內抵達']);
    // An end is later than the start and never 發送完成 (IT-13).
    expect(stops.filter((s) => canEnd(s, S.ORDERED)).map((s) => s.label)).toEqual([
      '海外抵達',
      '海外發送',
      '國內抵達',
    ]);
    expect(stops.filter((s) => canEnd(s, S.ARRIVED_DOMESTIC))).toEqual([]);
    expect(stops.filter((s) => canEnd(s, S.UNSPECIFIED))).toEqual([]);
  });

  it('goes to the next status unless told otherwise, and nowhere from 國內抵達', () => {
    expect(nextAfter(S.UNORDERED)).toBe(S.ORDERED);
    expect(nextAfter(S.SHIPPED_OVERSEAS)).toBe(S.ARRIVED_DOMESTIC);
    expect(nextAfter(S.ARRIVED_DOMESTIC)).toBe(S.UNSPECIFIED);
  });

  it('picks default from and to', () => {
    // The latest status with a quantity, 國內抵達 aside, and the next one.
    expect(defaultFromTo(ROWS)).toEqual({ from: S.SHIPPED_OVERSEAS, to: S.ARRIVED_DOMESTIC });
    expect(defaultFromTo([row('a', { [S.UNORDERED]: 2, [S.ORDERED]: 1 })])).toEqual({
      from: S.ORDERED,
      to: S.ARRIVED_OVERSEAS,
    });
    // Only 國內抵達 left: nothing to move (failures go spec by spec in the panel).
    expect(defaultFromTo([row('a', { [S.ARRIVED_DOMESTIC]: 2, [S.DELIVERED]: 1 })])).toBeNull();
    expect(defaultFromTo([row('a', { [S.DELIVERED]: 2 }), row('b', {})])).toBeNull();
    expect(defaultFromTo([])).toBeNull();
  });

  it('summarises selection', () => {
    const rows = rowsIn(ROWS, S.ARRIVED_OVERSEAS);
    const sel = buildSelection(ROWS, S.ARRIVED_OVERSEAS);
    sel.set('m', { checked: true, quantity: 2, max: 4 });
    sel.set('l', { checked: false, quantity: 3, max: 3 });
    const user = (id: string) => create(UserRefSchema, { id, displayName: id });
    const allocations = [
      create(AllocationSchema, { specId: 's', orderId: 'o1', user: user('a'), quantity: 4 }),
      create(AllocationSchema, { specId: 's', orderId: 'o2', user: user('b'), quantity: 2 }),
      create(AllocationSchema, { specId: 'm', orderId: 'o1', user: user('a'), quantity: 2 }),
      create(AllocationSchema, { specId: 'm', orderId: 'o3', user: user('c'), quantity: 0 }),
    ];
    // 2 specs; 6 + 2 move; 2 of m stay (an unticked row is not part of it);
    // orders o1 and o2 get goods, o3 is not reached.
    expect(summarise(rows, sel)).toEqual({ specs: 2, moved: 8, left: 2 });
    expect(peopleIn(allocations)).toBe(2);
    expect(linesToSend(rows, sel)).toEqual([
      { specId: 's', quantity: 6 },
      { specId: 'm', quantity: 2 },
    ]);
    sel.set('s', { checked: true, quantity: 0, max: 6 });
    sel.set('m', { checked: true, quantity: 0, max: 4 });
    expect(linesToSend(rows, sel)).toEqual([]);
    // Ticked rows at 0 send nothing and leave all of their goods.
    expect(summarise(rows, sel)).toEqual({ specs: 0, moved: 0, left: 10 });
  });

  it('carries edits over a re-read, resetting the spec that ran short', () => {
    const old = buildSelection(ROWS, S.ARRIVED_OVERSEAS);
    old.set('s', { checked: true, quantity: 2, max: 6 });
    old.set('m', { checked: false, quantity: 4, max: 4 });
    old.set('l', { checked: true, quantity: 1, max: 3 });
    // Now s has 5, m 4, l 2; the server said m ran short.
    const fresh = buildSelection(
      [
        row('s', { [S.ARRIVED_OVERSEAS]: 5 }),
        row('m', { [S.ARRIVED_OVERSEAS]: 4 }),
        row('l', { [S.ARRIVED_OVERSEAS]: 2 }),
        row('x', { [S.ARRIVED_OVERSEAS]: 7 }),
      ],
      S.ARRIVED_OVERSEAS,
    );
    expect(Object.fromEntries(carrySelection(fresh, old, 'm'))).toEqual({
      s: { checked: true, quantity: 2, max: 5 },
      m: { checked: true, quantity: 4, max: 4 },
      l: { checked: true, quantity: 1, max: 2 },
      x: { checked: true, quantity: 7, max: 7 },
    });
    old.set('l', { checked: true, quantity: 3, max: 3 });
    expect(carrySelection(fresh, old).get('l')).toEqual({ checked: true, quantity: 2, max: 2 });
  });

  it('names rows and sums the overview cards', () => {
    expect(rowName(ROWS[0])).toEqual({ product: '白色戀人', spec: '' });
    expect(rowName(ROWS[5])).toEqual({ product: '無印良品', spec: '滋潤型 200ml' });
    // 訂購總數 counts every status, failures included.
    expect(overviewCards(ROWS, 23)).toEqual({
      buyers: 23,
      ordered: 12 + 8 + 6 + 6 + 4 + 3 + 1 + 8 + 8,
      unordered: 8,
      domestic: 12,
    });
  });

  it('writes each allocation line', () => {
    const at = timestampFromDate(new Date('2026-10-02T02:21:00Z')); // 10:21 in Taipei
    const a = (quantity: number, itemQuantity: number, split = false) =>
      create(AllocationSchema, { quantity, itemQuantity, split, orderedAt: at });
    expect(allocationNote(a(2, 2))).toEqual({ text: '10/02 10:21 下單，訂 2 件', tone: 'plain' });
    expect(allocationNote(a(1, 2, true))).toEqual({
      text: '10/02 10:21 下單，訂 2 件，這次只到 1 件',
      tone: 'warn',
    });
    expect(allocationNote(a(0, 1))).toEqual({
      text: '10/02 10:21 下單，訂 1 件，還沒輪到',
      tone: 'muted',
    });
    // Failures run from the latest order back, and say so.
    expect(allocationNote(a(1, 2, true), true).text).toBe(
      '10/02 10:21 下單，訂 2 件，其中 1 件標記失敗',
    );
    expect(allocationNote(a(0, 1), true).text).toBe('10/02 10:21 下單，訂 1 件，不受影響');
  });
});
