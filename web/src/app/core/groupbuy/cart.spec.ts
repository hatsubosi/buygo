import { TestBed } from '@angular/core/testing';
import { create } from '@bufbuild/protobuf';
import { afterEach, describe, expect, it } from 'vitest';

import {
  OrderItemSchema,
  OrderItemStatus,
  OrderSchema,
  ProductSchema,
  ProductSpecSchema,
  type Order,
} from '../api/gen/buygo/v1/groupbuy_pb';
import {
  CART_STASH_KEY,
  GroupBuyCart,
  SENT_OPENINGS_KEY,
  bundleLines,
  checkQuantity,
  desiredChanges,
  estimatedGoods,
  lockedFromOrder,
  newBundleId,
  proposedLines,
  MAX_ITEM_QUANTITY,
  quantitiesFromOrder,
  specBounds,
  specGoods,
  totalCount,
} from './cart';
import { ITEM_FAILED, ITEM_UNORDERED } from './enum-values';

const spec = (
  id: string,
  fields: Partial<{ remaining: number; perPersonLimit: number; priceFinal: bigint }> = {},
) => create(ProductSpecSchema, { id, priceFinal: 25n, ...fields });

const item = (specId: string, quantity: number, status = OrderItemStatus.UNORDERED) =>
  create(OrderItemSchema, { specId, quantity, status });

// The server's goods amount comes with every order: these specs' prices.
const PRICES: Record<string, bigint> = { s: 25n, snack: 10n, cap: 40n };
const order = (...items: ReturnType<typeof item>[]): Order =>
  create(OrderSchema, {
    items,
    goodsAmount: items
      .filter((i) => i.status !== OrderItemStatus.FAILED)
      .reduce((sum, i) => sum + (PRICES[i.specId] ?? 0n) * BigInt(i.quantity), 0n),
  });

// Shirt S: 25 each, no limits. Snack: 10 each, 3 left in all, 2 per person.
// Cap: 40 each, 1 left in all, no per-person limit.
const products = [
  create(ProductSchema, { id: 'shirt', specs: [spec('s')] }),
  create(ProductSchema, {
    id: 'snack',
    specs: [spec('snack', { remaining: 3, perPersonLimit: 2, priceFinal: 10n })],
  }),
  create(ProductSchema, { id: 'cap', specs: [spec('cap', { remaining: 1, priceFinal: 40n })] }),
];

describe('quantities from the order', () => {
  it('sums the non-failed items per spec, and the locked ones apart', () => {
    const o = order(
      item('s', 2),
      item('s', 1, OrderItemStatus.ORDERED),
      item('s', 4, OrderItemStatus.FAILED),
      item('cap', 1, OrderItemStatus.DELIVERED),
    );
    expect([...quantitiesFromOrder(o)]).toEqual([
      ['s', 3],
      ['cap', 1],
    ]);
    expect([...lockedFromOrder(o)]).toEqual([
      ['s', 1],
      ['cap', 1],
    ]);
    expect(quantitiesFromOrder(undefined).size).toBe(0);
  });
});

describe('products the member proposed (design 9.2)', () => {
  const mine = (quantity: number, status = OrderItemStatus.UNORDERED, unitPrice?: bigint) =>
    create(OrderItemSchema, {
      specId: 'x',
      productName: '限定玩偶',
      specName: '紅',
      quantity,
      status,
      unitPrice,
      memberProposed: true,
    });
  const proposed = [create(ProductSchema, { id: 'px', specs: [spec('x', { priceFinal: 50n })] })];
  const withMine = (...more: ReturnType<typeof item>[]) =>
    create(OrderSchema, {
      items: [item('s', 2), ...more],
      goodsAmount: 50n + 180n,
    });

  it('keeps them out of the choice and of what is saved', () => {
    const o = withMine(mine(2, OrderItemStatus.UNORDERED, 90n), mine(1, OrderItemStatus.ORDERED));
    expect([...quantitiesFromOrder(o)]).toEqual([['s', 2]]);
    expect([...lockedFromOrder(o)]).toEqual([]);
    const c = TestBed.inject(GroupBuyCart);
    c.start('gb', products, o, false, proposed);
    expect(c.quantities().has('x')).toBe(false);
    expect(c.set('s', 0)).toBeUndefined();
    expect(c.desired()).toEqual([{ specId: 's', quantity: 0 }]);
  });

  it('shows each as one read-only row at its own prices and counts them', () => {
    const o = withMine(
      mine(2, OrderItemStatus.UNORDERED, 90n),
      mine(1, OrderItemStatus.ORDERED, 80n),
      mine(5, OrderItemStatus.FAILED, 90n),
    );
    expect(proposedLines(o, proposed)).toEqual([
      { specId: 'x', name: '限定玩偶・紅', quantity: 3, amount: 260n },
    ]);
    const c = TestBed.inject(GroupBuyCart);
    c.start('gb', products, o, false, proposed);
    expect(c.count()).toBe(5);
    expect(c.set('s', 3)).toBeUndefined();
    expect(c.estimate()).toBe(75n + 260n);
    // Unchanged, the amount is the server's.
    expect(c.set('s', 2)).toBeUndefined();
    expect(c.estimate()).toBe(230n);
  });

  it('prices a whole-order line, which has no price, from the proposed product', () => {
    const o = withMine(mine(2));
    expect(proposedLines(o, proposed)[0].amount).toBe(100n);
    const c = TestBed.inject(GroupBuyCart);
    c.start('gb', products, o);
    c.updateProducts(products, false, proposed);
    c.set('s', 3);
    expect(c.estimate()).toBe(75n + 100n);
  });

  it("prices a VIP's whole-order line, row and estimate, at the VIP price", () => {
    const vipProposed = [
      create(ProductSchema, {
        id: 'px',
        specs: [{ id: 'x', priceFinal: 50n, vipPriceFinal: 40n }],
      }),
    ];
    const c = TestBed.inject(GroupBuyCart);
    c.start('gb', products, withMine(mine(2)), true, vipProposed);
    expect(c.proposedLines()[0].amount).toBe(80n);
    c.set('s', 3);
    expect(c.estimate()).toBe(75n + 80n);
  });

  it('does not put them back after signing in again', () => {
    const c = TestBed.inject(GroupBuyCart);
    c.start('gb', products, withMine(mine(2, OrderItemStatus.UNORDERED, 90n)), false, proposed);
    c.set('s', 3);
    c.stash('u1');
    expect(sessionStorage.getItem(CART_STASH_KEY)).not.toContain('"x"');
    // The manager took the proposed line down to one meanwhile.
    c.start('gb', products, withMine(mine(1, OrderItemStatus.UNORDERED, 90n)), false, proposed);
    expect(c.restore('u1')).toBe(true);
    expect(c.desired()).toEqual([{ specId: 's', quantity: 3 }]);
  });
});

describe('bundle claims on the order (BD-15)', () => {
  const claim = (bundle: number, quantity: number, status = OrderItemStatus.UNORDERED) =>
    create(OrderItemSchema, {
      specId: 'a',
      bundleId: `b${bundle}`,
      bundleNumber: bundle,
      productName: '公仔',
      specName: 'A 款',
      quantity,
      status,
      unitPrice: 220n,
    });
  const box = create(ProductSchema, {
    id: 'box',
    bundle: {},
    specs: [{ id: 'a', priceFinal: 230n, bundleQuantity: 3 }],
  });
  const all = [...products, box];
  // Two shirts and three claims of the same piece in two bundles.
  const claimed = () =>
    create(OrderSchema, {
      items: [item('s', 2), claim(1, 2, OrderItemStatus.ORDERED), claim(2, 1)],
      goodsAmount: 50n + 660n,
    });

  it('keeps them out of the choice and of what is saved', () => {
    expect([...quantitiesFromOrder(claimed())]).toEqual([['s', 2]]);
    expect([...lockedFromOrder(claimed())]).toEqual([]);
    const c = TestBed.inject(GroupBuyCart);
    c.start('gb', all, claimed());
    expect(c.desired()).toEqual([]);
    expect(c.set('s', 3)).toBeUndefined();
    expect(c.desired()).toEqual([{ specId: 's', quantity: 3 }]);
  });

  it('adds them to the goods beside a changed choice, each at its own price', () => {
    const c = TestBed.inject(GroupBuyCart);
    c.start('gb', all, claimed());
    expect(c.estimate()).toBe(710n);
    c.set('s', 3);
    expect(c.estimate()).toBe(75n + 660n);
  });

  it('shows one read-only row for each piece of each bundle and counts them', () => {
    expect(bundleLines(claimed(), all)).toEqual([
      { specId: 'a', bundleId: 'b1', name: '公仔・A 款・第 1 套', quantity: 2, amount: 440n },
      { specId: 'a', bundleId: 'b2', name: '公仔・A 款・第 2 套', quantity: 1, amount: 220n },
    ]);
    const c = TestBed.inject(GroupBuyCart);
    c.start('gb', all, claimed());
    expect(c.count()).toBe(5);
  });

  it("prices a whole-order claim, which has no price, at today's", () => {
    const o = create(OrderSchema, {
      items: [create(OrderItemSchema, { specId: 'a', bundleId: 'b1', quantity: 2 })],
    });
    expect(bundleLines(o, all)[0].amount).toBe(460n);
  });

  it('refuses choosing a piece, a kept selection included', () => {
    const c = TestBed.inject(GroupBuyCart);
    c.start('gb', all, claimed());
    expect(c.set('a', 1)).toBe('QUANTITY_EXCEEDED');
    sessionStorage.setItem(
      CART_STASH_KEY,
      JSON.stringify({ groupBuyId: 'gb', userId: 'u1', quantities: [['a', 1]] }),
    );
    c.restore('u1');
    expect(c.desired()).toEqual([]);
  });
});

describe('spec bounds', () => {
  it('stops at 100,000 without a cap or per-person limit', () => {
    expect(specBounds(spec('s'), 0, 0)).toEqual({
      min: 0,
      max: MAX_ITEM_QUANTITY,
      maxReason: 'LINE_LIMIT',
    });
    expect(MAX_ITEM_QUANTITY).toBe(100_000);
  });

  it('stops at 100,000 when the cap and the per-person limit are higher', () => {
    const b = specBounds(spec('x', { remaining: 250_000, perPersonLimit: 200_000 }), 0, 0);
    expect(b).toEqual({ min: 0, max: MAX_ITEM_QUANTITY, maxReason: 'LINE_LIMIT' });
    expect(checkQuantity(b, MAX_ITEM_QUANTITY)).toBeUndefined();
    expect(checkQuantity(b, MAX_ITEM_QUANTITY + 1)).toBe('LINE_LIMIT');
  });

  it('gives back the member own units on top of what remains in all', () => {
    // 1 left after everyone, the member holding 2 of the taken ones: 3 for them.
    expect(specBounds(spec('x', { remaining: 1 }), 2, 0)).toEqual({
      min: 0,
      max: 3,
      maxReason: 'QUANTITY_EXCEEDED',
    });
    // Over-taken (a cap lowered below use): never below what they hold.
    expect(specBounds(spec('x', { remaining: -2 }), 2, 0).max).toBe(2);
  });

  it('reports the per-person limit when it is the tighter one or ties', () => {
    expect(specBounds(spec('x', { remaining: 5, perPersonLimit: 2 }), 0, 0)).toEqual({
      min: 0,
      max: 2,
      maxReason: 'PER_PERSON_LIMIT',
    });
    expect(specBounds(spec('x', { remaining: 2, perPersonLimit: 2 }), 0, 0).maxReason).toBe(
      'PER_PERSON_LIMIT',
    );
    expect(specBounds(spec('x', { remaining: 1, perPersonLimit: 2 }), 0, 0)).toEqual({
      min: 0,
      max: 1,
      maxReason: 'QUANTITY_EXCEEDED',
    });
  });

  it('cannot go below the locked quantity', () => {
    const b = specBounds(spec('x', { remaining: 0 }), 3, 2);
    expect(checkQuantity(b, 1)).toBe('BELOW_LOCKED');
    expect(checkQuantity(b, 2)).toBeUndefined();
    expect(checkQuantity(b, 3)).toBeUndefined();
    expect(checkQuantity(b, 4)).toBe('QUANTITY_EXCEEDED');
  });
});

describe('counts, estimate and changes', () => {
  const q = new Map([
    ['s', 2],
    ['snack', 1],
  ]);

  it('counts units and estimates goods from price_final', () => {
    expect(totalCount(q)).toBe(3);
    expect(estimatedGoods(q, products)).toBe(60n);
    expect(estimatedGoods(new Map([['gone', 3]]), products)).toBe(0n);
  });

  it('sends only the specs whose total changes, zeros included', () => {
    const initial = new Map([
      ['s', 2],
      ['cap', 1],
    ]);
    expect(desiredChanges(initial, q)).toEqual([
      { specId: 'cap', quantity: 0 },
      { specId: 'snack', quantity: 1 },
    ]);
    expect(desiredChanges(initial, initial)).toEqual([]);
  });
});

describe('GroupBuyCart', () => {
  function cart(o?: Order) {
    const c = TestBed.inject(GroupBuyCart);
    c.start('gb', products, o);
    return c;
  }

  it('starts from the member order', () => {
    const c = cart(order(item('s', 2), item('snack', 1, OrderItemStatus.ORDERED)));
    expect(c.groupBuyId()).toBe('gb');
    expect(c.quantity('s')).toBe(2);
    expect(c.count()).toBe(3);
    expect(c.estimate()).toBe(60n);
    expect(c.changed()).toBe(false);
    expect(c.desired()).toEqual([]);
  });

  it('adds and removes within the bounds', () => {
    const c = cart();
    expect(c.canDecrement('s')).toBe(false);
    expect(c.increment('s')).toBeUndefined();
    expect(c.increment('s')).toBeUndefined();
    expect(c.decrement('s')).toBeUndefined();
    expect(c.quantity('s')).toBe(1);
    expect(c.changed()).toBe(true);
    expect(c.desired()).toEqual([{ specId: 's', quantity: 1 }]);

    // Snack: 2 per person stops before the 3 left in all.
    expect(c.set('snack', 2)).toBeUndefined();
    expect(c.canIncrement('snack')).toBe(false);
    expect(c.increment('snack')).toBe('PER_PERSON_LIMIT');
    expect(c.quantity('snack')).toBe(2);

    // Cap: 1 left in all.
    expect(c.increment('cap')).toBeUndefined();
    expect(c.increment('cap')).toBe('QUANTITY_EXCEEDED');
    expect(c.count()).toBe(4);
    expect(c.estimate()).toBe(25n + 20n + 40n);
  });

  it('keeps the units already ordered', () => {
    const c = cart(order(item('s', 1, OrderItemStatus.ORDERED), item('s', 1)));
    expect(c.decrement('s')).toBeUndefined();
    expect(c.canDecrement('s')).toBe(false);
    expect(c.decrement('s')).toBe('BELOW_LOCKED');
    expect(c.set('s', 0)).toBe('BELOW_LOCKED');
    expect(c.quantity('s')).toBe(1);
  });

  it('drops a spec at 0 and asks the server to remove it', () => {
    // The member holds the last cap: nothing remains for anyone.
    const c = TestBed.inject(GroupBuyCart);
    const soldOut = [
      create(ProductSchema, { id: 'cap', specs: [spec('cap', { remaining: 0, priceFinal: 40n })] }),
    ];
    c.start('gb', soldOut, order(item('cap', 1)));
    expect(c.canIncrement('cap')).toBe(false);
    expect(c.set('cap', 0)).toBeUndefined();
    expect(c.quantities().has('cap')).toBe(false);
    expect(c.desired()).toEqual([{ specId: 'cap', quantity: 0 }]);
    // Their own unit comes back: they may take it again.
    expect(c.canIncrement('cap')).toBe(true);
  });

  it('refuses negative and fractional quantities', () => {
    const c = cart();
    expect(c.set('s', -1)).toBe('BELOW_LOCKED');
    expect(c.set('s', 1.5)).toBe('BELOW_LOCKED');
    expect(c.quantity('s')).toBe(0);
  });

  it('forgets everything on clear', () => {
    const c = cart(order(item('s', 2)));
    c.clear();
    expect(c.groupBuyId()).toBe('');
    expect(c.count()).toBe(0);
    expect(c.desired()).toEqual([]);
  });

  it('keeps the selection across the login redirect, once', () => {
    sessionStorage.clear();
    const c = cart();
    c.set('s', 2);
    c.set('snack', 1);
    c.stash('');
    c.clear();

    // Back from login: a fresh start from the order, then the stash on top.
    c.start('gb', products, order(item('snack', 2)));
    expect(c.restore('u1')).toBe(true);
    expect(c.quantity('s')).toBe(2);
    expect(c.quantity('snack')).toBe(1);
    // What was ordered is the order's, whatever is chosen on top of it.
    expect([...c.ordered()]).toEqual([['snack', 2]]);
    expect(sessionStorage.getItem(CART_STASH_KEY)).toBeNull();
    expect(c.restore('u1')).toBe(false);
  });

  it('gives a selection kept for one user back to that user only (frontend.md 登入狀態)', () => {
    sessionStorage.clear();
    const c = cart();
    c.set('s', 2);
    c.stash('u1');
    expect(JSON.parse(sessionStorage.getItem(CART_STASH_KEY) ?? '{}').userId).toBe('u1');

    // Someone else signs in in this tab: the selection is not theirs, and is gone.
    c.start('gb', products, undefined);
    expect(c.restore('u2')).toBe(false);
    expect(c.quantity('s')).toBe(0);
    expect(sessionStorage.getItem(CART_STASH_KEY)).toBeNull();

    c.set('s', 1);
    c.stash('u1');
    c.start('gb', products, undefined);
    expect(c.restore('u1')).toBe(true);
    expect(c.quantity('s')).toBe(1);
  });

  it('discardStash forgets a kept selection', () => {
    sessionStorage.clear();
    const c = cart();
    c.set('s', 2);
    c.stash('');
    c.discardStash();
    expect(sessionStorage.getItem(CART_STASH_KEY)).toBeNull();
  });

  it('restores only into the same group buy and within the bounds', () => {
    sessionStorage.clear();
    const c = cart();
    c.set('cap', 1);
    c.stash('');
    c.start('other', products, undefined);
    expect(c.restore('')).toBe(false);
    expect(c.quantity('cap')).toBe(0);

    sessionStorage.setItem(
      CART_STASH_KEY,
      JSON.stringify({ groupBuyId: 'gb', quantities: [['cap', 5], ['s', 1], ['bad']] }),
    );
    c.start('gb', products, undefined);
    expect(c.restore('')).toBe(true);
    expect(c.quantity('cap')).toBe(0);
    expect(c.quantity('s')).toBe(1);

    sessionStorage.setItem(CART_STASH_KEY, '{not json');
    expect(c.restore('')).toBe(false);
  });

  it('drops an unsaved change once a newer read finds nothing can be edited', () => {
    const c = cart(order(item('s', 2)));
    c.set('s', 3);
    c.updateOrder(order(item('s', 1)), false);
    expect(c.quantity('s')).toBe(1);
    expect(c.changed()).toBe(false);
    expect(c.estimate()).toBe(25n);
  });

  it('takes newer products without losing the selection', () => {
    const c = cart(order(item('cap', 1)));
    expect(c.canIncrement('cap')).toBe(true);
    c.updateProducts([
      create(ProductSchema, { id: 'cap', specs: [spec('cap', { remaining: 0, priceFinal: 40n })] }),
    ]);
    expect(c.quantity('cap')).toBe(1);
    expect(c.canIncrement('cap')).toBe(false);
    expect(c.estimate()).toBe(40n);
  });
});

// OR-05: a smaller quantity takes the latest unordered lines first, so what is
// left is priced by the others.
describe('specGoods', () => {
  const spec = { id: 's', priceFinal: 200n };
  const line = (
    id: string,
    unitPrice: bigint,
    second: number,
    status: OrderItemStatus = ITEM_UNORDERED,
  ) =>
    create(OrderItemSchema, {
      id,
      specId: 's',
      quantity: 1,
      unitPrice,
      status,
      orderedAt: { seconds: BigInt(second) },
    });
  const goods = (quantity: number, ...items: ReturnType<typeof line>[]) =>
    specGoods(spec, quantity, create(OrderSchema, { items }), false);

  it('drops the latest unordered lines, the larger ID at equal times', () => {
    expect(goods(1, line('b', 210n, 2), line('a', 215n, 1))).toBe(215n);
    expect(goods(1, line('a', 215n, 1), line('b', 210n, 1))).toBe(215n);
  });

  it('leaves lines past unordered and failed ones out of the reduction', () => {
    const ordered = line('z', 190n, 9, OrderItemStatus.ORDERED);
    expect(goods(1, line('a', 215n, 1), ordered)).toBe(190n);
    expect(goods(1, line('a', 215n, 1), line('f', 999n, 5, ITEM_FAILED))).toBe(215n);
  });

  it('takes part of a line', () => {
    const two = create(OrderItemSchema, {
      id: 'a',
      specId: 's',
      quantity: 2,
      unitPrice: 215n,
      status: ITEM_UNORDERED,
    });
    expect(specGoods(spec, 1, create(OrderSchema, { items: [two] }), false)).toBe(215n);
  });
});

describe('claims waiting for the ordering steps', () => {
  const claim = (bundle: string, quantity: number) =>
    create(OrderItemSchema, {
      specId: 'a',
      bundleId: bundle,
      bundleNumber: 1,
      productName: '公仔',
      specName: 'A 款',
      quantity,
      unitPrice: 200n,
      status: OrderItemStatus.UNORDERED,
    });
  const box = (o: { claimed?: number; settled?: boolean; opening?: number; max?: number } = {}) =>
    create(ProductSchema, {
      id: 'box',
      name: '公仔',
      bundle: {
        opening: o.opening ?? 2,
        maxBundles: o.max ?? 4,
        bundles: [
          {
            id: 'b1',
            number: 1,
            settled: o.settled,
            pieces: [{ specId: 'a', claimed: o.claimed ?? 1 }],
          },
        ],
      },
      specs: [{ id: 'a', name: 'A 款', priceFinal: 220n, bundleQuantity: 3 }],
    });
  const mine = () => create(OrderSchema, { items: [claim('b1', 1)], goodsAmount: 200n });
  const opening = { id: 'new', productId: 'box', pieces: [{ specId: 'a', quantity: 2 }] };
  const started = (product = box(), order: Order | undefined = mine()) => {
    const c = TestBed.inject(GroupBuyCart);
    c.start('gb', [product], order);
    return c;
  };

  afterEach(() => sessionStorage.clear());

  it('are sent as totals naming their bundle, beside the choice', () => {
    const c = started();
    c.setClaim('a', 'b1', 3);
    expect(c.desired()).toEqual([{ specId: 'a', bundleId: 'b1', quantity: 3 }]);
    expect(c.claimed('a', 'b1')).toBe(3);
    expect(c.changed()).toBe(true);
    // Back to what the order holds: nothing to send.
    c.setClaim('a', 'b1', 1);
    expect(c.desired()).toEqual([]);
    expect(c.changed()).toBe(false);
  });

  it('price the added pieces at today’s price and the held ones at theirs', () => {
    const c = started();
    c.setClaim('a', 'b1', 3);
    expect(c.bundleLines()).toEqual([
      { specId: 'a', bundleId: 'b1', name: '公仔・A 款・第 1 套', quantity: 3, amount: 640n },
    ]);
    expect(c.estimate()).toBe(640n);
    c.setClaim('a', 'b1', 0);
    expect(c.bundleLines()).toEqual([]);
    expect(c.estimate()).toBe(0n);
  });

  it('show a bundle still to be opened as rows of its own', () => {
    const c = started(box(), create(OrderSchema));
    c.addOpening(opening);
    expect(c.bundleLines()).toEqual([
      { specId: 'a', bundleId: 'new', name: '公仔・A 款・新的一套', quantity: 2, amount: 440n },
    ]);
    expect(c.count()).toBe(2);
    expect(c.openings()).toEqual([opening]);
    expect(c.desired()).toEqual([]);
    c.removeOpening('new');
    expect(c.changed()).toBe(false);
  });

  it('count against the per-person limit across bundles', () => {
    const c = started();
    c.setClaim('a', 'b2', 2);
    c.addOpening(opening);
    expect(c.claimedOfSpec('a')).toBe(5);
  });

  it('are kept over a sign-in', () => {
    const c = started();
    c.setClaim('a', 'b1', 2);
    c.addOpening(opening);
    c.stash('u1');
    c.start('gb', [box()], mine());
    expect(c.pendingClaims()).toEqual([]);
    c.restore('u1');
    expect(c.pendingClaims()).toEqual([{ specId: 'a', bundleId: 'b1', quantity: 2 }]);
    expect(c.openings()).toEqual([opening]);
  });

  it.each([
    ['the bundle is settled', box({ settled: true })],
    ['someone else took the last piece', box({ claimed: 3 })],
  ])('are dropped when %s', (_why, product) => {
    const c = started();
    c.setClaim('a', 'b1', 2);
    c.stash('u1');
    c.start('gb', [product], mine());
    c.restore('u1');
    expect(c.pendingClaims()).toEqual([]);
  });

  it.each([
    ['the product is full', box({ max: 1 })],
    ['members may not open', box({ opening: 1 })],
  ])('drop an opening when %s', (_why, product) => {
    const c = started();
    c.addOpening(opening);
    c.updateOrder(mine(), true);
    c.stash('u1');
    c.start('gb', [product], mine());
    c.restore('u1');
    expect(c.openings()).toEqual([]);
  });

  it('go when the group buy takes no more changes', () => {
    const c = started();
    c.setClaim('a', 'b1', 2);
    c.updateOrder(mine(), false);
    expect(c.pendingClaims()).toEqual([]);
  });

  it('keep the ID of a new bundle until it is known to be open', () => {
    const c = started();
    const id = c.openingId('box');
    expect(c.openingId('box')).toBe(id);
    c.forgetOpeningId('box', 'another');
    expect(c.openingId('box')).toBe(id);
    c.forgetOpeningId('box', id);
    expect(c.openingId('box')).not.toBe(id);
    expect(newBundleId()).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-/);
  });
});

describe('an opening that was sent', () => {
  const x = { id: 'x', productId: 'box', pieces: [{ specId: 'a', quantity: 1 }] };
  const other = { ...x, pieces: [{ specId: 'b', quantity: 1 }] };
  const cart = () => TestBed.inject(GroupBuyCart);
  afterEach(() => sessionStorage.clear());

  it('is kept from being sent on, and goes again only as it was', () => {
    const c = cart();
    expect(c.sentOpening('box')).toBeUndefined();
    expect(c.sendOpening(x)).toEqual(x);
    expect(c.sentOpening('box')).toEqual(x);
    expect(c.sendOpening(other)).toEqual(x);
  });

  it('is free after a refusal, under the same ID', () => {
    const c = cart();
    c.sendOpening(x);
    c.openingSettled('x', true);
    expect(c.sentOpening('box')).toBeUndefined();
    expect(c.openingId('box')).toBe('x');
  });

  it('is not freed by the refusal of one try while another is out or was lost', () => {
    const c = cart();
    c.sendOpening(x);
    c.sendOpening(x);
    c.openingSettled('x', true);
    expect(c.sentOpening('box')).toEqual(x);
    c.openingSettled('x', false);
    c.sendOpening(x);
    c.openingSettled('x', true);
    expect(c.sentOpening('box')).toEqual(x);
  });

  it('is freed only by a read that began after every try settled', () => {
    const c = cart();
    c.sendOpening(x);
    const during = c.readMark('x');
    c.openingSettled('x', false);
    c.openingAbsent('x', during);
    expect(c.sentOpening('box')).toEqual(x);
    // Another try went out and was lost while this read ran.
    const before = c.readMark('x');
    c.sendOpening(x);
    c.openingAbsent('x', before);
    c.openingSettled('x', false);
    c.openingAbsent('x', before);
    expect(c.sentOpening('box')).toEqual(x);
    c.openingAbsent('x', c.readMark('x'));
    expect(c.sentOpening('box')).toBeUndefined();
  });

  it('waits no more once its bundle is there, and the next one takes another ID', () => {
    const c = cart();
    c.addOpening(x);
    c.sendOpening(x);
    c.openingOpened('box', 'x');
    expect(c.isOpened('x')).toBe(true);
    expect(c.openings()).toEqual([]);
    expect(c.sentOpening('box')).toBeUndefined();
    expect(c.openingId('box')).not.toBe('x');
    // A bundle this tab never opened is none of its business.
    c.openingOpened('box', 'b1');
    expect(c.isOpened('b1')).toBe(false);
  });

  it('outlives an emptied selection, not the person', () => {
    const c = cart();
    c.sendOpening(x);
    c.clear();
    expect(c.sentOpening('box')).toEqual(x);
    c.forgetSentOpenings();
    expect(c.sentOpening('box')).toBeUndefined();
  });

  it('is kept over a reload for the one who sent it, IDs and quantities only', () => {
    const c = cart();
    c.restoreSentOpenings('u1');
    c.sendOpening(x);
    expect(JSON.parse(sessionStorage.getItem(SENT_OPENINGS_KEY) ?? '')).toEqual({
      userId: 'u1',
      openings: [x],
    });
    TestBed.resetTestingModule();
    // A guest neither sees nor drops it.
    cart().restoreSentOpenings('');
    expect(cart().sentOpening('box')).toBeUndefined();
    cart().restoreSentOpenings('u1');
    expect(cart().sentOpening('box')).toEqual(x);
    expect(cart().readMark('x')).toBeDefined();
  });

  it('is gone after a reload as someone else, and after signing out', () => {
    cart().restoreSentOpenings('u1');
    cart().sendOpening(x);
    TestBed.resetTestingModule();
    cart().restoreSentOpenings('u2');
    expect(cart().sentOpening('box')).toBeUndefined();
    expect(sessionStorage.getItem(SENT_OPENINGS_KEY)).toBeNull();
    cart().sendOpening(x);
    cart().forgetSentOpenings();
    expect(sessionStorage.getItem(SENT_OPENINGS_KEY)).toBeNull();
  });
});
