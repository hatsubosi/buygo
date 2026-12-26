import { Dialog } from '@angular/cdk/dialog';
import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, Router, convertToParamMap, provideRouter } from '@angular/router';
import { create, type MessageInitShape } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { Code, ConnectError } from '@connectrpc/connect';
import { NEVER, of } from 'rxjs';
import { afterEach, describe, expect, it, vi } from 'vitest';

import {
  ContactPlatform,
  ErrorDetailSchema,
  LifecycleStatus,
} from '../../core/api/gen/buygo/v1/common_pb';
import {
  BundleOpening,
  BundleSchema,
  GroupBuySchema,
  OrderItemStatus,
  OrderSchema,
  PickupTiming,
  PickupType,
  PricingMode,
  ProductSchema,
  type Bundle,
  type Order,
} from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { AuthService } from '../../core/auth/auth.service';
import { CART_STASH_KEY, GroupBuyCart } from '../../core/groupbuy/cart';
import { UiDialog } from '../../shared/ui/dialog/dialog.service';
import { UiToastService } from '../../shared/ui/toast/toast.service';
import { GroupBuyService } from '../../core/groupbuy/groupbuy.service';
import { EMPTY_PICKUP, OrderDraft } from '../../core/groupbuy/order-draft';
import { ConfirmPageComponent } from './confirm-page.component';
import { OpenBundleDialog, type OpenBundleData } from './open-bundle-dialog';
import { ProductPageComponent } from './product-page.component';
import { GroupBuyShop } from './shop.store';

const DAY = 24 * 60 * 60 * 1000;
const LETTERS = 'ABCDEFGHIJKL'.split('');
const id = (letter: string) => `s${letter}`;

function must<T>(value: T | null | undefined): T {
  if (value == null) throw new Error('missing');
  return value;
}

function groupBuy(
  o: {
    status?: LifecycleStatus;
    notice?: string;
    pickupTiming?: PickupTiming;
    pricingMode?: PricingMode;
  } = {},
) {
  const status = o.status ?? LifecycleStatus.OPEN;
  return create(GroupBuySchema, {
    id: 'g1',
    status,
    effectiveStatus: status,
    settings: {
      title: '公仔團',
      sourceCurrency: 'JPY',
      exchangeRate: '0.22',
      noticeText: o.notice ?? '',
      pickupTiming: o.pickupTiming ?? PickupTiming.AT_ARRIVAL,
      pricingMode: o.pricingMode,
      deadline: timestampFromDate(new Date(Date.now() + 15 * DAY)),
    },
  });
}

/** Claimed per letter; letters not named are nobody's. */
function count(
  n: number,
  claimed: Record<string, number>,
  o: { settled?: boolean; failed?: boolean } = {},
) {
  return {
    id: `b${n}`,
    number: n,
    pieces: Object.entries(claimed).map(([letter, c]) => ({ specId: id(letter), claimed: c })),
    ...o,
  };
}

/** 小美 claims A and B, seven others C to I: 9 of 12. */
const NINE = Object.fromEntries(LETTERS.slice(0, 9).map((l) => [l, 1]));

function box(
  o: {
    bundles?: ReturnType<typeof count>[];
    opening?: BundleOpening;
    max?: number;
    quantity?: number;
    limit?: number;
    vip?: boolean;
  } = {},
) {
  return create(ProductSchema, {
    id: 'box',
    name: '公仔盒',
    priceOriginal: '12000',
    priceFinal: 2640n,
    bundle: {
      opening: o.opening ?? BundleOpening.MEMBERS,
      maxBundles: o.max ?? 4,
      priceTotal: 2640n,
      bundles: o.bundles ?? [count(1, NINE)],
    },
    specs: LETTERS.map((l) => ({
      id: id(l),
      name: `${l} 款`,
      priceFinal: 220n,
      bundleQuantity: o.quantity ?? 1,
      perPersonLimit: o.limit,
    })),
  });
}

/** b1 as ListBundles answers it: 小美 owns it and holds A and B, 小華 holds C. */
function listed(
  o: { me?: boolean; settled?: boolean; fallen?: string[]; extra?: Record<string, string> } = {},
): Bundle[] {
  const xiaomei = { displayName: '小美', me: !!o.me };
  return [
    create(BundleSchema, {
      id: 'b1',
      productId: 'box',
      number: 1,
      owner: xiaomei,
      pieces: LETTERS.map((l) => ({
        specId: id(l),
        total: 1,
        shares: [
          ...(['A', 'B'].includes(l) ? [{ person: xiaomei, quantity: 1 }] : []),
          ...(l === 'C' ? [{ person: { displayName: '小華' }, quantity: 1 }] : []),
          ...(o.extra?.[l] ? [{ person: { displayName: o.extra[l] }, quantity: 1 }] : []),
          ...(o.fallen?.includes(l) ? [{ person: xiaomei, quantity: 1, fallback: true }] : []),
        ],
      })),
    }),
  ];
}

function item(letter: string, o: { bundle?: string; fallback?: boolean } = {}) {
  return {
    id: `i-${letter}-${o.bundle ?? 'b1'}${o.fallback ? '-f' : ''}`,
    specId: id(letter),
    bundleId: o.bundle ?? 'b1',
    bundleNumber: 1,
    productName: '公仔盒',
    specName: `${letter} 款`,
    quantity: 1,
    unitPrice: 220n,
    status: OrderItemStatus.UNORDERED,
    bundleFallback: !!o.fallback,
  };
}

function order(o: MessageInitShape<typeof OrderSchema> = {}): Order {
  return create(OrderSchema, {
    id: 'o1',
    groupBuyId: 'g1',
    contact: { platform: ContactPlatform.LINE, handle: 'xiaoming', note: '晚上' },
    ...o,
  } as MessageInitShape<typeof OrderSchema>);
}

/** Amounts that no arithmetic on the pieces would give: what is shown is the server's. */
const OWNED = {
  bundleId: 'b1',
  productId: 'box',
  productName: '公仔盒',
  number: 1,
  unclaimed: 3,
  claimedAmount: 441n,
  fallAmount: 661n,
  ownerTotal: 1103n,
};

function refusal(reason: string, o: { specId?: string; bundleId?: string; text?: string } = {}) {
  return new ConnectError(o.text ?? '伺服器的話', Code.FailedPrecondition, undefined, [
    {
      desc: ErrorDetailSchema,
      value: create(ErrorDetailSchema, {
        reason,
        specId: o.specId ?? '',
        bundleId: o.bundleId ?? '',
      }),
    },
  ]);
}

interface Options {
  gb?: ReturnType<typeof groupBuy>;
  product?: ReturnType<typeof box>;
  order?: Order;
  signedIn?: boolean;
  list?: Bundle[];
  /** The first read of the names fails. */
  listFails?: boolean;
}

async function setup(o: Options = {}) {
  const server = { product: o.product ?? box(), order: o.order, list: o.list ?? listed() };
  const groupBuys = {
    getGroupBuy: vi.fn(async () => ({
      groupBuy: o.gb ?? groupBuy(),
      products: [server.product],
    })),
    getMyGroupBuyOrder: vi.fn(async () => server.order),
    listBundles: vi.fn(async () => server.list),
    saveMyOrder: vi.fn(async () => ({ order: server.order, cancelled: false })),
    cancelMyBundle: vi.fn(async () => ({ order: undefined, cancelled: true })),
  };
  if (o.listFails) {
    groupBuys.listBundles.mockRejectedValueOnce(new ConnectError('x', Code.Internal));
  }
  const signedIn = signal(o.signedIn ?? true);
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: GroupBuyService, useValue: groupBuys },
      {
        provide: AuthService,
        useValue: {
          whenReady: () => Promise.resolve(),
          isAuthenticated: signedIn,
          user: () => (signedIn() ? { id: 'u1' } : null),
        },
      },
      {
        provide: ActivatedRoute,
        useValue: { paramMap: of(convertToParamMap({ id: 'g1', productId: 'box' })) },
      },
    ],
  });
  const router = TestBed.inject(Router);
  const navigate = vi.spyOn(router, 'navigate').mockResolvedValue(true);
  const navigateByUrl = vi.spyOn(router, 'navigateByUrl').mockResolvedValue(true);
  const toast = vi.spyOn(TestBed.inject(UiToastService), 'show');
  const fixture = TestBed.createComponent(ProductPageComponent);
  const settle = async () => {
    for (let i = 0; i < 2; i++) {
      fixture.detectChanges();
      await fixture.whenStable();
      await new Promise((r) => setTimeout(r));
    }
    fixture.detectChanges();
  };
  await settle();
  const el = fixture.nativeElement as HTMLElement;
  // Each piece of text apart: templates leave no space between elements.
  const words = (n: Node): string =>
    n.nodeType === Node.TEXT_NODE ? (n.textContent ?? '') : [...n.childNodes].map(words).join(' ');
  const text = (e: Element | null | undefined) => (e ? words(e).replace(/\s+/g, ' ').trim() : '');
  const bundle = (n = 1) => must(el.querySelector(`[data-bundle="b${n}"]`));
  const piece = (letter: string, n = 1) =>
    must(bundle(n).querySelector(`[data-piece="${id(letter)}"]`));
  const button = (name: string) =>
    [...document.querySelectorAll<HTMLButtonElement>('button')].find(
      (b) => b.getAttribute('aria-label') === name || b.textContent?.trim() === name,
    );
  const click = async (name: string) => {
    must(button(name)).click();
    await settle();
  };
  const cart = TestBed.inject(GroupBuyCart);
  return {
    el,
    groupBuys,
    server,
    navigate,
    navigateByUrl,
    settle,
    text,
    bundle,
    piece,
    button,
    click,
    cart,
    fixture,
    toast,
    signedIn,
  };
}

/** The member's own order here: one claim of D in b1. */
const MINE = () => order({ items: [item('D')] });

afterEach(() => {
  vi.useRealTimers();
  sessionStorage.clear();
  document.querySelectorAll('.cdk-overlay-container').forEach((c) => (c.innerHTML = ''));
});

describe('a bundle on its product page', () => {
  it('shows each bundle with its count, owner, pieces and who claimed them', async () => {
    const t = await setup({ order: MINE() });
    expect(t.text(t.el.querySelector('[data-testid="bundle-note"]'))).toBe('最多 4 套，已開 1 套');
    expect(t.text(t.bundle().querySelector('h2'))).toBe('第 1 套');
    expect(t.text(t.bundle().querySelector('[data-testid="tally"]'))).toBe('已認領 9 / 12');
    expect(t.text(t.bundle().querySelector('[data-testid="owner"]'))).toBe('主人 小美');
    expect(t.text(t.piece('A'))).toBe('A 款 NT$220 小美');
    // The price, with its 「VIP 價」 for a VIP, stays on one line.
    expect(getComputedStyle(must(t.piece('A').querySelector('.piece .muted'))).whiteSpace).toBe(
      'nowrap',
    );
    expect(t.text(t.piece('C'))).toBe('C 款 NT$220 小華');
    expect(t.text(t.piece('D'))).toBe('D 款 NT$220 你認領了 取消認領');
    expect(t.text(t.piece('J'))).toBe('J 款 NT$220 認領');
    expect(t.text(t.bundle().querySelector('[data-testid="rule"]'))).toBe(
      '先認領先得。截止時沒人認領的，會歸主人「小美」。',
    );
    expect(t.button('認領第 1 套的 J 款')).toBeDefined();
    expect(t.groupBuys.listBundles).toHaveBeenCalledWith('g1', 'box');
  });

  it('gives a guest the counts and no names, and reads none', async () => {
    const t = await setup({ signedIn: false });
    expect(t.groupBuys.listBundles).not.toHaveBeenCalled();
    expect(t.text(t.bundle().querySelector('[data-testid="tally"]'))).toBe('已認領 9 / 12');
    expect(t.bundle().querySelector('[data-testid="owner"]')).toBeNull();
    expect(t.el.textContent).not.toContain('小美');
    expect(t.text(t.piece('A'))).toBe('A 款 NT$220 已認領');
    expect(t.text(t.bundle().querySelector('[data-testid="rule"]'))).toBe(
      '先認領先得。截止時沒人認領的，會歸主人。',
    );
  });

  it('drops the names it had read when the reader signs out', async () => {
    const t = await setup();
    expect(t.text(t.piece('C'))).toContain('小華');
    t.signedIn.set(false);
    await t.settle();
    expect(t.el.textContent).not.toContain('小華');
    expect(t.el.textContent).not.toContain('小美');
  });

  it('sends a guest who claims to sign in and back, claiming nothing', async () => {
    const t = await setup({ signedIn: false });
    await t.click('認領第 1 套的 J 款');
    expect(t.navigate).toHaveBeenCalledWith(['/login'], {
      queryParams: { redirect: '/g/g1/p/box' },
    });
    expect(t.groupBuys.saveMyOrder).not.toHaveBeenCalled();
    expect(t.cart.pendingClaims()).toEqual([]);
    expect(sessionStorage.getItem(CART_STASH_KEY)).not.toContain('claims');
  });

  it('says so when the names cannot be read, keeps the counts and reads again', async () => {
    const t = await setup({ order: MINE(), listFails: true });
    expect(t.el.textContent).toContain('名稱讀不到');
    expect(t.text(t.bundle().querySelector('[data-testid="owner"]'))).toBe('主人 名稱讀不到');
    expect(t.text(t.piece('A'))).toBe('A 款 NT$220 名稱讀不到');
    expect(t.text(t.bundle().querySelector('[data-testid="tally"]'))).toBe('已認領 9 / 12');
    t.server.list = listed({ extra: { E: '阿哲' } });
    await t.click('再試一次');
    expect(t.el.textContent).not.toContain('名稱讀不到');
    expect(t.text(t.piece('E'))).toContain('阿哲');
  });

  it.each([
    [BundleOpening.MEMBERS, '還沒有人開套，你可以開第一套'],
    [BundleOpening.MANAGERS, '還沒有人開套，等主辦人開'],
  ])('says nobody has opened one (opening %s)', async (opening, words) => {
    const t = await setup({ product: box({ bundles: [], opening }), list: [] });
    expect(t.text(t.el.querySelector('[data-testid="empty"]'))).toBe(words);
    expect(t.text(t.el.querySelector('[data-testid="bundle-note"]'))).toBe(
      '最多 4 套，還沒有人開套',
    );
    expect(!!t.button('開新的一套（我當主人）')).toBe(opening === BundleOpening.MEMBERS);
  });

  it('offers no new bundle when the product is full, and says so', async () => {
    const t = await setup({ product: box({ max: 1 }) });
    expect(t.button('開新的一套（我當主人）')).toBeUndefined();
    expect(t.text(t.el.querySelector('[data-testid="full"]'))).toBe('已經開滿 1 套了。');
  });

  it('counts a failed bundle neither as open nor against the maximum', async () => {
    const t = await setup({
      product: box({ max: 1, bundles: [count(1, NINE, { failed: true, settled: true })] }),
    });
    expect(t.text(t.bundle().querySelector('[data-testid="state"]'))).toBe('這一套失敗，不收錢');
    expect(t.bundle().querySelectorAll('button')).toHaveLength(0);
    expect(t.button('開新的一套（我當主人）')).toBeDefined();
  });

  it('writes 正在結算 after the deadline, with no buttons, and reads once more in a minute', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    const t = await setup({ gb: groupBuy({ status: LifecycleStatus.CLOSED }), order: MINE() });
    expect(t.text(t.bundle().querySelector('[data-testid="state"]'))).toBe('正在結算');
    expect(t.bundle().querySelectorAll('button')).toHaveLength(0);
    expect(t.button('開新的一套（我當主人）')).toBeUndefined();
    expect(t.groupBuys.getGroupBuy).toHaveBeenCalledTimes(1);
    t.server.product = box({ bundles: [count(1, NINE, { settled: true })] });
    t.server.list = listed({ fallen: ['J', 'K', 'L'] });
    await vi.advanceTimersByTimeAsync(60_000);
    await t.settle();
    expect(t.groupBuys.getGroupBuy).toHaveBeenCalledTimes(2);
    expect(t.text(t.bundle().querySelector('[data-testid="state"]'))).toBe('已結算');
    expect(t.text(t.piece('J'))).toBe('J 款 NT$220 小美 歸主人');
    await vi.advanceTimersByTimeAsync(120_000);
    expect(t.groupBuys.getGroupBuy).toHaveBeenCalledTimes(2);
  });

  it('says the organizer ordered it when settled while the group buy is open', async () => {
    const t = await setup({ product: box({ bundles: [count(1, NINE, { settled: true })] }) });
    expect(t.text(t.bundle().querySelector('[data-testid="state"]'))).toBe(
      '主辦人已經下單，這一套不再收認領',
    );
    expect(t.bundle().querySelectorAll('button')).toHaveLength(0);
  });

  it('tells a first-time claimer their name will be seen, and nobody who has claimed', async () => {
    const t = await setup({ order: order() });
    expect(t.text(t.el.querySelector('[data-testid="name-note"]'))).toBe(
      '你的名稱會顯示給登入的人看',
    );
    TestBed.resetTestingModule();
    const u = await setup({ order: MINE() });
    expect(u.el.querySelector('[data-testid="name-note"]')).toBeNull();
  });

  it('draws no 照下單時的單價 line for claims at an earlier price', async () => {
    const t = await setup({ order: order({ items: [{ ...item('D'), unitPrice: 200n }] }) });
    expect(t.el.textContent).not.toContain('照下單時的單價');
  });
});

describe('claiming a piece', () => {
  it('saves that one line at once with the order’s contact, then shows fresh counts', async () => {
    const t = await setup({ order: MINE() });
    t.groupBuys.saveMyOrder.mockImplementationOnce(async () => {
      t.server.order = order({ items: [item('D'), item('J')] });
      t.server.product = box({ bundles: [count(1, { ...NINE, J: 1 })] });
      return { order: t.server.order, cancelled: false };
    });
    await t.click('認領第 1 套的 J 款');
    expect(t.groupBuys.saveMyOrder.mock.calls).toEqual([
      [
        {
          groupBuyId: 'g1',
          items: [{ specId: 'sJ', bundleId: 'b1', quantity: 1 }],
          contact: { platform: ContactPlatform.LINE, handle: 'xiaoming', note: '晚上' },
        },
      ],
    ]);
    expect(t.text(t.piece('J'))).toBe('J 款 NT$220 你認領了 取消認領');
    expect(t.text(t.bundle().querySelector('[data-testid="tally"]'))).toBe('已認領 10 / 12');
    expect(t.toast.mock.calls).toEqual([['已認領 J 款']]);
  });

  it('claims in the bundle whose button was pressed', async () => {
    const t = await setup({
      product: box({ bundles: [count(1, NINE), count(2, {})] }),
      order: MINE(),
    });
    await t.click('認領第 2 套的 J 款');
    expect(t.groupBuys.saveMyOrder.mock.calls[0]).toEqual([
      expect.objectContaining({ items: [{ specId: 'sJ', bundleId: 'b2', quantity: 1 }] }),
    ]);
  });

  it('drops a claim by saving a total of 0 for that piece only', async () => {
    const t = await setup({ order: order({ items: [item('D'), item('E')] }) });
    await t.click('取消認領第 1 套的 D 款');
    expect(t.groupBuys.saveMyOrder.mock.calls[0]).toEqual([
      expect.objectContaining({ items: [{ specId: 'sD', bundleId: 'b1', quantity: 0 }] }),
    ]);
  });

  it('steps a piece that comes more than once by its total in that bundle', async () => {
    const t = await setup({
      product: box({ quantity: 3, bundles: [count(1, { A: 2 })] }),
      order: order({ items: [item('A')] }),
      list: [],
    });
    expect(t.text(t.piece('A').querySelector('[data-testid="count"]'))).toBe('2 / 3');
    await t.click('增加 第 1 套的 A 款');
    expect(t.groupBuys.saveMyOrder.mock.calls[0]).toEqual([
      expect.objectContaining({ items: [{ specId: 'sA', bundleId: 'b1', quantity: 2 }] }),
    ]);
  });

  it('goes back to the saved number on the stepper after a refusal', async () => {
    const t = await setup({
      product: box({ quantity: 3, bundles: [count(1, { A: 1 })] }),
      order: order({ items: [item('A')] }),
      list: [],
    });
    t.groupBuys.saveMyOrder.mockRejectedValueOnce(refusal('NOT_OPEN'));
    await t.click('增加 第 1 套的 A 款');
    expect(t.piece('A').querySelector('input')?.value).toBe('1');
  });

  it('stops at the per-person limit and says so', async () => {
    const u = await setup({
      product: box({ limit: 1, bundles: [count(1, NINE), count(2, {})] }),
      order: order({ items: [item('J')] }),
    });
    expect(u.button('認領第 2 套的 J 款')?.disabled).toBe(true);
    expect(u.text(u.piece('J', 2))).toContain('每人限購 1');
  });

  it.each([
    ['QUANTITY_EXCEEDED', { specId: 'sJ', bundleId: 'b1' }, 'J 款剛剛被認領了。'],
    ['BUNDLE_SETTLED', { bundleId: 'b1' }, '第 1 套已經結算，不能再改。'],
    ['CONFLICT', {}, '剛剛有人改過，請再看一次。'],
    ['NOT_OPEN', { text: '團購目前沒有開放下單' }, '團購目前沒有開放下單'],
    ['PER_PERSON_LIMIT', { specId: 'sJ', text: '每人最多 1 個' }, '每人最多 1 個'],
    [
      'BUNDLE_OWNER',
      { bundleId: 'b1', text: '你開的這一套至少要留 1 個' },
      '你開的這一套至少要留 1 個',
    ],
    ['', { text: '這一套已經失敗' }, '這一套已經失敗'],
  ])('writes the sentence for %s and reads the bundle again', async (reason, o, words) => {
    const t = await setup({ order: MINE() });
    t.groupBuys.saveMyOrder.mockImplementationOnce(async () => {
      t.server.product = box({ bundles: [count(1, { ...NINE, J: 1 })] });
      t.server.list = listed({ extra: { J: '阿哲' } });
      throw refusal(reason, o);
    });
    await t.click('認領第 1 套的 J 款');
    expect(t.text(t.bundle().querySelector('[role="alert"]'))).toBe(words);
    expect(t.text(t.piece('J'))).toBe('J 款 NT$220 阿哲');
    expect(t.text(t.bundle().querySelector('[data-testid="tally"]'))).toBe('已認領 10 / 12');
  });

  it.each([
    ['the member has no order here yet', undefined, groupBuy()],
    ['there is a notice to agree to', MINE(), groupBuy({ notice: '請先讀' })],
    ['a pickup has to be chosen', MINE(), groupBuy({ pickupTiming: PickupTiming.AT_ORDER })],
  ])('waits for the ordering steps when %s', async (_why, mine, gb) => {
    const t = await setup({ gb, order: mine });
    await t.click('認領第 1 套的 J 款');
    expect(t.groupBuys.saveMyOrder).not.toHaveBeenCalled();
    expect(t.cart.pendingClaims()).toEqual([{ specId: 'sJ', bundleId: 'b1', quantity: 1 }]);
    expect(t.el.textContent).toContain('送出訂單後才算認領');
    const next = must(
      [...t.el.querySelectorAll<HTMLButtonElement>('.bar button')].find((b) =>
        b.textContent?.includes('下一步'),
      ),
    );
    next.click();
    expect(t.navigateByUrl).toHaveBeenCalled();
    // Taken back before it is sent.
    await t.click('取消認領第 1 套的 J 款');
    expect(t.cart.pendingClaims()).toEqual([]);
  });

  it('saves at once with a pickup already on the order', async () => {
    const t = await setup({
      gb: groupBuy({ pickupTiming: PickupTiming.AT_ORDER }),
      order: order({ pickup: { type: PickupType.SELF } }),
    });
    await t.click('認領第 1 套的 J 款');
    expect(t.groupBuys.saveMyOrder).toHaveBeenCalledTimes(1);
  });
});

describe('the owner’s own bundle', () => {
  const owned = (o: Record<string, unknown> = {}) =>
    order({
      items: [item('A'), item('B')],
      bundles: [{ ...OWNED, selfOpened: true, ...o }],
    });
  const mine = (t: Awaited<ReturnType<typeof setup>>) =>
    t.bundle().querySelector('[data-testid="owned"]');
  const lines = (t: Awaited<ReturnType<typeof setup>>) =>
    [...must(mine(t)).querySelectorAll('p')].map((p) => t.text(p));

  it('shows the three amounts as the server has them', async () => {
    const t = await setup({ order: owned({ othersClaimed: true }) });
    expect(lines(t)).toEqual([
      '你是第 1 套的主人',
      '截止時沒人認領的會歸你：3 個，NT$661。',
      '你認領的 NT$441，加上歸你的，照現在的認領，這一套你要付 NT$1,103。',
      '已經有人認領這一套，你不能退出。要換主人，請聯絡主辦人。',
    ]);
    expect(t.button('取消這一套')).toBeUndefined();
  });

  it('says what will fall while settling, and what fell once settled', async () => {
    const t = await setup({ gb: groupBuy({ status: LifecycleStatus.CLOSED }), order: owned() });
    expect(lines(t)[1]).toBe('正在結算，會歸你 3 個，NT$661');
    TestBed.resetTestingModule();
    const u = await setup({
      gb: groupBuy({ status: LifecycleStatus.CLOSED }),
      product: box({ bundles: [count(1, NINE, { settled: true })] }),
      order: order({
        items: [item('A'), item('J', { fallback: true }), item('K', { fallback: true })],
        bundles: [{ ...OWNED, unclaimed: 0, settled: true }],
      }),
    });
    expect(lines(u).slice(1)).toEqual([
      '沒人認領、歸你的：2 個，NT$661。',
      '你認領的 NT$441，加上歸你的，這一套你要付 NT$1,103。',
    ]);
  });

  it('has no owner block for anyone else', async () => {
    const t = await setup({ order: MINE() });
    expect(mine(t)).toBeNull();
    expect(t.button('取消這一套')).toBeUndefined();
  });

  it('keeps the last claim of a self-opened bundle', async () => {
    const t = await setup({
      order: order({ items: [item('A')], bundles: [{ ...OWNED, selfOpened: true }] }),
    });
    expect(t.button('取消認領第 1 套的 A 款')).toBeUndefined();
    expect(t.text(t.piece('A'))).toContain('你開的這一套至少要留 1 個。都不要的話，請取消這一套。');
  });

  it('lets an appointed owner drop their last claim', async () => {
    const t = await setup({ order: order({ items: [item('A')], bundles: [OWNED] }) });
    expect(t.button('取消認領第 1 套的 A 款')).toBeDefined();
  });

  it('cancels only after saying what goes with it', async () => {
    const t = await setup({ order: owned({ canCancel: true }) });
    await t.click('取消這一套');
    const dialog = must(document.querySelector('ui-dialog-frame'));
    expect(t.text(dialog.querySelector('h3'))).toBe('取消第 1 套？');
    expect(t.text(dialog.querySelector('p'))).toBe(
      '你認領的 2 個也會一起取消。你的訂單沒有其他商品，會一起取消。',
    );
    expect(t.groupBuys.cancelMyBundle).not.toHaveBeenCalled();
    t.groupBuys.cancelMyBundle.mockImplementationOnce(async () => {
      t.server.order = undefined;
      t.server.product = box({ bundles: [] });
      return { order: undefined, cancelled: true };
    });
    must(
      [...dialog.querySelectorAll('button')].find((b) => b.textContent?.trim() === '取消這一套'),
    ).click();
    await t.settle();
    await new Promise((r) => setTimeout(r, 200));
    await t.settle();
    expect(t.groupBuys.cancelMyBundle.mock.calls).toEqual([['b1']]);
    expect(t.el.querySelector('[data-bundle="b1"]')).toBeNull();
  });

  it('does not say the order goes when something else stays on it', async () => {
    const t = await setup({
      order: order({
        items: [item('A'), item('D', { bundle: 'b2' })],
        bundles: [{ ...OWNED, canCancel: true }],
      }),
    });
    await t.click('取消這一套');
    expect(t.text(document.querySelector('ui-dialog-frame p'))).toBe('你認領的 1 個也會一起取消。');
  });

  it('keeps the dialog with the reason when the cancel is refused', async () => {
    const t = await setup({ order: owned({ canCancel: true }) });
    t.groupBuys.cancelMyBundle.mockRejectedValueOnce(
      refusal('BUNDLE_OWNER', { text: '這一套已經有別人認領，不能取消，請聯絡主辦人' }),
    );
    await t.click('取消這一套');
    must(
      [...document.querySelectorAll<HTMLButtonElement>('ui-dialog-frame button')].find(
        (b) => b.textContent?.trim() === '取消這一套',
      ),
    ).click();
    await t.settle();
    expect(t.text(document.querySelector('ui-dialog-frame [role="alert"]'))).toBe(
      '這一套已經有別人認領，不能取消，請聯絡主辦人',
    );
    expect(t.groupBuys.getGroupBuy).toHaveBeenCalledTimes(2);
  });
});

describe('opening a new bundle', () => {
  const dialog = () => must(document.querySelector('ui-dialog-frame'));
  const confirm = () =>
    must(
      [...dialog().querySelectorAll('button')].find(
        (b) => b.textContent?.trim() === '開這一套，我當主人',
      ),
    );

  async function choose(o: Options = {}) {
    const t = await setup({ order: order(), ...o });
    await t.click('開新的一套（我當主人）');
    await t.click('增加 A 款');
    await t.click('增加 B 款');
    return t;
  }

  it('opens as a sheet on phones', async () => {
    const t = await setup({ order: order() });
    const open = vi
      .spyOn(TestBed.inject(UiDialog), 'open')
      .mockReturnValue({ closed: NEVER } as never);
    await t.click('開新的一套（我當主人）');
    expect(open).toHaveBeenCalledExactlyOnceWith(
      OpenBundleDialog,
      expect.objectContaining({ size: 'form', sheetOnPhone: true }),
    );
  });

  it('says what the owner takes on, with estimates, before anything is sent', async () => {
    const t = await setup({ order: order() });
    await t.click('開新的一套（我當主人）');
    expect(confirm().disabled).toBe(true);
    expect(t.text(dialog().querySelector('[data-testid="pick-one"]'))).toBe(
      '至少認領 1 個才能開套。',
    );
    await t.click('增加 A 款');
    await t.click('增加 B 款');
    const paragraphs = [...dialog().querySelectorAll('.ui-dialog__body p')].map((p) => t.text(p));
    expect(t.text(dialog().querySelector('h3'))).toBe('開新的一套');
    expect(paragraphs).toEqual([
      '你當主人。截止時沒有人認領的子項目會歸你，也由你付這部分的錢。',
      '你認領 2 個，約 NT$440（估計）。如果都沒有人認領，照現在的價格你最多要付 NT$2,640（估計）。',
      '主辦人也可能在截止前先下單，那時沒有人認領的就會歸你。',
      '你的名稱會顯示給登入的人看',
    ]);
    expect(dialog().querySelector('[data-testid="pick-one"]')).toBeNull();
    expect(t.button('先不要')).toBeDefined();
    expect(t.groupBuys.saveMyOrder).not.toHaveBeenCalled();
  });

  it('keeps what opening means around the list, which alone scrolls', async () => {
    const t = await setup({ order: order() });
    await t.click('開新的一套（我當主人）');
    const body = must(dialog().querySelector('.ui-dialog__body'));
    const blocks = [...body.children].map((c) =>
      c.matches('ul') ? 'list' : (c.getAttribute('data-testid') ?? t.text(c).slice(0, 4)),
    );
    expect(blocks.slice(0, 3)).toEqual(['你當主人', 'list', 'estimate']);
    // The buttons follow the body, outside what can scroll.
    expect(body.compareDocumentPosition(confirm()) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(body.contains(confirm())).toBe(false);
    const list = getComputedStyle(must(body.querySelector('ul')));
    expect([list.overflowY, list.flexShrink, list.minHeight]).toEqual(['auto', '1', '96px']);
  });

  it('sends the new bundle with its claims and no other item', async () => {
    const t = await choose();
    confirm().click();
    await t.settle();
    expect(t.groupBuys.saveMyOrder.mock.calls).toEqual([
      [
        {
          groupBuyId: 'g1',
          items: [],
          openBundles: [
            {
              id: expect.stringMatching(/^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab]/),
              productId: 'box',
              pieces: [
                { specId: 'sA', quantity: 1 },
                { specId: 'sB', quantity: 1 },
              ],
            },
          ],
          contact: { platform: ContactPlatform.LINE, handle: 'xiaoming', note: '晚上' },
        },
      ],
    ]);
  });

  const sentIds = (t: Awaited<ReturnType<typeof setup>>) =>
    (t.groupBuys.saveMyOrder.mock.calls as unknown as [{ openBundles: { id: string }[] }][]).map(
      ([r]) => r.openBundles[0].id,
    );

  it('tries again with the same ID after a lost answer, also from a new dialog', async () => {
    const t = await choose();
    t.groupBuys.saveMyOrder.mockRejectedValue(new ConnectError('x', Code.Unavailable));
    confirm().click();
    await t.settle();
    confirm().click();
    await t.settle();
    await t.click('先不要');
    await new Promise((r) => setTimeout(r, 200));
    await t.settle();
    await t.click('開新的一套（我當主人）');
    await t.click('增加 A 款');
    confirm().click();
    await t.settle();
    const ids = sentIds(t);
    expect(ids).toHaveLength(3);
    expect(new Set(ids).size).toBe(1);
  });

  it('takes another ID once the bundle with the first one is there', async () => {
    const t = await choose();
    t.groupBuys.saveMyOrder.mockImplementationOnce(async () => {
      t.server.product = box({
        bundles: [count(1, NINE), { ...count(2, {}), id: sentIds(t)[0] }],
      });
      throw new ConnectError('x', Code.Unavailable);
    });
    confirm().click();
    await t.settle();
    await t.click('先不要');
    await new Promise((r) => setTimeout(r, 200));
    await t.settle();
    await t.click('開新的一套（我當主人）');
    await t.click('增加 A 款');
    confirm().click();
    await t.settle();
    const ids = sentIds(t);
    expect(ids[1]).not.toBe(ids[0]);
  });

  it('writes the sentence for a full product in the dialog, with fresh counts behind', async () => {
    const t = await choose({ product: box({ max: 2 }) });
    t.groupBuys.saveMyOrder.mockRejectedValueOnce(refusal('BUNDLE_LIMIT'));
    confirm().click();
    await t.settle();
    expect(t.text(dialog().querySelector('[role="alert"]'))).toBe('已經開滿 2 套了。');
  });

  it('waits for the ordering steps without an order, and can be taken back', async () => {
    const t = await choose({ order: undefined });
    confirm().click();
    await t.settle();
    await new Promise((r) => setTimeout(r, 200));
    await t.settle();
    expect(t.groupBuys.saveMyOrder).not.toHaveBeenCalled();
    expect(t.cart.openings()).toEqual([
      expect.objectContaining({
        productId: 'box',
        pieces: [
          { specId: 'sA', quantity: 1 },
          { specId: 'sB', quantity: 1 },
        ],
      }),
    ]);
    const waiting = must(t.el.querySelector('[data-testid="opening"]'));
    expect(t.text(waiting)).toContain('A 款 ×1、B 款 ×1');
    expect(t.text(waiting)).toContain('送出訂單後才算認領');
    expect(t.button('開新的一套（我當主人）')).toBeUndefined();
    await t.click('不開這一套');
    expect(t.cart.openings()).toEqual([]);
  });

  it('sends a guest to sign in', async () => {
    const t = await setup({ signedIn: false });
    await t.click('開新的一套（我當主人）');
    expect(t.navigate).toHaveBeenCalledWith(['/login'], {
      queryParams: { redirect: '/g/g1/p/box' },
    });
    expect(document.querySelector('ui-dialog-frame')).toBeNull();
  });
});

/** The dialog's way out has an animation: wait for it. */
async function left(t: { settle: () => Promise<void> }) {
  await t.settle();
  await new Promise((r) => setTimeout(r, 200));
  await t.settle();
}

describe('an opening whose answer was lost', () => {
  const lost = () => new ConnectError('x', Code.Unavailable);
  const dialog = () => document.querySelector('ui-dialog-frame');
  const inDialog = (name: string) =>
    [...must(dialog()).querySelectorAll('button')].find(
      (b) => (b.getAttribute('aria-label') ?? b.textContent?.trim()) === name,
    );
  const UNSURE = '不確定剛才那一次有沒有開成。確認之前不能改認領的子項目，請再試一次。';
  interface Sent {
    openBundles: { id: string; pieces: { specId: string; quantity: number }[] }[];
  }
  const sent = (t: Awaited<ReturnType<typeof setup>>) =>
    (t.groupBuys.saveMyOrder.mock.calls as unknown as [Sent][]).map(([r]) => r.openBundles[0]);

  async function chooseA(o: Options = {}) {
    const t = await setup({ order: order(), ...o });
    await t.click('開新的一套（我當主人）');
    await t.click('增加 A 款');
    return t;
  }

  async function press(t: Awaited<ReturnType<typeof setup>>, name: string) {
    must(inDialog(name)).click();
    await t.settle();
  }

  /** The server stored what was sent, then the answer got lost. */
  function storedThenLost(t: Awaited<ReturnType<typeof setup>>) {
    t.groupBuys.saveMyOrder.mockImplementationOnce(async () => {
      const id = sent(t)[0].id;
      t.server.list = [
        ...listed(),
        create(BundleSchema, { id, number: 2, owner: { displayName: '我', me: true } }),
      ];
      t.server.order = order({ items: [item('A', { bundle: id })] });
      t.server.product = box({ bundles: [count(1, NINE), { ...count(2, { A: 1 }), id }] });
      throw lost();
    });
  }

  it('is taken as opened when the read finds the bundle', async () => {
    const t = await chooseA();
    storedThenLost(t);
    await press(t, '開這一套，我當主人');
    await left(t);
    expect(dialog()).toBeNull();
    expect(t.toast.mock.calls).toEqual([['已開新的一套']]);
    expect(sent(t)).toHaveLength(1);
    expect(t.el.querySelectorAll('[data-bundle]')).toHaveLength(2);
  });

  it('lets the choice change once the read shows there is none, under the same ID', async () => {
    const t = await chooseA();
    t.groupBuys.saveMyOrder.mockRejectedValueOnce(lost());
    await press(t, '開這一套，我當主人');
    expect(inDialog('減少 A 款')?.disabled).toBe(false);
    await press(t, '減少 A 款');
    await press(t, '增加 B 款');
    await press(t, '開這一套，我當主人');
    expect(sent(t).map((o) => o.pieces)).toEqual([
      [{ specId: 'sA', quantity: 1 }],
      [{ specId: 'sB', quantity: 1 }],
    ]);
    expect(sent(t)[1].id).toBe(sent(t)[0].id);
  });

  it('locks the choice while the read fails too, and sends the same again', async () => {
    const t = await chooseA();
    t.groupBuys.saveMyOrder.mockRejectedValue(lost());
    t.groupBuys.listBundles.mockRejectedValue(lost());
    await press(t, '開這一套，我當主人');
    expect(t.text(must(dialog()).querySelector('[role="alert"]'))).toBe(UNSURE);
    expect(inDialog('增加 B 款')?.disabled).toBe(true);
    expect(inDialog('減少 A 款')?.disabled).toBe(true);
    expect(inDialog('開這一套，我當主人')).toBeUndefined();
    await press(t, '再試一次');
    expect(sent(t)).toHaveLength(2);
    expect(sent(t)[1]).toEqual(sent(t)[0]);
    // A refusal of the second try says nothing about the first.
    t.groupBuys.saveMyOrder.mockRejectedValue(refusal('CONFLICT'));
    await press(t, '再試一次');
    expect(inDialog('增加 B 款')?.disabled).toBe(true);
    expect(sent(t)[2]).toEqual(sent(t)[0]);
    // The read works again and has no such bundle: the choice is free.
    t.groupBuys.listBundles.mockResolvedValue(listed());
    await press(t, '再試一次');
    expect(inDialog('增加 B 款')?.disabled).toBe(false);
  });

  it('stays locked in a new dialog until a read succeeds', async () => {
    const t = await chooseA();
    t.groupBuys.saveMyOrder.mockRejectedValue(lost());
    t.groupBuys.listBundles.mockRejectedValue(lost());
    await press(t, '開這一套，我當主人');
    await press(t, '先不要');
    await left(t);
    await t.click('開新的一套（我當主人）');
    expect(inDialog('增加 B 款')?.disabled).toBe(true);
    expect(must(dialog()).querySelector('input')?.value).toBe('1');
    await press(t, '再試一次');
    expect(sent(t)[1]).toEqual(sent(t)[0]);
    await press(t, '先不要');
    await left(t);
    t.groupBuys.listBundles.mockResolvedValue(listed());
    await t.click('開新的一套（我當主人）');
    expect(inDialog('增加 B 款')?.disabled).toBe(false);
  });
});

describe('taking back a claim', () => {
  const pickupGroup = () => groupBuy({ pickupTiming: PickupTiming.AT_ORDER });
  const picked = (items: ReturnType<typeof item>[]) =>
    order({ items, pickup: { type: PickupType.SELF } });
  const other = item('K', { bundle: 'b9' });

  it('only empties the cart of a claim that waits there, pickup chosen since or not', async () => {
    const t = await setup({ gb: pickupGroup(), order: order({ items: [other] }) });
    await t.click('認領第 1 套的 J 款');
    t.server.order = picked([other]);
    await TestBed.inject(GroupBuyShop).load('g1');
    await t.settle();
    await t.click('取消認領第 1 套的 J 款');
    expect(t.groupBuys.saveMyOrder).not.toHaveBeenCalled();
    expect(t.cart.pendingClaims()).toEqual([]);
    expect(t.cart.desired()).toEqual([]);
    expect(t.text(t.piece('J'))).toBe('J 款 NT$220 認領');
  });

  it('asks the server to drop a saved claim, whatever a new claim would need', async () => {
    const t = await setup({ gb: pickupGroup(), order: order({ items: [item('D'), other] }) });
    await t.click('取消認領第 1 套的 D 款');
    expect(t.groupBuys.saveMyOrder.mock.calls[0]).toEqual([
      expect.objectContaining({ items: [{ specId: 'sD', bundleId: 'b1', quantity: 0 }] }),
    ]);
    expect(t.cart.pendingClaims()).toEqual([]);
  });

  it('ends at 0 on the server and nothing waiting when a piece has both', async () => {
    const t = await setup({
      product: box({ quantity: 3, bundles: [count(1, { A: 1 })] }),
      order: picked([item('A'), other]),
      list: [],
    });
    t.cart.setClaim('sA', 'b1', 2);
    await t.settle();
    t.groupBuys.saveMyOrder.mockImplementationOnce(async () => {
      t.server.order = picked([other]);
      t.server.product = box({ quantity: 3, bundles: [count(1, {})] });
      return { order: t.server.order, cancelled: false };
    });
    // The waiting one first: nothing is sent for it.
    await t.click('減少 第 1 套的 A 款');
    expect(t.groupBuys.saveMyOrder).not.toHaveBeenCalled();
    await t.click('減少 第 1 套的 A 款');
    expect(t.groupBuys.saveMyOrder.mock.calls).toEqual([
      [expect.objectContaining({ items: [{ specId: 'sA', bundleId: 'b1', quantity: 0 }] })],
    ]);
    expect(t.cart.pendingClaims()).toEqual([]);
  });

  it('forgets a waiting change of a claim it drops on the server', async () => {
    const t = await setup({
      product: box({ quantity: 3, bundles: [count(1, { A: 2 })] }),
      order: picked([{ ...item('A'), quantity: 2 }, other]),
      list: [],
    });
    // One less waits in the cart, under the two the server holds.
    t.cart.setClaim('sA', 'b1', 1);
    await t.settle();
    t.groupBuys.saveMyOrder.mockImplementationOnce(async () => {
      t.server.order = picked([other]);
      t.server.product = box({ quantity: 3, bundles: [count(1, {})] });
      return { order: t.server.order, cancelled: false };
    });
    await t.click('減少 第 1 套的 A 款');
    expect(t.groupBuys.saveMyOrder.mock.calls).toEqual([
      [expect.objectContaining({ items: [{ specId: 'sA', bundleId: 'b1', quantity: 0 }] })],
    ]);
    expect(t.cart.pendingClaims()).toEqual([]);
    expect(t.cart.desired()).toEqual([]);
  });

  describe('that is all the order has', () => {
    const confirm = () =>
      [...document.querySelectorAll<HTMLButtonElement>('ui-dialog-frame button')].find(
        (b) => b.textContent?.trim() === '取消訂單',
      );

    it('asks first as cancelling an order does, and says the order is gone', async () => {
      const t = await setup({ order: order({ items: [item('D')] }) });
      await t.click('取消認領第 1 套的 D 款');
      expect(t.text(document.querySelector('ui-dialog-frame h3'))).toBe('取消這張訂單？');
      expect(t.text(document.querySelector('ui-dialog-frame p'))).toBe(
        '訂單與還沒確認的付款紀錄會一起刪除，不能復原；之後想買要重新下單。',
      );
      expect(t.groupBuys.saveMyOrder).not.toHaveBeenCalled();
      t.groupBuys.saveMyOrder.mockImplementationOnce(async () => {
        t.server.order = undefined;
        return { order: undefined, cancelled: true };
      });
      must(confirm()).click();
      await left(t);
      expect(t.groupBuys.saveMyOrder.mock.calls).toEqual([
        [expect.objectContaining({ items: [{ specId: 'sD', bundleId: 'b1', quantity: 0 }] })],
      ]);
      expect(t.toast.mock.calls).toEqual([['已取消訂單']]);
      expect(t.button('認領第 1 套的 J 款')).toBeDefined();
    });

    it('sends nothing when the member keeps the order', async () => {
      const t = await setup({ order: order({ items: [item('D')] }) });
      await t.click('取消認領第 1 套的 D 款');
      await t.click('取消');
      await left(t);
      expect(t.groupBuys.saveMyOrder).not.toHaveBeenCalled();
    });

    it('does not ask an owner, whose emptied order stays', async () => {
      const t = await setup({ order: order({ items: [item('D')], bundles: [OWNED] }) });
      await t.click('取消認領第 1 套的 D 款');
      expect(t.groupBuys.saveMyOrder).toHaveBeenCalledTimes(1);
    });
  });
});

describe('only the owner’s own bundle', () => {
  it('has the block and the cancel control, among several', async () => {
    const t = await setup({
      product: box({ bundles: [count(1, {}), count(2, {}), count(3, {})] }),
      order: order({ bundles: [{ ...OWNED, bundleId: 'b2', number: 2, canCancel: true }] }),
    });
    expect([1, 2, 3].map((n) => !!t.bundle(n).querySelector('[data-testid="owned"]'))).toEqual([
      false,
      true,
      false,
    ]);
    expect([1, 2, 3].map((n) => t.bundle(n).textContent?.includes('取消這一套'))).toEqual([
      false,
      true,
      false,
    ]);
  });

  const down = (t: Awaited<ReturnType<typeof setup>>) =>
    must(t.button('減少 第 1 套的 A 款')).disabled;
  const three = async (items: ReturnType<typeof item>[], bundles: (typeof OWNED)[]) =>
    setup({
      product: box({ quantity: 3, bundles: [count(1, { A: 1, B: 1 })] }),
      order: order({ items, bundles }),
      list: [],
    });

  it('keeps the owner’s last claim on a piece that comes more than once', async () => {
    const t = await three([item('A')], [{ ...OWNED, selfOpened: true }] as never);
    expect(down(t)).toBe(true);
  });

  it.each([
    ['someone who is not the owner', [item('A')], []],
    ['an owner who holds another claim there', [item('A'), item('B')], [OWNED]],
  ])('lets %s drop it', async (_who, items, bundles) => {
    const t = await three(
      items,
      bundles.map((b) => ({ ...b, selfOpened: true })),
    );
    expect(down(t)).toBe(false);
  });

  it('is nobody’s to see once the reader signed out', async () => {
    const t = await setup({
      order: order({ items: [item('D')], bundles: [{ ...OWNED, canCancel: true }] }),
    });
    expect(t.el.textContent).toContain('NT$1,103');
    t.signedIn.set(false);
    await t.settle();
    expect(t.el.querySelector('[data-testid="owned"]')).toBeNull();
    expect(t.button('取消這一套')).toBeUndefined();
    expect(t.el.textContent).not.toContain('NT$1,103');
    expect(t.el.textContent).not.toContain('你認領了');
  });
});

describe('claiming without a pointer', () => {
  const focusAndClick = async (t: Awaited<ReturnType<typeof setup>>, name: string) => {
    must(t.button(name)).focus();
    await t.click(name);
    await t.settle();
  };

  it('keeps focus on the button that takes the pressed one’s place', async () => {
    const t = await setup({ order: MINE() });
    document.body.appendChild(t.fixture.nativeElement);
    t.groupBuys.saveMyOrder.mockImplementationOnce(async () => {
      t.server.order = order({ items: [item('D'), item('J')] });
      t.server.product = box({ bundles: [count(1, { ...NINE, J: 1 })] });
      return { order: t.server.order, cancelled: false };
    });
    await focusAndClick(t, '認領第 1 套的 J 款');
    expect(document.activeElement?.getAttribute('aria-label')).toBe('取消認領第 1 套的 J 款');
    t.groupBuys.saveMyOrder.mockImplementationOnce(async () => {
      t.server.order = MINE();
      t.server.product = box();
      return { order: t.server.order, cancelled: false };
    });
    await focusAndClick(t, '取消認領第 1 套的 J 款');
    expect(document.activeElement?.getAttribute('aria-label')).toBe('認領第 1 套的 J 款');
    t.fixture.nativeElement.remove();
  });

  it('keeps focus on the row when someone else got the piece', async () => {
    const t = await setup({ order: MINE() });
    document.body.appendChild(t.fixture.nativeElement);
    t.groupBuys.saveMyOrder.mockImplementationOnce(async () => {
      t.server.product = box({ bundles: [count(1, { ...NINE, J: 1 })] });
      throw refusal('QUANTITY_EXCEEDED', { specId: 'sJ', bundleId: 'b1' });
    });
    const toast = vi.spyOn(TestBed.inject(UiToastService), 'error');
    await focusAndClick(t, '認領第 1 套的 J 款');
    expect(document.activeElement).toBe(t.piece('J'));
    expect(toast.mock.calls).toEqual([['J 款剛剛被認領了。']]);
    t.fixture.nativeElement.remove();
  });

  it('ties the per-person limit to the button it disables', async () => {
    const t = await setup({
      product: box({ limit: 1, bundles: [count(1, NINE), count(2, {})] }),
      order: order({ items: [item('J')] }),
    });
    const button = must(t.button('認領第 2 套的 J 款'));
    const why = button.getAttribute('aria-describedby') ?? '';
    expect(t.text(t.el.querySelector(`[id="${why}"]`))).toBe('每人限購 1');
    expect(t.button('認領第 1 套的 J 款')).toBeUndefined();
  });
});

describe('an opening with no answer yet', () => {
  const lost = () => new ConnectError('x', Code.Unavailable);
  const conflict = () =>
    new ConnectError('x', Code.Aborted, undefined, [
      { desc: ErrorDetailSchema, value: create(ErrorDetailSchema, { reason: 'CONFLICT' }) },
    ]);
  const UNSURE = '不確定剛才那一次有沒有開成。確認之前不能改認領的子項目，請再試一次。';
  const OPEN = '開這一套，我當主人';
  const A = [{ specId: 'sA', quantity: 1 }];
  const B = [{ specId: 'sB', quantity: 1 }];
  type T = Awaited<ReturnType<typeof setup>>;
  type Saved = Awaited<ReturnType<T['groupBuys']['saveMyOrder']>>;
  interface Sent {
    openBundles?: { id: string; pieces: { specId: string; quantity: number }[] }[];
  }

  const dialog = () => document.querySelector('ui-dialog-frame');
  const inDialog = (name: string) =>
    [...must(dialog()).querySelectorAll('button')].find(
      (b) => (b.getAttribute('aria-label') ?? b.textContent?.trim()) === name,
    );
  const alert = () => dialog()?.querySelector('[role="alert"]')?.textContent?.trim();
  /** What the dialog shows as chosen, as the pieces a request would carry. */
  const shown = () =>
    [...must(dialog()).querySelectorAll('input')]
      .map((i, n) => ({ specId: id(LETTERS[n]), quantity: Number(i.value) }))
      .filter((p) => p.quantity > 0);
  const sent = (t: T) =>
    (t.groupBuys.saveMyOrder.mock.calls as unknown as [Sent][]).flatMap(
      ([r]) => r.openBundles ?? [],
    );
  /** Nothing went out under the first ID with other pieces than the first time. */
  const sameEveryTime = (t: T) => {
    const [first, ...rest] = sent(t);
    for (const o of rest) expect(o).toEqual(first);
  };

  /** A request that stays out until the test answers it. */
  function out<R>() {
    let resolve!: (value: R) => void;
    let reject!: (err: unknown) => void;
    const promise = new Promise<R>((a, b) => {
      resolve = a;
      reject = b;
    });
    return { promise, resolve, reject };
  }

  async function chooseA(o: Options = {}) {
    const t = await setup({ order: order(), ...o });
    await t.click('開新的一套（我當主人）');
    await t.click('增加 A 款');
    return t;
  }

  /** Sends A and leaves the request out. */
  async function sendA(o: Options = {}) {
    const t = await chooseA(o);
    const first = out<Saved>();
    t.groupBuys.saveMyOrder.mockReturnValueOnce(first.promise);
    must(inDialog(OPEN)).click();
    await t.settle();
    return { t, first };
  }

  /** The browser's Back and Forward: the dialog and the page go, a new page comes. */
  async function comeBack(t: T): Promise<T> {
    TestBed.inject(Dialog).closeAll();
    await left(t);
    t.fixture.destroy();
    return visit(t);
  }

  async function visit(t: T): Promise<T> {
    const fixture = TestBed.createComponent(ProductPageComponent);
    const settle = async () => {
      for (let i = 0; i < 2; i++) {
        fixture.detectChanges();
        await fixture.whenStable();
        await new Promise((r) => setTimeout(r));
      }
      fixture.detectChanges();
    };
    const click = async (name: string) => {
      must(t.button(name)).click();
      await settle();
    };
    await settle();
    return { ...t, fixture, settle, click, el: fixture.nativeElement as HTMLElement };
  }

  /** The server has the first bundle, with A claimed in it. */
  function store(t: T) {
    const bundleId = sent(t)[0].id;
    t.server.list = [
      ...listed(),
      create(BundleSchema, { id: bundleId, number: 2, owner: { displayName: '我', me: true } }),
    ];
    t.server.order = order({ items: [item('A', { bundle: bundleId })] });
    t.server.product = box({
      bundles: [count(1, NINE), { ...count(2, { A: 1 }), id: bundleId }],
    });
  }

  it('lets nothing be changed while it is out, and then shows and sends what went out', async () => {
    const { t, first } = await sendA();
    for (const name of ['增加 B 款', '減少 A 款']) {
      expect(inDialog(name)?.disabled).toBe(true);
      must(inDialog(name)).click();
    }
    expect([...must(dialog()).querySelectorAll('input')].every((i) => i.disabled)).toBe(true);
    await t.settle();
    expect(shown()).toEqual(A);
    t.groupBuys.listBundles.mockRejectedValue(lost());
    first.reject(lost());
    await t.settle();
    expect(alert()).toBe(UNSURE);
    expect(shown()).toEqual(A);
    expect(inDialog('再試一次')?.disabled).toBe(false);
    must(inDialog('再試一次')).click();
    await t.settle();
    expect(sent(t)).toHaveLength(2);
    expect(sent(t)[1].pieces).toEqual(A);
    sameEveryTime(t);
  });

  it('is still known after leaving the page, whatever a read says meanwhile', async () => {
    const { t, first } = await sendA();
    const u = await comeBack(t);
    // Not stored yet: this read finds no such bundle.
    await u.click('開新的一套（我當主人）');
    expect(alert()).toBe(UNSURE);
    expect(shown()).toEqual(A);
    expect(inDialog('增加 B 款')?.disabled).toBe(true);
    expect(inDialog('減少 A 款')?.disabled).toBe(true);
    u.groupBuys.saveMyOrder.mockReturnValueOnce(out<Saved>().promise);
    must(inDialog('再試一次')).click();
    await u.settle();
    expect(sent(u)).toHaveLength(2);
    sameEveryTime(u);
    first.reject(lost());
    await u.settle();
    // The second one is still out: the first one's read proves nothing.
    expect(shown()).toEqual(A);
    expect(inDialog('增加 B 款')?.disabled).toBe(true);
  });

  it('frees the choice in the new dialog once it settled and a read finds nothing', async () => {
    const { t, first } = await sendA();
    const u = await comeBack(t);
    await u.click('開新的一套（我當主人）');
    expect(inDialog('增加 B 款')?.disabled).toBe(true);
    first.reject(lost());
    await u.settle();
    expect(alert()).toBeUndefined();
    expect(shown()).toEqual(A);
    expect(inDialog('增加 B 款')?.disabled).toBe(false);
  });

  it('closes the new dialog as opened when the first answer comes late', async () => {
    const { t, first } = await sendA();
    const u = await comeBack(t);
    await u.click('開新的一套（我當主人）');
    store(u);
    first.resolve({ order: u.server.order, cancelled: false });
    await left(u);
    expect(dialog()).toBeNull();
    expect(u.toast.mock.calls).toEqual([['已開新的一套']]);
    expect(sent(u)).toHaveLength(1);
    expect(u.el.querySelectorAll('[data-bundle]')).toHaveLength(2);
  });

  it('shows the bundle on the page when the first answer comes with no dialog open', async () => {
    const { t, first } = await sendA();
    const u = await comeBack(t);
    expect(u.el.querySelectorAll('[data-bundle]')).toHaveLength(1);
    store(u);
    first.resolve({ order: u.server.order, cancelled: false });
    await u.settle();
    await u.settle();
    expect(u.el.querySelectorAll('[data-bundle]')).toHaveLength(2);
  });

  it('is not freed by a read that began before the request settled', async () => {
    const { t, first } = await sendA();
    const u = await comeBack(t);
    const early = out<Bundle[]>();
    u.groupBuys.listBundles.mockReturnValueOnce(early.promise);
    must(u.button('開新的一套（我當主人）')).click();
    await u.settle();
    // The first one settles without an answer, and its own read fails.
    u.groupBuys.listBundles.mockRejectedValueOnce(lost());
    first.reject(lost());
    await u.settle();
    early.resolve(listed());
    await u.settle();
    expect(alert()).toBe(UNSURE);
    expect(inDialog('增加 B 款')?.disabled).toBe(true);
    must(inDialog('再試一次')).click();
    await u.settle();
    expect(sent(u)).toHaveLength(2);
    sameEveryTime(u);
  });

  it('takes the bundle as the server has it when the first one was stored after all', async () => {
    const { t, first } = await sendA();
    first.reject(lost());
    await t.settle();
    // The read after it found nothing: another choice may go out.
    must(inDialog('減少 A 款')).click();
    await t.settle();
    must(inDialog('增加 B 款')).click();
    await t.settle();
    t.groupBuys.saveMyOrder.mockImplementationOnce(async () => {
      store(t);
      throw conflict();
    });
    must(inDialog(OPEN)).click();
    await left(t);
    expect(sent(t).map((o) => o.pieces)).toEqual([A, B]);
    expect(dialog()).toBeNull();
    expect(t.toast.mock.calls).toEqual([['已開新的一套']]);
    const opened = must(t.el.querySelector(`[data-bundle="${sent(t)[0].id}"]`));
    expect(t.text(opened.querySelector('[data-piece="sA"]'))).toContain('你認領了');
    expect(t.text(opened.querySelector('[data-piece="sB"]'))).not.toContain('你認領了');
    expect(t.cart.openings()).toEqual([]);
  });

  it('writes the usual sentence for a conflict when there is no such bundle', async () => {
    const t = await chooseA();
    t.groupBuys.saveMyOrder.mockRejectedValueOnce(conflict());
    must(inDialog(OPEN)).click();
    await t.settle();
    expect(alert()).toBe('剛剛有人改過，請再看一次。');
    expect(inDialog('增加 B 款')?.disabled).toBe(false);
    expect(t.groupBuys.listBundles).toHaveBeenCalledTimes(2);
  });

  it('stays locked after a conflict whose read fails', async () => {
    const t = await chooseA();
    t.groupBuys.listBundles.mockRejectedValue(lost());
    t.groupBuys.saveMyOrder.mockRejectedValueOnce(conflict());
    must(inDialog(OPEN)).click();
    await t.settle();
    expect(alert()).toBe(UNSURE);
    expect(shown()).toEqual(A);
    expect(inDialog('增加 B 款')?.disabled).toBe(true);
  });

  it('is not forgotten when something else is saved and the selection is emptied', async () => {
    const { t, first } = await sendA();
    t.groupBuys.listBundles.mockRejectedValue(lost());
    first.reject(lost());
    await t.settle();
    must(inDialog('先不要')).click();
    await left(t);
    t.cart.clear();
    await TestBed.inject(GroupBuyShop).load('g1');
    await t.settle();
    await t.click('開新的一套（我當主人）');
    expect(alert()).toBe(UNSURE);
    must(inDialog('再試一次')).click();
    await t.settle();
    expect(sent(t)).toHaveLength(2);
    sameEveryTime(t);
  });

  it('shows what was sent rather than the choice, whoever sent it', async () => {
    const t = await setup({ order: order() });
    const waiting = signal<typeof A | undefined>(undefined);
    const run = vi.fn(async () => {});
    const piece = (letter: string) => ({
      specId: id(letter),
      name: `${letter} 款`,
      price: 220n,
      max: 1,
      maxReason: '',
    });
    const data: OpenBundleData = {
      pieces: [piece('A'), piece('B')],
      bundlePrice: 440n,
      firstTime: false,
      sent: waiting,
      opened: signal(false),
      run,
    };
    TestBed.inject(UiDialog).open(OpenBundleDialog, { data });
    await t.settle();
    await t.click('增加 B 款');
    expect(shown()).toEqual(B);
    waiting.set(A);
    await t.settle();
    expect(shown()).toEqual(A);
    await t.click('再試一次');
    expect(run.mock.calls).toEqual([[A]]);
  });

  it('is not freed by a read from before it, after the first one was freed', async () => {
    const { t, first } = await sendA();
    t.groupBuys.listBundles.mockRejectedValueOnce(lost());
    first.reject(lost());
    await t.settle();
    must(inDialog('先不要')).click();
    await left(t);
    const slow = out<Bundle[]>();
    t.groupBuys.listBundles.mockReturnValueOnce(slow.promise);
    must(t.button('開新的一套（我當主人）')).click();
    await t.settle();
    // On a new page a quick read finds nothing: another choice may go out.
    const u = await comeBack(t);
    await u.click('開新的一套（我當主人）');
    await u.click('增加 B 款');
    u.groupBuys.saveMyOrder.mockRejectedValue(lost());
    u.groupBuys.listBundles.mockRejectedValueOnce(lost());
    must(inDialog(OPEN)).click();
    await u.settle();
    expect(alert()).toBe(UNSURE);
    slow.resolve(listed());
    await u.settle();
    expect(alert()).toBe(UNSURE);
    expect(shown()).toEqual(B);
    expect(inDialog('增加 C 款')?.disabled).toBe(true);
    must(inDialog('再試一次')).click();
    await u.settle();
    expect(sent(u).map((o) => o.pieces)).toEqual([A, B, B]);
    expect(new Set(sent(u).map((o) => o.id)).size).toBe(1);
  });

  describe('when the page is loaded again', () => {
    /** Sends A without an answer; then a new tab state, with only sessionStorage kept. */
    async function reload(o: Options = {}) {
      const { t } = await sendA();
      const bundleId = sent(t)[0].id;
      TestBed.inject(Dialog).closeAll();
      TestBed.resetTestingModule();
      const u = await setup({ order: order(), ...o });
      return { u, bundleId };
    }

    it('shows what was sent, locked, and sends it again as it was', async () => {
      const { u, bundleId } = await reload();
      u.groupBuys.listBundles.mockRejectedValue(lost());
      await u.click('開新的一套（我當主人）');
      expect(alert()).toBe(UNSURE);
      expect(shown()).toEqual(A);
      expect(inDialog('增加 B 款')?.disabled).toBe(true);
      must(inDialog('再試一次')).click();
      await u.settle();
      expect(sent(u)).toEqual([{ id: bundleId, productId: 'box', pieces: A }]);
    });

    it('takes the bundle as opened when the read finds it', async () => {
      const { u, bundleId } = await reload();
      u.server.list = [
        ...listed(),
        create(BundleSchema, { id: bundleId, number: 2, owner: { displayName: '我', me: true } }),
      ];
      await u.click('開新的一套（我當主人）');
      expect(dialog()).toBeNull();
      expect(u.toast.mock.calls).toEqual([['已開新的一套']]);
      expect(u.cart.isOpened(bundleId)).toBe(true);
      expect(sessionStorage).toHaveLength(0);
    });

    it('frees the choice when the read finds none', async () => {
      const { u } = await reload();
      expect(u.cart.sentOpening('box')?.pieces).toEqual(A);
      await u.click('開新的一套（我當主人）');
      expect(inDialog('增加 B 款')?.disabled).toBe(false);
      expect(u.cart.sentOpening('box')).toBeUndefined();
      expect(sessionStorage).toHaveLength(0);
    });
  });

  it('goes with no item, and not at all once the order shows its bundle', async () => {
    const { t, first } = await sendA();
    t.groupBuys.listBundles.mockRejectedValue(lost());
    first.reject(lost());
    await t.settle();
    t.groupBuys.saveMyOrder.mockRejectedValueOnce(lost());
    must(inDialog('再試一次')).click();
    await t.settle();
    const items = (t.groupBuys.saveMyOrder.mock.calls as unknown as [{ items: unknown[] }][]).map(
      ([r]) => r.items,
    );
    expect(items).toEqual([[], []]);
    store(t);
    t.cart.updateOrder(t.server.order, true);
    must(inDialog('再試一次')).click();
    await left(t);
    expect(sent(t)).toHaveLength(2);
    expect(dialog()).toBeNull();
    expect(t.cart.isOpened(sent(t)[0].id)).toBe(true);
    expect(t.toast.mock.calls).toEqual([['已開新的一套']]);
  });

  it('sent with the order is offered again as it was, not as a new choice', async () => {
    const t = await chooseA({ order: undefined });
    must(inDialog(OPEN)).click();
    await left(t);
    const waiting = t.cart.openings()[0];
    t.fixture.destroy();

    const draft = TestBed.inject(OrderDraft);
    draft.use('g1');
    draft.setDetails(
      { ...EMPTY_PICKUP, type: PickupType.SELF },
      { platform: ContactPlatform.LINE, handle: 'xiaoming', note: '' },
    );
    const confirm = TestBed.createComponent(ConfirmPageComponent);
    const settled = async () => {
      confirm.detectChanges();
      await confirm.whenStable();
      await new Promise((r) => setTimeout(r));
      confirm.detectChanges();
    };
    await settled();
    const first = out<Saved>();
    t.groupBuys.saveMyOrder.mockReturnValueOnce(first.promise);
    const send = [...confirm.nativeElement.querySelectorAll('button')].find((b) =>
      b.textContent?.includes('送出訂單'),
    );
    must(send).click();
    await settled();
    confirm.destroy();

    const u = await visit(t);
    await u.click('不開這一套');
    await u.click('開新的一套（我當主人）');
    expect(alert()).toBe(UNSURE);
    expect(shown()).toEqual(A);
    expect(inDialog('增加 B 款')?.disabled).toBe(true);
    must(inDialog('再試一次')).click();
    await left(u);
    // Without an order it goes with the ordering steps, unchanged.
    expect(sent(u)).toHaveLength(1);
    expect(u.cart.openings()).toEqual([waiting]);
  });
});

describe('a stepper without a pointer', () => {
  const NAME = '第 1 套的 A 款';
  const focused = () => document.activeElement?.getAttribute('aria-label');

  async function three(own: number, o: { limit?: number } = {}) {
    const mine = (n: number) =>
      order({ items: [...(n ? [{ ...item('A'), quantity: n }] : []), item('D')] });
    const product = (n: number) =>
      box({ quantity: 3, limit: o.limit, bundles: [count(1, { A: n, D: 1 })] });
    const t = await setup({ product: product(own), order: mine(own), list: [] });
    document.body.appendChild(t.fixture.nativeElement);
    const press = async (name: string, n: number) => {
      t.groupBuys.saveMyOrder.mockImplementationOnce(async () => {
        t.server.order = mine(n);
        t.server.product = product(n);
        return { order: t.server.order, cancelled: false };
      });
      const button = must(t.button(name));
      button.focus();
      button.click();
      // A browser takes focus from the control that saving turns off.
      t.fixture.detectChanges();
      button.blur();
      await t.settle();
      await t.settle();
    };
    return { t, press };
  }

  it('keeps focus on the button that was pressed', async () => {
    const { t, press } = await three(1);
    await press(`增加 ${NAME}`, 2);
    expect(focused()).toBe(`增加 ${NAME}`);
    await press(`減少 ${NAME}`, 1);
    expect(focused()).toBe(`減少 ${NAME}`);
    t.fixture.nativeElement.remove();
  });

  it('goes to the number, never to the opposite button, when the pressed one is off', async () => {
    const { t, press } = await three(2);
    await press(`增加 ${NAME}`, 3);
    expect(t.button(`增加 ${NAME}`)?.disabled).toBe(true);
    expect(focused()).toBe(`${NAME} 數量`);
    t.fixture.nativeElement.remove();
  });

  it('ties the per-person limit to 增加 and the number, and writes it once', async () => {
    const { t } = await three(2, { limit: 2 });
    const plus = must(t.button(`增加 ${NAME}`));
    expect(plus.disabled).toBe(true);
    const number = must(t.piece('A').querySelector('input'));
    for (const control of [plus, number]) {
      const why = control.getAttribute('aria-describedby') ?? '';
      expect(t.text(t.el.querySelector(`[id="${why}"]`))).toBe('每人限購 2');
    }
    expect(t.text(t.piece('A')).split('每人限購 2')).toHaveLength(2);
    t.fixture.nativeElement.remove();
  });

  it('still writes the limit on a piece that has no stepper for it', async () => {
    const t = await setup({
      product: box({ quantity: 3, limit: 1, bundles: [count(1, { D: 1 }), count(2, {})] }),
      order: order({ items: [item('D')] }),
      list: [],
    });
    expect(t.piece('D', 2).querySelector('ui-stepper')).toBeNull();
    expect(t.text(t.piece('D', 2))).toContain('每人限購 1');
  });

  it('says in the opening dialog what stops a piece there', async () => {
    const t = await setup({ product: box({ quantity: 3, limit: 2 }), order: order(), list: [] });
    await t.click('開新的一套（我當主人）');
    await t.click('增加 A 款');
    expect(must(t.button('增加 A 款')).getAttribute('aria-describedby')).toBeNull();
    await t.click('增加 A 款');
    const plus = must(t.button('增加 A 款'));
    expect(plus.disabled).toBe(true);
    const why = plus.getAttribute('aria-describedby') ?? '';
    expect(document.getElementById(why)?.textContent).toBe('每人限購 2');
  });

  it('comes back to the piece after dropping the last claim through the dialog', async () => {
    const t = await setup({ order: order({ items: [item('D')] }) });
    document.body.appendChild(t.fixture.nativeElement);
    must(t.button('取消認領第 1 套的 D 款')).focus();
    await t.click('取消認領第 1 套的 D 款');
    t.groupBuys.saveMyOrder.mockImplementationOnce(async () => {
      t.server.order = undefined;
      t.server.product = box({ bundles: [count(1, { ...NINE, D: 0 })] });
      return { order: undefined, cancelled: true };
    });
    must(
      [...document.querySelectorAll<HTMLButtonElement>('ui-dialog-frame button')].find(
        (b) => b.textContent?.trim() === '取消訂單',
      ),
    ).click();
    await left(t);
    await t.settle();
    expect(focused()).toBe('認領第 1 套的 D 款');
    t.fixture.nativeElement.remove();
  });
});
