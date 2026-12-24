import { timestampDate } from '@bufbuild/protobuf/wkt';
import {
  type Allocation,
  OrderItemStatus as S,
  type SpecSummaryRow,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import type { UiStation } from '../../../../shared/ui/stations/stations';
import { formatShortDate, formatTime } from '../../../../shared/utils/local-time';

/**
 * Pure logic of 到貨進度 and 整批推進: which statuses can be
 * moved from and to, the rows and quantities of a selection, and its summary.
 * Screens hold the state in signals and call these.
 */

export const STATUS_LABELS: Record<S, string> = {
  [S.UNSPECIFIED]: '',
  [S.UNORDERED]: '未下單',
  [S.ORDERED]: '下單完成',
  [S.ARRIVED_OVERSEAS]: '海外抵達',
  [S.SHIPPED_OVERSEAS]: '海外發送',
  [S.ARRIVED_DOMESTIC]: '國內抵達',
  [S.DELIVERED]: '發送完成',
  [S.FAILED]: '失敗',
};

/** Every status in order, for the overview table's columns. */
export const ALL_STATUSES = [
  S.UNORDERED,
  S.ORDERED,
  S.ARRIVED_OVERSEAS,
  S.SHIPPED_OVERSEAS,
  S.ARRIVED_DOMESTIC,
  S.DELIVERED,
  S.FAILED,
] as const;

/** The stops goods pass on their way, in order; 未下單 and 失敗 are no stop. */
export const STOPS = [
  S.ORDERED,
  S.ARRIVED_OVERSEAS,
  S.SHIPPED_OVERSEAS,
  S.ARRIVED_DOMESTIC,
  S.DELIVERED,
] as const;

export const STOP_NAMES = STOPS.map((status) => STATUS_LABELS[status]);

/** The five cells of one row (ui-stations): the pieces at each stop, 國內抵達 marked. */
export function stationsOf(quantityAt: (status: S) => number): UiStation[] {
  return STOPS.map((status) => ({
    name: STATUS_LABELS[status],
    count: quantityAt(status),
    ready: status === S.ARRIVED_DOMESTIC,
  }));
}

/** Statuses goods can be moved or failed from; 發送完成 and 失敗 never are. */
const SOURCES = [
  S.UNORDERED,
  S.ORDERED,
  S.ARRIVED_OVERSEAS,
  S.SHIPPED_OVERSEAS,
  S.ARRIVED_DOMESTIC,
] as const;

export interface StatusOption {
  status: S;
  label: string;
}

export interface FromOption extends StatusOption {
  /** Items of every spec in this status. */
  count: number;
}

/** One row's state on the batch page or in the single-spec panel. */
export interface LineState {
  checked: boolean;
  quantity: number;
  /** The spec's quantity in the source status: the input's upper bound. */
  max: number;
}

export type Selection = Map<string, LineState>;

export interface SelectionSummary {
  specs: number;
  moved: number;
  left: number;
}

/** The spec's quantity in one status (0 when it has none). */
export function quantityIn(row: SpecSummaryRow, status: S): number {
  return row.quantities.find((q) => q.status === status)?.quantity ?? 0;
}

/** The spec's quantity over every status, failures included. */
export function totalOf(row: SpecSummaryRow): number {
  return row.quantities.reduce((sum, q) => sum + q.quantity, 0);
}

/**
 * The rows that move one spec at a time: a piece of a bundle moves only with
 * its whole bundle (BD-37).
 */
export function perSpec(rows: readonly SpecSummaryRow[]): SpecSummaryRow[] {
  return rows.filter((r) => !r.bundle);
}

/** Specs that have goods in `from`, in the response's order. */
export function rowsIn(rows: readonly SpecSummaryRow[], from: S): SpecSummaryRow[] {
  return rows.filter((r) => quantityIn(r, from) > 0);
}

/** Every source status that has goods that can be moved, in status order. */
export function fromOptions(rows: readonly SpecSummaryRow[]): FromOption[] {
  return SOURCES.map((status) => ({
    status,
    label: STATUS_LABELS[status],
    count: perSpec(rows).reduce((sum, r) => sum + quantityIn(r, status), 0),
  })).filter((o) => o.count > 0);
}

/**
 * Later statuses up to 國內抵達, then 失敗. 發送完成 is never offered: it is
 * marked per person on the shipping page (IT-13).
 */
export function toOptions(from: S): StatusOption[] {
  const later = SOURCES.filter((s) => s > from).map((status) => ({
    status,
    label: STATUS_LABELS[status],
  }));
  return [...later, { status: S.FAILED, label: STATUS_LABELS[S.FAILED] }];
}

/** One stop of the route a move is picked on: a status and the goods in it. */
export interface MoveStop {
  status: S;
  label: string;
  count: number;
}

/** The route a move is picked on: every status goods can leave, then 發送完成. */
export function moveStops(quantityAt: (status: S) => number): MoveStop[] {
  return [...SOURCES, S.DELIVERED].map((status) => ({
    status,
    label: STATUS_LABELS[status],
    count: quantityAt(status),
  }));
}

/** Goods can leave this stop: it holds some, and it is not 發送完成. */
export function canStart(stop: MoveStop): boolean {
  return stop.count > 0 && stop.status !== S.DELIVERED;
}

/** A later stop goods can be moved to from `from` (發送完成 never is, IT-13). */
export function canEnd(stop: MoveStop, from: S): boolean {
  return from !== S.UNSPECIFIED && stop.status > from && stop.status < S.DELIVERED;
}

/**
 * The status a move from `from` goes to unless another is chosen: the next
 * one. 國內抵達 has none (its goods are handed over in 訂單, or failed).
 */
export function nextAfter(from: S): S {
  const next = toOptions(from)[0].status;
  return next === S.FAILED ? S.UNSPECIFIED : next;
}

/**
 * The latest status with goods, 國內抵達 aside, and the one after it; null
 * when nothing can be moved. Goods only in 國內抵達 count as nothing to move
 * (decided 2026-12-09): the batch page turns its menus off, and failures
 * there are marked one spec at a time in the panel.
 */
export function defaultFromTo(rows: readonly SpecSummaryRow[]): { from: S; to: S } | null {
  const movable = fromOptions(rows).filter((o) => o.status !== S.ARRIVED_DOMESTIC);
  const from = movable.at(-1)?.status;
  return from === undefined ? null : { from, to: toOptions(from)[0].status };
}

/** Each spec in `from` with all of its goods there. */
export function prefill(rows: readonly SpecSummaryRow[], from: S): Map<string, number> {
  return new Map(rowsIn(rows, from).map((r) => [r.specId, quantityIn(r, from)]));
}

/**
 * A fresh selection for `from`: every row ticked, quantities prefilled. A
 * bundle's piece is never ticked.
 */
export function buildSelection(rows: readonly SpecSummaryRow[], from: S): Selection {
  const movable = new Set(perSpec(rows).map((r) => r.specId));
  return new Map(
    [...prefill(rows, from)].map(([specId, max]) => [
      specId,
      { checked: movable.has(specId), quantity: max, max },
    ]),
  );
}

/**
 * A re-read's fresh selection with the user's ticks and quantities carried
 * over (clamped to the new amounts). `reset` is the spec the server said ran
 * short: it starts again with all of what it really has.
 */
export function carrySelection(fresh: Selection, old: Selection, reset = ''): Selection {
  return new Map(
    [...fresh].map(([specId, f]) => {
      const o = old.get(specId);
      if (!o || specId === reset) return [specId, f];
      return [specId, { checked: o.checked, quantity: Math.min(o.quantity, f.max), max: f.max }];
    }),
  );
}

/** Rows whose quantity is not the whole source quantity (shown in amber). */
export function changedSpecs(selection: Selection): Set<string> {
  return new Set([...selection].filter(([, s]) => s.quantity !== s.max).map(([id]) => id));
}

/** What to send: ticked rows with a quantity above 0, in row order. */
export function linesToSend(
  rows: readonly SpecSummaryRow[],
  selection: Selection,
): { specId: string; quantity: number }[] {
  return rows
    .map((r) => ({ specId: r.specId, state: selection.get(r.specId) }))
    .filter((l) => l.state?.checked && l.state.quantity > 0)
    .map((l) => ({ specId: l.specId, quantity: l.state?.quantity ?? 0 }));
}

/** The figures of the confirm card that need no preview. Counts only; amounts are never summed here. */
export function summarise(rows: readonly SpecSummaryRow[], selection: Selection): SelectionSummary {
  const lines = linesToSend(rows, selection);
  const moved = lines.reduce((sum, l) => sum + l.quantity, 0);
  // Every ticked row's goods that stay, a row set to 0 included.
  const left = rows.reduce((sum, r) => {
    const s = selection.get(r.specId);
    return s?.checked ? sum + s.max - s.quantity : sum;
  }, 0);
  return { specs: lines.length, moved, left };
}

/** 影響: how many people get something in these allocations. */
export function peopleIn(allocations: readonly Allocation[]): number {
  return new Set(allocations.filter((a) => a.quantity > 0).map((a) => a.orderId)).size;
}

/** A spec without variants shows only the product name. */
export function rowName(row: SpecSummaryRow): { product: string; spec: string } {
  return { product: row.productName, spec: row.isDefault ? '' : row.specName };
}

/** The figures above the overview. */
export function overviewCards(
  rows: readonly SpecSummaryRow[],
  buyerCount: number,
): { buyers: number; ordered: number; unordered: number; domestic: number } {
  const sum = (f: (r: SpecSummaryRow) => number) => rows.reduce((t, r) => t + f(r), 0);
  return {
    buyers: buyerCount,
    ordered: sum(totalOf),
    unordered: sum((r) => quantityIn(r, S.UNORDERED)),
    domestic: sum((r) => quantityIn(r, S.ARRIVED_DOMESTIC)),
  };
}

/** 「10/02 10:21 下單，訂 2 件」 plus how much of it this time brings. */
export function allocationNote(
  a: Allocation,
  failing = false,
): { text: string; tone: 'plain' | 'warn' | 'muted' } {
  const orderedAt = a.orderedAt ? timestampDate(a.orderedAt) : undefined;
  const at = orderedAt
    ? `${formatShortDate(orderedAt, orderedAt)} ${formatTime(orderedAt)} 下單，`
    : '';
  const base = `${at}訂 ${a.itemQuantity} 件`;
  if (a.quantity === 0) {
    return { text: failing ? `${base}，不受影響` : `${base}，還沒輪到`, tone: 'muted' };
  }
  if (a.split) {
    return {
      text: failing
        ? `${base}，其中 ${a.quantity} 件標記失敗`
        : `${base}，這次只到 ${a.quantity} 件`,
      tone: 'warn',
    };
  }
  return { text: base, tone: 'plain' };
}
