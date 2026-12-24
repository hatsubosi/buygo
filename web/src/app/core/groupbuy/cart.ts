import { Injectable, computed, signal } from '@angular/core';

import type { Order, OrderItem, Product, ProductSpec } from '../api/gen/buygo/v1/groupbuy_pb';
import { ITEM_FAILED, ITEM_UNORDERED } from './enum-values';

/**
 * The most pieces one line of an order, or one item of a registration, may
 * hold (decided 2026-12-18; the server refuses more). Every quantity a member
 * or a manager enters stops here, on top of any smaller limit.
 */
export const MAX_ITEM_QUANTITY = 100_000;

/** The sessionStorage key of a selection kept across the login redirect. */
export const CART_STASH_KEY = 'buygo.cart';

interface StashedCart {
  groupBuyId: string;
  /** Who chose it: '' for a guest. Only they, or anyone after a guest, get it back. */
  userId?: string;
  quantities: [string, number][];
}

/** Said where a figure leaves out a proxy fee the saved order has (design 9.2). */
export const PROXY_FEE_APART = '代購費另計，存好後在訂單看';

/** What the member wants: spec ID → desired total quantity (frontend.md 購物車). */
export type Quantities = ReadonlyMap<string, number>;

/**
 * Why a quantity cannot be chosen, matching the server's reasons (A-17);
 * LINE_LIMIT is over MAX_ITEM_QUANTITY.
 */
export type QuantityProblem =
  'BELOW_LOCKED' | 'PER_PERSON_LIMIT' | 'QUANTITY_EXCEEDED' | 'LINE_LIMIT';

/** The bounds of one spec for this member, from the products and their order. */
export interface SpecBounds {
  /** Units past unordered that cannot be taken back (OR-06). */
  min: number;
  /** The most this member may hold: MAX_ITEM_QUANTITY at most. */
  max?: number;
  /** Which limit `max` comes from. */
  maxReason?: 'PER_PERSON_LIMIT' | 'QUANTITY_EXCEEDED' | 'LINE_LIMIT';
}

/**
 * The member's non-failed quantity per spec on their order (OR-03). Lines of
 * products they proposed and lines of bundle claims are left out: those are
 * not chosen here and are never sent with a save (see proposedLines and
 * bundleLines). A save that leaves them out keeps them as they are (A-3).
 */
export function quantitiesFromOrder(order: Order | undefined): Map<string, number> {
  const out = new Map<string, number>();
  for (const it of order?.items ?? []) {
    if (it.status === ITEM_FAILED || it.memberProposed || it.bundleId) continue;
    out.set(it.specId, (out.get(it.specId) ?? 0) + it.quantity);
  }
  return out;
}

/** The member's quantity per spec that is past unordered and not failed (OR-06). */
export function lockedFromOrder(order: Order | undefined): Map<string, number> {
  const out = new Map<string, number>();
  for (const it of order?.items ?? []) {
    if (it.status === ITEM_FAILED || it.status === ITEM_UNORDERED) continue;
    if (it.memberProposed || it.bundleId) continue;
    out.set(it.specId, (out.get(it.specId) ?? 0) + it.quantity);
  }
  return out;
}

/**
 * The bounds of spec for a member who held `held` units when the products
 * were read and has `locked` of them past unordered. `remaining` counts
 * everyone's units, the member's own included, so their own come back on top
 * (A-4: used + delta ≤ max). The per-person limit wins when both bind, the
 * order the server checks them in (A-3).
 */
export function specBounds(spec: ProductSpec, held: number, locked: number): SpecBounds {
  const bounds: SpecBounds = { min: locked };
  const capMax = spec.remaining === undefined ? undefined : Math.max(spec.remaining, 0) + held;
  const personMax = spec.perPersonLimit;
  if (personMax !== undefined && (capMax === undefined || personMax <= capMax)) {
    bounds.max = personMax;
    bounds.maxReason = 'PER_PERSON_LIMIT';
  } else if (capMax !== undefined) {
    bounds.max = capMax;
    bounds.maxReason = 'QUANTITY_EXCEEDED';
  }
  if (bounds.max === undefined || bounds.max > MAX_ITEM_QUANTITY) {
    bounds.max = MAX_ITEM_QUANTITY;
    bounds.maxReason = 'LINE_LIMIT';
  }
  return bounds;
}

/** Whether qty fits bounds; the problem when it does not. */
export function checkQuantity(bounds: SpecBounds, qty: number): QuantityProblem | undefined {
  if (qty < bounds.min) return 'BELOW_LOCKED';
  if (bounds.max !== undefined && qty > bounds.max) return bounds.maxReason;
  return undefined;
}

/** The number of units wanted in all. */
export function totalCount(quantities: Quantities): number {
  let n = 0;
  for (const q of quantities.values()) n += q;
  return n;
}

/** What a spec or product is priced at: its normal price and, when there is one, its VIP price. */
export interface Priced {
  priceFinal: bigint;
  vipPriceFinal?: bigint;
}

/**
 * Whether `item` is shown at its VIP price: the member is a VIP and there is
 * one (VP-08). Managers receive VIP prices without being VIPs, so only `vip`
 * (GroupBuy.viewerIsVip, or for a manager's screen whether the member is on
 * the list) decides. A VIP price of 0 is a price.
 */
export function isVipPrice(item: Priced, vip: boolean): boolean {
  return vip && item.vipPriceFinal !== undefined;
}

/** The one place a screen picks between the normal and the VIP price. */
export function memberPrice(item: Priced, vip: boolean): bigint {
  return vip && item.vipPriceFinal !== undefined ? item.vipPriceFinal : item.priceFinal;
}

/**
 * An estimate of what `quantity` of a spec costs this member. What `order`
 * already holds keeps its unit price (VP-03); only an increase is at today's
 * memberPrice. A reduction takes the latest unordered lines first, the larger
 * ID at equal times, as the server does (OR-05). Lines of a whole-order order
 * have no price of their own and count at today's. Bundle claims are no part
 * of a spec's quantity (bundleLines counts them).
 */
export function specGoods(
  spec: Priced & { id: string },
  quantity: number,
  order: Order | undefined,
  vip: boolean,
): bigint {
  const today = memberPrice(spec, vip);
  const lines = (order?.items ?? []).filter(
    (i) => i.specId === spec.id && i.status !== ITEM_FAILED && !i.bundleId,
  );
  let held = 0;
  let sum = 0n;
  for (const l of lines) {
    held += l.quantity;
    sum += (l.unitPrice ?? today) * BigInt(l.quantity);
  }
  if (quantity >= held) return sum + today * BigInt(quantity - held);
  let drop = held - quantity;
  const latestFirst = lines
    .filter((l) => l.status === ITEM_UNORDERED)
    .sort((a, b) => compareOrdered(b, a));
  for (const l of latestFirst) {
    const n = Math.min(drop, l.quantity);
    sum -= (l.unitPrice ?? today) * BigInt(n);
    drop -= n;
  }
  return sum;
}

/**
 * A read-only row of the summary: something on the order that is not chosen
 * with a stepper.
 */
export interface ProposedLine {
  specId: string;
  /** The opened bundle of a bundle claim; a spec can be claimed in several. */
  bundleId?: string;
  name: string;
  quantity: number;
  amount: bigint;
}

/**
 * The non-failed lines of products the member proposed, one row per spec. They
 * are no part of the choice, only of what the order will cost: a line counts
 * at its own unit price, and under whole-order pricing, where it has none, at
 * what `proposed` (GetGroupBuy's proposed_products) says today.
 */
export function proposedLines(
  order: Order | undefined,
  proposed: readonly Product[] = [],
  vip = false,
): ProposedLine[] {
  return readOnlyLines(order, (it) => it.memberProposed, proposed, vip);
}

/**
 * The non-failed lines of the member's bundle claims, one row per spec and
 * bundle, named 「…・第 1 套」. Priced as proposedLines, from the listed
 * products.
 */
export function bundleLines(
  order: Order | undefined,
  products: readonly Product[] = [],
  vip = false,
): ProposedLine[] {
  return readOnlyLines(order, (it) => !!it.bundleId, products, vip);
}

/** A line's name as the server has it, with which bundle a claim is in. */
export function orderLineName(it: OrderItem): string {
  const name = it.specName ? `${it.productName}・${it.specName}` : it.productName;
  return it.bundleId ? `${name}・第 ${it.bundleNumber} 套` : name;
}

function readOnlyLines(
  order: Order | undefined,
  include: (it: OrderItem) => boolean,
  products: readonly Product[],
  vip: boolean,
): ProposedLine[] {
  const out = new Map<string, ProposedLine>();
  for (const it of order?.items ?? []) {
    if (!include(it) || it.status === ITEM_FAILED) continue;
    const spec = products.flatMap((p) => p.specs).find((s) => s.id === it.specId);
    const price = it.unitPrice ?? (spec ? memberPrice(spec, vip) : 0n);
    const key = `${it.specId}|${it.bundleId}`;
    const line = out.get(key) ?? {
      specId: it.specId,
      ...(it.bundleId ? { bundleId: it.bundleId } : {}),
      name: orderLineName(it),
      quantity: 0,
      amount: 0n,
    };
    line.quantity += it.quantity;
    line.amount += price * BigInt(it.quantity);
    out.set(key, line);
  }
  return [...out.values()];
}

/** By the time a line was ordered, then by ID. */
function compareOrdered(a: OrderItem, b: OrderItem): number {
  const seconds = (a.orderedAt?.seconds ?? 0n) - (b.orderedAt?.seconds ?? 0n);
  if (seconds !== 0n) return seconds < 0n ? -1 : 1;
  const nanos = (a.orderedAt?.nanos ?? 0) - (b.orderedAt?.nanos ?? 0);
  if (nanos !== 0) return nanos;
  return a.id < b.id ? -1 : a.id > b.id ? 1 : 0;
}

/**
 * An estimate of the goods amount in TWD (specGoods over the chosen specs,
 * proposedLines and bundleLines).
 * While nothing differs from `order` it is the server's own amount. Shown as
 * 估計 before saving; after saving the order's amounts are what counts.
 */
export function estimatedGoods(
  quantities: Quantities,
  products: readonly Product[],
  vip = false,
  order?: Order,
  proposed: readonly Product[] = [],
): bigint {
  if (order && desiredChanges(quantitiesFromOrder(order), quantities).length === 0) {
    return order.goodsAmount;
  }
  let sum = 0n;
  for (const l of proposedLines(order, proposed, vip)) sum += l.amount;
  for (const l of bundleLines(order, products, vip)) sum += l.amount;
  for (const p of products) {
    for (const s of p.specs) sum += specGoods(s, quantities.get(s.id) ?? 0, order, vip);
  }
  return sum;
}

/**
 * The SaveMyOrder items for wanting `quantities` when the order held
 * `initial`: every spec whose total changes, a spec dropped to 0 included.
 * Specs left out keep their quantity on the server.
 */
export function desiredChanges(
  initial: Quantities,
  quantities: Quantities,
): { specId: string; quantity: number }[] {
  const out: { specId: string; quantity: number }[] = [];
  const ids = new Set([...initial.keys(), ...quantities.keys()]);
  for (const specId of [...ids].sort()) {
    const want = quantities.get(specId) ?? 0;
    if (want !== (initial.get(specId) ?? 0)) out.push({ specId, quantity: want });
  }
  return out;
}

/**
 * The selection while choosing in one group buy, shared by the product list
 * and the product detail (frontend.md 購物車): a signal of spec ID → desired
 * total. `start` fills it from the member's order on entering the page.
 */
@Injectable({ providedIn: 'root' })
export class GroupBuyCart {
  private readonly state = signal<{
    groupBuyId: string;
    products: readonly Product[];
    proposed: readonly Product[];
    vip: boolean;
    order: Order | undefined;
    initial: Quantities;
    locked: Quantities;
    quantities: Quantities;
  }>({
    groupBuyId: '',
    products: [],
    proposed: [],
    vip: false,
    order: undefined,
    initial: new Map(),
    locked: new Map(),
    quantities: new Map(),
  });

  /** The member's order as read last; its lines keep their prices. */
  readonly order = computed(() => this.state().order);
  /** Whether the member is a VIP of the group buy (GroupBuy.viewerIsVip). */
  readonly vip = computed(() => this.state().vip);
  /** The group buy being chosen in; empty before `start`. */
  readonly groupBuyId = computed(() => this.state().groupBuyId);
  /** Spec ID → desired total. Specs at 0 are absent. */
  readonly quantities = computed(() => this.state().quantities);
  /** What the order held when it was read: what the member has ordered, whatever is chosen now. */
  readonly ordered = computed(() => this.state().initial);
  /** The member's proposed products on their order: shown, not chosen. */
  readonly proposedLines = computed(() =>
    proposedLines(this.state().order, this.state().proposed, this.state().vip),
  );
  /** The member's bundle claims: shown, not chosen. */
  readonly bundleLines = computed(() =>
    bundleLines(this.state().order, this.state().products, this.state().vip),
  );
  /** Units in the summary: the choice, the bundle claims and the proposed lines. */
  readonly count = computed(
    () =>
      totalCount(this.state().quantities) +
      [...this.bundleLines(), ...this.proposedLines()].reduce((n, l) => n + l.quantity, 0),
  );
  /** Estimated goods in TWD; label it 估計 (see estimatedGoods). */
  readonly estimate = computed(() =>
    estimatedGoods(
      this.state().quantities,
      this.state().products,
      this.state().vip,
      this.state().order,
      this.state().proposed,
    ),
  );
  /** Whether anything differs from the order as read. */
  readonly changed = computed(
    () => desiredChanges(this.state().initial, this.state().quantities).length > 0,
  );

  /**
   * The saved order's proxy fee while the choice is as saved, else 0: the cart
   * never works out a fee, only the server does.
   */
  readonly savedProxyFee = computed(() => (this.changed() ? 0n : (this.order()?.proxyFee ?? 0n)));
  /** The order has a proxy fee that the figures here leave out. */
  readonly proxyFeeApart = computed(() => this.changed() && (this.order()?.proxyFee ?? 0n) > 0n);

  /** Starts choosing in a group buy from its products and the member's order. */
  start(
    groupBuyId: string,
    products: readonly Product[],
    order: Order | undefined,
    vip = false,
    proposed: readonly Product[] = [],
  ): void {
    const initial = quantitiesFromOrder(order);
    this.state.set({
      groupBuyId,
      products,
      proposed,
      vip,
      order,
      initial,
      locked: lockedFromOrder(order),
      quantities: new Map(initial),
    });
  }

  /** Forgets the selection (on leaving, signing out, or after saving elsewhere). */
  clear(): void {
    this.state.set({
      groupBuyId: '',
      products: [],
      proposed: [],
      vip: false,
      order: undefined,
      initial: new Map(),
      locked: new Map(),
      quantities: new Map(),
    });
  }

  /**
   * Takes a newer read of the products (coming back from the detail page)
   * without touching the selection; updateOrder takes the order's.
   */
  updateProducts(
    products: readonly Product[],
    vip = false,
    proposed: readonly Product[] = [],
  ): void {
    this.state.update((s) => ({ ...s, products, proposed, vip }));
  }

  /**
   * Takes a newer read of the member's order (none once cancelled): what it
   * holds, its lines' prices and its amount. While the member can edit, the
   * specs they changed keep the quantity they chose; every other spec, and on
   * a closed group buy every spec, is what the order now holds.
   */
  updateOrder(order: Order | undefined, editable: boolean): void {
    this.state.update((s) => {
      const initial = quantitiesFromOrder(order);
      const quantities = new Map(initial);
      const unsaved = editable ? desiredChanges(s.initial, s.quantities) : [];
      for (const { specId, quantity } of unsaved) {
        if (quantity === 0) quantities.delete(specId);
        else quantities.set(specId, quantity);
      }
      return { ...s, order, initial, locked: lockedFromOrder(order), quantities };
    });
  }

  /**
   * Keeps the selection in sessionStorage before leaving for the login page
   * (a full-page redirect empties memory), marked with whose it is: `userId`
   * is the user who chose it, '' for a guest.
   */
  stash(userId: string): void {
    const s = this.state();
    if (!s.groupBuyId) return;
    const saved: StashedCart = {
      groupBuyId: s.groupBuyId,
      userId,
      quantities: [...s.quantities],
    };
    try {
      sessionStorage.setItem(CART_STASH_KEY, JSON.stringify(saved));
    } catch {
      // Storage full or blocked: the selection is lost, as without the stash.
    }
  }

  /**
   * Puts back a stashed selection for the group buy started last, then forgets
   * it. Each quantity goes through `set`, so one the bounds no longer allow is
   * left as it was. A selection another user chose is not given to `userId`
   * (frontend.md 登入狀態); a guest's is. Returns whether anything was put back.
   */
  restore(userId: string): boolean {
    const id = this.state().groupBuyId;
    let saved: StashedCart | undefined;
    try {
      const raw = sessionStorage.getItem(CART_STASH_KEY);
      sessionStorage.removeItem(CART_STASH_KEY);
      saved = raw ? (JSON.parse(raw) as StashedCart) : undefined;
    } catch {
      saved = undefined;
    }
    if (!id || saved?.groupBuyId !== id || !Array.isArray(saved.quantities)) return false;
    if (saved.userId && saved.userId !== userId) return false;
    for (const entry of saved.quantities) {
      if (Array.isArray(entry) && typeof entry[0] === 'string' && typeof entry[1] === 'number') {
        this.set(entry[0], entry[1]);
      }
    }
    return true;
  }

  /** Forgets a kept selection (signing out, or another user signed in). */
  discardStash(): void {
    try {
      sessionStorage.removeItem(CART_STASH_KEY);
    } catch {
      // Storage blocked: nothing could have been kept.
    }
  }

  /**
   * The pieces of a spec the order holds, when any of them is at another unit
   * price than this member pays today; else 0 (VP-03).
   */
  heldAtOtherPrice(specId: string): number {
    const s = this.state();
    const spec = s.products.flatMap((p) => p.specs).find((x) => x.id === specId);
    if (!spec) return 0;
    const today = memberPrice(spec, s.vip);
    const lines = (s.order?.items ?? []).filter(
      (i) => i.specId === specId && i.status !== ITEM_FAILED,
    );
    if (!lines.some((i) => i.unitPrice !== undefined && i.unitPrice !== today)) return 0;
    return lines.reduce((n, i) => n + i.quantity, 0);
  }

  quantity(specId: string): number {
    return this.state().quantities.get(specId) ?? 0;
  }

  /** The bounds of a spec; unlimited when the spec is not in this group buy. */
  bounds(specId: string): SpecBounds {
    const s = this.state();
    const spec = s.products.flatMap((p) => p.specs).find((x) => x.id === specId);
    const locked = s.locked.get(specId) ?? 0;
    return spec ? specBounds(spec, s.initial.get(specId) ?? 0, locked) : { min: locked };
  }

  canIncrement(specId: string): boolean {
    return checkQuantity(this.bounds(specId), this.quantity(specId) + 1) === undefined;
  }

  canDecrement(specId: string): boolean {
    const q = this.quantity(specId);
    return q > 0 && checkQuantity(this.bounds(specId), q - 1) === undefined;
  }

  /**
   * Sets a spec's total; refused (returning the problem) when out of bounds. A
   * piece of a bundle product is claimed in a named bundle, never chosen here
   * (BD-15), so any quantity of it is refused.
   */
  set(specId: string, qty: number): QuantityProblem | undefined {
    const spec = this.state()
      .products.flatMap((p) => p.specs)
      .find((x) => x.id === specId);
    if (spec?.bundleQuantity !== undefined) return 'QUANTITY_EXCEEDED';
    const problem = checkQuantity(this.bounds(specId), qty);
    if (problem || qty < 0 || !Number.isInteger(qty)) return problem ?? 'BELOW_LOCKED';
    this.state.update((s) => {
      const quantities = new Map(s.quantities);
      if (qty === 0) quantities.delete(specId);
      else quantities.set(specId, qty);
      return { ...s, quantities };
    });
    return undefined;
  }

  increment(specId: string): QuantityProblem | undefined {
    return this.set(specId, this.quantity(specId) + 1);
  }

  decrement(specId: string): QuantityProblem | undefined {
    return this.set(specId, this.quantity(specId) - 1);
  }

  /** The SaveMyOrder items for the selection (see desiredChanges). */
  desired(): { specId: string; quantity: number }[] {
    return desiredChanges(this.state().initial, this.state().quantities);
  }
}
