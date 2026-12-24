import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, Router, convertToParamMap, provideRouter } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { Code, ConnectError } from '@connectrpc/connect';
import { of } from 'rxjs';
import { afterEach, describe, expect, it, vi } from 'vitest';

import {
  ContactPlatform,
  ErrorDetailSchema,
  LifecycleStatus,
} from '../../core/api/gen/buygo/v1/common_pb';
import {
  BundleOpening,
  GroupBuySchema,
  OrderItemStatus,
  OrderSchema,
  PaymentTiming,
  PickupType,
  PricingMode,
  ProductSchema,
  type GroupBuy,
} from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { AuthService } from '../../core/auth/auth.service';
import { GroupBuyCart } from '../../core/groupbuy/cart';
import { GroupBuyService } from '../../core/groupbuy/groupbuy.service';
import { EMPTY_PICKUP, OrderDraft } from '../../core/groupbuy/order-draft';
import { CheckoutPageComponent } from './checkout-page.component';
import { ConfirmPageComponent } from './confirm-page.component';
import { NoticePageComponent } from './notice-page.component';
import { ShopPageComponent } from './shop-page.component';

const DAY = 24 * 60 * 60 * 1000;

function must<T>(value: T | null | undefined): T {
  if (value == null) throw new Error('missing');
  return value;
}

function groupBuy(status = LifecycleStatus.OPEN): GroupBuy {
  return create(GroupBuySchema, {
    id: 'g1',
    status,
    effectiveStatus: status,
    creator: { id: 'u0', displayName: '小安' },
    settings: {
      title: '冬季代購',
      sourceCurrency: 'JPY',
      exchangeRate: '0.215',
      deadline: timestampFromDate(new Date(Date.now() + 15 * DAY)),
      noticeText: '先付款才會下單。',
      paymentTiming: PaymentTiming.AT_ORDER,
      pickupOptions: [
        { type: PickupType.SELF, fee: 0n, note: '面交（限雙北）' },
        { type: PickupType.STORE, fee: 60n, note: '7-11 或全家' },
      ],
    },
  });
}

const PRODUCTS = [
  create(ProductSchema, {
    id: 'snack',
    name: '白色戀人',
    priceFinal: 320n,
    specs: [{ id: 's1', isDefault: true, remaining: 10, priceFinal: 320n }],
  }),
];

/** One listed snack and two of a product the member proposed. */
function withProposedLine() {
  return create(OrderSchema, {
    id: 'o1',
    groupBuyId: 'g1',
    goodsAmount: 680n,
    items: [
      {
        id: 'i1',
        specId: 's1',
        quantity: 1,
        status: OrderItemStatus.UNORDERED,
        unitPrice: 320n,
      },
      {
        id: 'i2',
        specId: 'px-s',
        productName: '限定玩偶',
        specName: '紅',
        quantity: 2,
        status: OrderItemStatus.UNORDERED,
        unitPrice: 180n,
        memberProposed: true,
      },
    ],
  });
}

async function setup<T>(component: new () => T, gb = groupBuy(), products = PRODUCTS) {
  const groupBuys = {
    getGroupBuy: vi.fn().mockResolvedValue({ groupBuy: gb, products }),
    getMyGroupBuyOrder: vi.fn().mockResolvedValue(undefined),
    getMyOrders: vi.fn().mockResolvedValue({ orders: [] }),
    saveMyOrder: vi.fn().mockResolvedValue({ cancelled: false }),
    cancelOrder: vi.fn().mockResolvedValue(undefined),
  };
  const auth = {
    whenReady: () => Promise.resolve(),
    isAuthenticated: () => true,
    user: () => ({ id: 'u1' }),
  };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: GroupBuyService, useValue: groupBuys },
      { provide: AuthService, useValue: auth },
      { provide: ActivatedRoute, useValue: { paramMap: of(convertToParamMap({ id: 'g1' })) } },
    ],
  });
  const router = TestBed.inject(Router);
  const navigate = vi.spyOn(router, 'navigate').mockResolvedValue(true);
  const draft = TestBed.inject(OrderDraft);
  const cart = TestBed.inject(GroupBuyCart);
  return { groupBuys, navigate, draft, cart, component };
}

async function render<T>(t: Awaited<ReturnType<typeof setup<T>>>) {
  const fixture = TestBed.createComponent(t.component);
  const settle = async () => {
    fixture.detectChanges();
    await fixture.whenStable();
    await new Promise((r) => setTimeout(r));
    fixture.detectChanges();
  };
  await settle();
  const el = fixture.nativeElement as HTMLElement;
  const button = (text: string) =>
    [...el.querySelectorAll<HTMLButtonElement>('button')].find((b) =>
      b.textContent?.includes(text),
    );
  return { fixture, el, settle, button };
}

/** A member who agreed to the notice, chose 2 snacks and filled in a store pickup. */
function filled(t: Awaited<ReturnType<typeof setup<unknown>>>) {
  t.draft.use('g1');
  t.draft.setNoticeAgreed(true);
  t.draft.setDetails(
    {
      ...EMPTY_PICKUP,
      type: PickupType.STORE,
      storeBrand: '7-ELEVEN',
      storeName: '松江門市',
      recipientName: '王小明',
      recipientPhone: '0912',
    },
    { platform: ContactPlatform.LINE, handle: 'ming', note: '' },
  );
}

afterEach(() => {
  sessionStorage.clear();
});

describe('NoticePageComponent', () => {
  it('keeps 同意並繼續 off until the notice is agreed', async () => {
    const t = await setup(NoticePageComponent);
    const r = await render(t);
    expect(r.el.textContent).toContain('先付款才會下單。');
    const go = must(r.button('同意並繼續'));
    expect(go.disabled).toBe(true);
    go.click();
    expect(t.navigate).not.toHaveBeenCalled();

    const box = must(r.el.querySelector<HTMLInputElement>('input[type="checkbox"]'));
    box.checked = true;
    box.dispatchEvent(new Event('change'));
    await r.settle();
    expect(go.disabled).toBe(false);
    go.click();
    expect(t.navigate).toHaveBeenCalledWith(['/g', 'g1', 'checkout']);
    expect(t.draft.noticeAgreed()).toBe(true);
  });
});

describe('CheckoutPageComponent', () => {
  it('lists a proposed product beside the choice', async () => {
    const t = await setup(CheckoutPageComponent);
    t.groupBuys.getMyGroupBuyOrder.mockResolvedValue(withProposedLine());
    filled(t);
    const r = await render(t);
    const side = must(r.el.querySelector('ui-summary'));
    expect(side.textContent).toContain('你選了 3 件');
    expect(side.textContent).toContain('限定玩偶・紅 ×2');
    expect(side.textContent).toContain('含你提出的商品');
  });

  it('sends a member who has not agreed back to the notice', async () => {
    const t = await setup(CheckoutPageComponent);
    await render(t);
    expect(t.navigate).toHaveBeenCalledWith(['/g', 'g1', 'notice'], { replaceUrl: true });
  });

  it('shows each option with its note and fee', async () => {
    const t = await setup(CheckoutPageComponent);
    t.draft.use('g1');
    t.draft.setNoticeAgreed(true);
    const r = await render(t);
    const options = [...r.el.querySelectorAll('[role="radiogroup"] input[type="radio"]')].map(
      (radio) => radio.closest('label')?.textContent,
    );
    expect(r.el.querySelector('[role="radiogroup"]')?.getAttribute('aria-label')).toBe('取貨方式');
    expect(options[0]).toContain('自取');
    expect(options[0]).toContain('面交（限雙北）');
    expect(options[0]).toContain('免運');
    expect(options[1]).toContain('7-11 或全家');
    expect(options[1]).toContain('+NT$60');
  });

  it('blocks empty required fields, shows the errors under them and focuses the first', async () => {
    const t = await setup(CheckoutPageComponent);
    t.draft.use('g1');
    t.draft.setNoticeAgreed(true);
    const r = await render(t);
    const store = [...r.el.querySelectorAll<HTMLInputElement>('input[type="radio"]')][1];
    store.click();
    await r.settle();
    must(r.button('下一步：確認送出')).click();
    await r.settle();
    await new Promise((res) => setTimeout(res));

    expect(t.navigate).not.toHaveBeenCalledWith(['/g', 'g1', 'confirm']);
    expect(r.el.textContent).toContain('請填寫超商');
    expect(r.el.textContent).toContain('請填寫門市名稱');
    expect(r.el.textContent).toContain('請選擇聯絡方式');
    expect(document.activeElement?.getAttribute('data-field')).toBe('storeBrand');
  });

  it('does not look free of shipping before a pickup is chosen', async () => {
    const t = await setup(CheckoutPageComponent);
    t.draft.use('g1');
    t.draft.setNoticeAgreed(true);
    const r = await render(t);
    t.cart.set('s1', 2);
    await r.settle();
    const sum = () => must(r.el.querySelector('.sum')).textContent?.replace(/\s+/g, ' ').trim();
    const side = () =>
      [...r.el.querySelectorAll('ui-summary ui-summary-line')].map((l) =>
        [l.querySelector('.label')?.textContent, l.querySelector('.value')?.textContent].join(' '),
      );
    expect(sum()).toBe('2 件，運費選取貨方式後計算商品小計NT$640');
    expect(r.el.querySelector('ui-summary h2')?.textContent).toBe('你選了 2 件');
    expect(side().slice(-2)).toEqual(['運費 選取貨方式後計算', '商品小計（估計） NT$640']);
    [...r.el.querySelectorAll<HTMLInputElement>('input[type="radio"]')][1].click();
    await r.settle();
    expect(sum()).toBe('2 件，店到店運費 60，估計NT$700');
    expect(side().slice(-2)).toEqual(['運費（店到店） 60', '應付金額（估計） NT$700']);
  });

  it('goes on to confirm once the fields are filled', async () => {
    const t = await setup(CheckoutPageComponent);
    filled(t);
    const r = await render(t);
    must(r.button('下一步：確認送出')).click();
    expect(t.navigate).toHaveBeenCalledWith(['/g', 'g1', 'confirm']);
  });
});

describe('ConfirmPageComponent', () => {
  async function ready(gb = groupBuy()) {
    const t = await setup(ConfirmPageComponent, gb);
    filled(t);
    const r = await render(t);
    t.cart.set('s1', 2);
    await r.settle();
    return { ...t, ...r };
  }

  it('shows the choices and the estimate', async () => {
    const t = await ready();
    expect(t.el.textContent).toContain('店到店 · 7-ELEVEN 松江門市');
    expect(t.el.textContent).toContain('7-11 或全家');
    expect(t.el.textContent).toContain('金額（估計）');
    expect(t.el.textContent).toContain('NT$700');
  });

  it('sends SaveMyOrder and goes to the order page', async () => {
    const t = await ready();
    must(t.button('送出訂單')).click();
    await t.settle();
    expect(t.groupBuys.saveMyOrder).toHaveBeenCalledWith({
      groupBuyId: 'g1',
      items: [{ specId: 's1', quantity: 2 }],
      contact: { platform: ContactPlatform.LINE, handle: 'ming', note: '' },
      pickup: {
        type: PickupType.STORE,
        storeBrand: '7-ELEVEN',
        storeName: '松江門市',
        recipientName: '王小明',
        recipientPhone: '0912',
      },
      noticeAgreed: true,
    });
    expect(t.navigate).toHaveBeenCalledWith(['/g', 'g1', 'order']);
    expect(t.draft.filled()).toBe(false);
  });

  it('stays with the reason and 回去調整 when a quantity is short', async () => {
    const t = await ready();
    t.groupBuys.saveMyOrder.mockRejectedValue(
      new ConnectError('數量不足', Code.ResourceExhausted, undefined, [
        {
          desc: ErrorDetailSchema,
          value: create(ErrorDetailSchema, {
            reason: 'QUANTITY_EXCEEDED',
            specId: 's1',
            remaining: 1,
          }),
        },
      ]),
    );
    must(t.button('送出訂單')).click();
    await t.settle();
    const failure = t.el.querySelector('.failure[role="alert"]');
    expect(failure?.textContent).toContain('「白色戀人」數量不足，還剩 1 個');
    expect(failure?.querySelector('a')?.textContent).toContain('回去調整');
    expect(t.navigate).not.toHaveBeenCalledWith(['/g', 'g1', 'order']);
    expect(t.draft.filled()).toBe(true);
  });

  describe('an order with a proposed product', () => {
    async function proposing() {
      const t = await setup(ConfirmPageComponent);
      t.groupBuys.getMyGroupBuyOrder.mockResolvedValue(withProposedLine());
      filled(t);
      const r = await render(t);
      return { ...t, ...r };
    }

    it('lists it, adds it to the subtotal and never sends it', async () => {
      const t = await proposing();
      t.cart.set('s1', 2);
      await t.settle();
      expect(t.el.textContent).toContain('訂購內容 · 4 件');
      expect(t.el.textContent).toContain('限定玩偶・紅 ×2');
      expect(t.el.textContent).toContain('含你提出的商品');
      // 2 × 320 and 2 × 180, the store's 60 on top.
      expect(t.el.textContent).toContain('1,000');
      expect(t.el.textContent).toContain('NT$1,060');
      must(t.button('送出訂單')).click();
      await t.settle();
      expect(t.groupBuys.saveMyOrder).toHaveBeenCalledWith(
        expect.objectContaining({ items: [{ specId: 's1', quantity: 2 }] }),
      );
    });

    it('is not cancelled by taking every listed product off', async () => {
      const t = await proposing();
      t.cart.set('s1', 0);
      await t.settle();
      expect(t.button('取消訂單')).toBeUndefined();
      expect(t.el.textContent).toContain('金額（估計）');
      must(t.button('送出訂單')).click();
      await t.settle();
      expect(t.groupBuys.cancelOrder).not.toHaveBeenCalled();
      expect(t.groupBuys.saveMyOrder).toHaveBeenCalledWith(
        expect.objectContaining({ items: [{ specId: 's1', quantity: 0 }] }),
      );
    });
  });

  describe('changing an order', () => {
    async function changing(statuses: OrderItemStatus[]) {
      const t = await setup(ConfirmPageComponent);
      const items = statuses.map((status, i) => ({
        id: `i${i}`,
        specId: 's1',
        quantity: 1,
        status,
      }));
      t.groupBuys.getMyGroupBuyOrder.mockResolvedValue(
        create(OrderSchema, { id: 'o1', groupBuyId: 'g1', items }),
      );
      filled(t);
      const r = await render(t);
      return { ...t, ...r };
    }

    it('names no amount to pay: part of it may be paid', async () => {
      const t = await changing([OrderItemStatus.UNORDERED]);
      expect(t.el.textContent).toContain('送出後，訂單頁會顯示還要付多少。');
      expect(t.el.textContent).not.toContain('送出後請付款');
      expect(t.button('送出訂單')).toBeDefined();
    });

    it('turns into 取消訂單, asked first, when every quantity is zero', async () => {
      const t = await changing([OrderItemStatus.UNORDERED]);
      t.cart.set('s1', 0);
      await t.settle();
      expect(t.button('送出訂單')).toBeUndefined();
      expect(t.el.textContent).not.toContain('金額（估計）');
      must(t.button('取消訂單')).click();
      await t.settle();
      expect(document.body.textContent).toContain('取消這張訂單？');
      expect(t.groupBuys.cancelOrder).not.toHaveBeenCalled();
      const confirm = [
        ...document.querySelectorAll<HTMLButtonElement>('[role="dialog"] button'),
      ].find((b) => b.textContent?.trim() === '取消訂單');
      must(confirm).click();
      await t.settle();
      expect(t.groupBuys.cancelOrder).toHaveBeenCalledWith('o1');
      expect(t.groupBuys.saveMyOrder).not.toHaveBeenCalled();
      expect(t.navigate).toHaveBeenCalledWith(['/g', 'g1']);
    });

    it('still saves when a failed item stays on the order', async () => {
      const t = await changing([OrderItemStatus.UNORDERED, OrderItemStatus.FAILED]);
      t.cart.set('s1', 0);
      await t.settle();
      expect(t.button('取消訂單')).toBeUndefined();
      expect(t.button('送出訂單')).toBeDefined();
    });
  });

  it('cannot send once the group buy is closed', async () => {
    const t = await ready(groupBuy(LifecycleStatus.CLOSED));
    expect(t.button('送出訂單')?.disabled).toBe(true);
  });
});

/** A box whose pieces are claimed in opened bundles. */
const BOX = create(ProductSchema, {
  id: 'box',
  name: '公仔',
  bundle: { priceTotal: 2640n },
  specs: [{ id: 'a', name: 'A 款', priceFinal: 220n, bundleQuantity: 1 }],
});

function claim(bundle: number) {
  return {
    id: `c${bundle}`,
    specId: 'a',
    bundleId: `b${bundle}`,
    bundleNumber: bundle,
    productName: '公仔',
    specName: 'A 款',
    quantity: 1,
    status: OrderItemStatus.UNORDERED,
    unitPrice: 220n,
  };
}

/** One snack and a claim in each of two bundles, stored with a pickup. */
function withClaims(snacks = 1) {
  return create(OrderSchema, {
    id: 'o1',
    groupBuyId: 'g1',
    goodsAmount: BigInt(snacks) * 320n + 440n,
    noticeAgreedAt: timestampFromDate(new Date()),
    items: [
      ...(snacks ? [{ id: 'i1', specId: 's1', quantity: snacks, unitPrice: 320n, status: 1 }] : []),
      claim(1),
      claim(2),
    ],
  });
}

describe('an order with bundle claims', () => {
  async function confirm(order = withClaims()) {
    const t = await setup(ConfirmPageComponent, groupBuy(), [...PRODUCTS, BOX]);
    t.groupBuys.getMyGroupBuyOrder.mockResolvedValue(order);
    filled(t);
    const r = await render(t);
    return { t, r };
  }

  it('saves the ordinary items only, so the claims stay as they are', async () => {
    const { t, r } = await confirm();
    t.cart.set('s1', 2);
    await r.settle();
    must(r.button('送出訂單')).click();
    await r.settle();
    expect(t.groupBuys.saveMyOrder).toHaveBeenCalledTimes(1);
    expect(t.groupBuys.saveMyOrder.mock.calls[0][0].items).toEqual([{ specId: 's1', quantity: 2 }]);
    expect(t.groupBuys.saveMyOrder.mock.calls[0][0].openBundles).toBeUndefined();
  });

  it('lists each claim read-only and adds it to the total', async () => {
    const { t, r } = await confirm();
    t.cart.set('s1', 2);
    await r.settle();
    const text = r.el.textContent ?? '';
    expect(text).toContain('公仔・A 款・第 1 套 ×1');
    expect(text).toContain('公仔・A 款・第 2 套 ×1');
    expect(text).toContain('訂購內容 · 4 件');
    // 2 snacks, 2 claims and the store fee of 60.
    expect(text).toContain('NT$1,140');
  });

  it('does not offer to cancel once only claims are left', async () => {
    const { t, r } = await confirm();
    t.cart.set('s1', 0);
    await r.settle();
    expect(r.button('取消訂單')).toBeUndefined();
    expect(r.button('送出訂單')).toBeDefined();
  });

  it("keeps the emptied order of a bundle's owner (BD-22)", async () => {
    const order = create(OrderSchema, {
      id: 'o1',
      groupBuyId: 'g1',
      noticeAgreedAt: timestampFromDate(new Date()),
      items: [{ id: 'i1', specId: 's1', quantity: 1, unitPrice: 320n, status: 1 }],
      bundles: [{ bundleId: 'b1', number: 1 }],
    });
    const { t, r } = await confirm(order);
    t.cart.set('s1', 0);
    await r.settle();
    expect(r.button('取消訂單')).toBeUndefined();
    expect(r.button('送出訂單')).toBeDefined();
  });

  it('checkout lists the claims beside the choice', async () => {
    const t = await setup(CheckoutPageComponent, groupBuy(), [...PRODUCTS, BOX]);
    t.groupBuys.getMyGroupBuyOrder.mockResolvedValue(withClaims());
    filled(t);
    const r = await render(t);
    const side = must(r.el.querySelector('ui-summary'));
    expect(side.textContent).toContain('公仔・A 款・第 1 套 ×1');
    expect(side.textContent).toContain('你選了 3 件');
  });

  it('group buy page lists the claims in the summary', async () => {
    const t = await setup(ShopPageComponent, groupBuy(), [...PRODUCTS, BOX]);
    t.groupBuys.getMyGroupBuyOrder.mockResolvedValue(withClaims());
    const r = await render(t);
    const side = must(r.el.querySelector('app-cart-summary ui-summary'));
    expect(side.textContent).toContain('公仔・A 款・第 1 套 ×1');
    expect(side.textContent).toContain('NT$760');
  });
});

describe('the steps before the group buy is read', () => {
  it.each([CheckoutPageComponent, ConfirmPageComponent])(
    'shows none until it is known whether there is a notice',
    async (page: new () => unknown) => {
      const t = await setup(page);
      filled(t);
      t.groupBuys.getGroupBuy.mockRejectedValueOnce(new ConnectError('x', Code.Internal));
      const r = await render(t);
      expect(r.el.querySelector('ui-steps')).toBeNull();
      expect(r.el.querySelector('a.back')).not.toBeNull();
      expect(r.el.textContent).not.toContain('NT$0');
      must(r.button('再試一次')).click();
      await r.settle();
      expect([...r.el.querySelectorAll('ui-steps li')].map((li) => li.textContent?.trim())).toEqual(
        ['1 選商品', '2 注意事項', '3 取貨與聯絡', '4 確認送出'],
      );
    },
  );
});

/**
 * The design's example 1 as the server saved it: two proposed products at
 * NT$2,720 with a 3% proxy fee of 82 each, 60 to ship, 5,664 to pay.
 */
function withProxyFee() {
  const line = (id: string) => ({
    id,
    specId: id,
    productName: `限定玩偶 ${id}`,
    quantity: 1,
    status: OrderItemStatus.UNORDERED,
    unitPrice: 2720n,
    unitProxyFee: 82n,
    memberProposed: true,
  });
  return create(OrderSchema, {
    id: 'o1',
    groupBuyId: 'g1',
    goodsAmount: 5440n,
    proxyFee: 164n,
    shippingFee: 60n,
    items: [line('px1'), line('px2')],
  });
}

describe('the amounts of an order with a proxy fee', () => {
  async function saved<T>(component: new () => T) {
    const t = await setup(component);
    t.groupBuys.getMyGroupBuyOrder.mockResolvedValue(withProxyFee());
    filled(t);
    const r = await render(t);
    const change = async () => {
      t.cart.set('s1', 1);
      await r.settle();
    };
    return { ...t, ...r, change };
  }
  /** Each summary line as [label, value] of the first summary on the page. */
  const rows = (el: HTMLElement) =>
    [...must(el.querySelector('ui-summary')).querySelectorAll('ui-summary-line')].map((r) =>
      [...r.children].map((c) => c.textContent?.trim()),
    );

  it('confirm: shows the fee and pays 5,664 while nothing changed', async () => {
    const t = await saved(ConfirmPageComponent);
    expect(rows(t.el)).toEqual([
      ['商品小計', '5,440'],
      ['代購費', '164'],
      [expect.stringContaining('運費'), '60'],
      ['應付金額', 'NT$5,664'],
    ]);
    expect(t.el.textContent).not.toContain('代購費另計');
  });

  it('confirm: says the fee is left out once the cart changed', async () => {
    const t = await saved(ConfirmPageComponent);
    await t.change();
    // 5,440 + 320 listed + 60.
    expect(rows(t.el)).toContainEqual(['應付金額（未含代購費）', 'NT$5,820']);
    expect(rows(t.el).map((r) => r[0])).not.toContain('代購費');
    expect(t.el.textContent).toContain('代購費另計，存好後在訂單看');
  });

  it('checkout: writes the fee before the shipping, as the order page does', async () => {
    const t = await saved(CheckoutPageComponent);
    const labels = rows(t.el).map((r) => r[0]);
    expect(labels.indexOf('代購費')).toBeLessThan(
      labels.findIndex((label) => label?.startsWith('運費')),
    );
  });

  it('checkout: shows the fee and pays 5,664 while nothing changed', async () => {
    const t = await saved(CheckoutPageComponent);
    expect(rows(t.el)).toContainEqual(['代購費', '164']);
    expect(rows(t.el).at(-1)).toEqual(['應付金額（估計）', 'NT$5,664']);
    const foot = must(t.el.querySelector('.foot .sum'));
    expect(foot.textContent).toContain('含代購費');
    expect(foot.querySelector('.big')?.textContent).toBe('NT$5,664');
  });

  it('checkout: says the fee is left out once the cart changed', async () => {
    const t = await saved(CheckoutPageComponent);
    await t.change();
    expect(rows(t.el).at(-1)).toEqual(['應付金額（估計，未含代購費）', 'NT$5,820']);
    expect(t.el.textContent).toContain('代購費另計，存好後在訂單看');
    expect(t.el.querySelector('.foot .sum')?.textContent).toContain('代購費另計');
  });

  it('group buy page: 5,440 of goods beside 164 of fee, 5,604 on the bar', async () => {
    const t = await saved(ShopPageComponent);
    expect(rows(t.el).slice(-2)).toEqual([
      ['商品小計（估計）', 'NT$5,440'],
      ['代購費', '164'],
    ]);
    const bar = must(t.el.querySelector('app-cart-summary .bar'));
    expect(bar.querySelector('.hint')?.textContent).toBe('2 件 · 估計，含代購費，未含運費');
    expect(bar.querySelector('.big')?.textContent).toBe('NT$5,604');
    await t.change();
    expect(rows(t.el).map((r) => r[0])).not.toContain('代購費');
    expect(t.el.textContent).toContain('代購費另計，存好後在訂單看');
    expect(bar.querySelector('.hint')?.textContent).toBe('3 件 · 估計，未含運費與代購費');
    expect(bar.querySelector('.big')?.textContent).toBe('NT$5,760');
  });

  it('checkout without a pickup: the fee has its row and is not in the goods subtotal', async () => {
    const t = await setup(CheckoutPageComponent);
    t.groupBuys.getMyGroupBuyOrder.mockResolvedValue(withProxyFee());
    t.draft.use('g1');
    t.draft.setNoticeAgreed(true);
    const r = await render(t);
    expect(rows(r.el).slice(-2)).toEqual([
      ['商品小計（估計）', 'NT$5,440'],
      ['代購費', '164'],
    ]);
    expect(r.el.querySelector('.foot .sum .big')?.textContent).toBe('NT$5,440');
  });
});

/** The box with its two opened bundles, as GetGroupBuy has them. */
function opened(claimedInTwo = 0) {
  return create(ProductSchema, {
    id: BOX.id,
    name: BOX.name,
    specs: [{ id: 'a', name: 'A 款', priceFinal: 220n, bundleQuantity: 1 }],
    bundle: {
      opening: BundleOpening.MEMBERS,
      maxBundles: 4,
      priceTotal: 2640n,
      bundles: [
        { id: 'b1', number: 1, pieces: [{ specId: 'a', claimed: 0 }] },
        { id: 'b2', number: 2, pieces: [{ specId: 'a', claimed: claimedInTwo }] },
      ],
    },
  });
}

describe('claims sent with the ordering steps', () => {
  const opening = { id: 'new', productId: 'box', pieces: [{ specId: 'a', quantity: 1 }] };

  async function waiting() {
    const t = await setup(ConfirmPageComponent, groupBuy(), [...PRODUCTS, opened()]);
    filled(t);
    const r = await render(t);
    t.cart.set('s1', 1);
    t.cart.setClaim('a', 'b2', 1);
    t.cart.addOpening(opening);
    await r.settle();
    return { t, r };
  }

  it('sends the items, the claim by its bundle and the new bundle in one save', async () => {
    const { t, r } = await waiting();
    const text = r.el.textContent ?? '';
    expect(text).toContain('公仔・A 款・第 2 套 ×1');
    expect(text).toContain('公仔・A 款・新的一套 ×1');
    expect(text).toContain('套組的認領到商品頁改');
    must(r.button('送出訂單')).click();
    await r.settle();
    const sent = t.groupBuys.saveMyOrder.mock.calls[0][0];
    expect(sent.items).toEqual([
      { specId: 's1', quantity: 1 },
      { specId: 'a', bundleId: 'b2', quantity: 1 },
    ]);
    expect(sent.openBundles).toEqual([opening]);
  });

  it('says who took the piece, reads again, drops the claim and links to the product', async () => {
    const { t, r } = await waiting();
    t.groupBuys.getGroupBuy.mockResolvedValue({
      groupBuy: groupBuy(),
      products: [...PRODUCTS, opened(1)],
    });
    t.groupBuys.saveMyOrder.mockRejectedValueOnce(
      new ConnectError('x', Code.FailedPrecondition, undefined, [
        {
          desc: ErrorDetailSchema,
          value: create(ErrorDetailSchema, {
            reason: 'QUANTITY_EXCEEDED',
            specId: 'a',
            bundleId: 'b2',
          }),
        },
      ]),
    );
    must(r.button('送出訂單')).click();
    await r.settle();
    expect(must(r.el.querySelector('[role="alert"]')).textContent).toContain('A 款剛剛被認領了。');
    expect(t.cart.pendingClaims()).toEqual([]);
    expect(t.cart.openings()).toEqual([opening]);
    const back = [...r.el.querySelectorAll('a')].find((a) => a.textContent?.includes('回去調整'));
    expect(back?.getAttribute('href')).toBe('/g/g1/p/box');
  });

  const conflict = () =>
    new ConnectError('x', Code.Aborted, undefined, [
      { desc: ErrorDetailSchema, value: create(ErrorDetailSchema, { reason: 'CONFLICT' }) },
    ]);
  const sentOpenings = (t: Awaited<ReturnType<typeof waiting>>['t']) =>
    t.groupBuys.saveMyOrder.mock.calls.map(([r]) => r.openBundles);

  it('shows the bundle as opened after a conflict when an earlier try had stored it', async () => {
    const { t, r } = await waiting();
    // The server holds two of A in it, not the one that waits here.
    const product = opened();
    must(product.bundle).bundles.push(
      create(ProductSchema, {
        bundle: { bundles: [{ id: 'new', number: 3, pieces: [{ specId: 'a', claimed: 2 }] }] },
      }).bundle!.bundles[0],
    );
    t.groupBuys.getGroupBuy.mockResolvedValue({
      groupBuy: groupBuy(),
      products: [...PRODUCTS, product],
    });
    t.groupBuys.getMyGroupBuyOrder.mockResolvedValue(
      create(OrderSchema, {
        id: 'o1',
        groupBuyId: 'g1',
        noticeAgreedAt: timestampFromDate(new Date()),
        items: [
          {
            id: 'i1',
            specId: 'a',
            bundleId: 'new',
            bundleNumber: 3,
            productName: '公仔',
            specName: 'A 款',
            quantity: 2,
            unitPrice: 220n,
            status: OrderItemStatus.UNORDERED,
          },
        ],
        bundles: [{ bundleId: 'new', productId: 'box', number: 3 }],
      }),
    );
    t.groupBuys.saveMyOrder.mockRejectedValueOnce(conflict());
    must(r.button('送出訂單')).click();
    await r.settle();
    expect(r.el.querySelector('[role="alert"]')).toBeNull();
    const text = r.el.textContent ?? '';
    expect(text).toContain('「公仔」新的一套已經開好了');
    expect(text).toContain('公仔・A 款・第 3 套 ×2');
    expect(text).not.toContain('新的一套 ×1');
    expect(t.cart.openings()).toEqual([]);
    // Nothing goes again by itself; the rest goes without the opening.
    expect(t.groupBuys.saveMyOrder).toHaveBeenCalledTimes(1);
    must(r.button('送出訂單')).click();
    await r.settle();
    expect(sentOpenings(t)).toEqual([[opening], undefined]);
  });

  it('keeps the opening and writes the usual sentence for another conflict', async () => {
    const { t, r } = await waiting();
    t.groupBuys.saveMyOrder.mockRejectedValueOnce(conflict());
    must(r.button('送出訂單')).click();
    await r.settle();
    expect(must(r.el.querySelector('[role="alert"]')).textContent).toContain(
      '剛剛有人改過，請再看一次。',
    );
    expect(t.cart.openings()).toEqual([opening]);
  });

  it('sends claims in a bundle the order shows already as items, not as an opening', async () => {
    const t = await setup(ConfirmPageComponent, groupBuy(), [...PRODUCTS, opened()]);
    // The order was read after the bundle was stored, the products before.
    t.groupBuys.getMyGroupBuyOrder.mockResolvedValue(
      create(OrderSchema, {
        id: 'o1',
        groupBuyId: 'g1',
        items: [
          {
            id: 'i1',
            specId: 'a',
            bundleId: 'new',
            quantity: 1,
            status: OrderItemStatus.UNORDERED,
          },
        ],
      }),
    );
    filled(t);
    const r = await render(t);
    t.cart.addOpening(opening);
    t.cart.sendOpening(opening);
    t.cart.openingSettled('new', false);
    t.cart.setClaim('a', 'new', 2);
    await r.settle();
    must(r.button('送出訂單')).click();
    await r.settle();
    const [sent] = t.groupBuys.saveMyOrder.mock.calls[0];
    expect(sent.openBundles).toBeUndefined();
    expect(sent.items).toEqual([{ specId: 'a', bundleId: 'new', quantity: 2 }]);
    expect(t.cart.isOpened('new')).toBe(true);
    expect(t.cart.sentOpening('box')).toBeUndefined();
  });

  it('names a bundle it opens in no item, beside a claim in another one', async () => {
    const { t, r } = await waiting();
    // No screen offers a claim in a bundle that is not there yet.
    t.cart.setClaim('a', 'new', 2);
    must(r.button('送出訂單')).click();
    await r.settle();
    const [sent] = t.groupBuys.saveMyOrder.mock.calls[0];
    expect(sent.openBundles).toEqual([opening]);
    expect(sent.items).toEqual([
      { specId: 's1', quantity: 1 },
      { specId: 'a', bundleId: 'b2', quantity: 1 },
    ]);
  });

  it('sends the same opening again after a lost answer', async () => {
    const { t, r } = await waiting();
    t.groupBuys.saveMyOrder.mockRejectedValueOnce(new ConnectError('x', Code.Unavailable));
    must(r.button('送出訂單')).click();
    await r.settle();
    must(r.button('送出訂單')).click();
    await r.settle();
    expect(sentOpenings(t)).toEqual([[opening], [opening]]);
  });
});

describe('a claim under whole-order pricing', () => {
  it.each([
    [ShopPageComponent, 'app-cart-summary ui-summary'],
    [CheckoutPageComponent, 'ui-summary'],
    [ConfirmPageComponent, 'ui-columns'],
  ])(
    'writes 整單結算 for the row and shows only the server’s total',
    async (page: new () => unknown, where) => {
      const gb = groupBuy();
      must(gb.settings).pricingMode = PricingMode.WHOLE_ORDER;
      const t = await setup(page, gb, [opened()]);
      t.groupBuys.getMyGroupBuyOrder.mockResolvedValue(
        create(OrderSchema, {
          id: 'o1',
          groupBuyId: 'g1',
          goodsAmount: 1234n,
          noticeAgreedAt: timestampFromDate(new Date()),
          items: [{ ...claim(1), unitPrice: undefined }],
        }),
      );
      filled(t);
      const r = await render(t);
      const side = must(r.el.querySelector(where));
      const row = [...side.querySelectorAll('ui-summary-line')].find((l) =>
        l.textContent?.includes('第 1 套'),
      );
      expect(must(row).textContent).toContain('整單結算');
      expect(r.el.textContent).not.toContain('220');
      expect(r.el.textContent).not.toContain('照下單時的單價');
      if (where.startsWith('app-')) expect(side.textContent).toContain('1,234');
    },
  );
});

describe('a full product among two openings', () => {
  const second = (live: number) =>
    create(ProductSchema, {
      id: 'box2',
      name: '盲盒',
      specs: [{ id: 'z', name: 'Z 款', priceFinal: 100n, bundleQuantity: 1 }],
      bundle: {
        opening: BundleOpening.MEMBERS,
        maxBundles: 1,
        bundles: live ? [{ id: 'other', number: 1 }] : [],
      },
    });

  it('is the one named and linked', async () => {
    const t = await setup(ConfirmPageComponent, groupBuy(), [opened(), second(0)]);
    filled(t);
    const r = await render(t);
    t.cart.addOpening({ id: 'new1', productId: 'box', pieces: [{ specId: 'a', quantity: 1 }] });
    t.cart.addOpening({ id: 'new2', productId: 'box2', pieces: [{ specId: 'z', quantity: 1 }] });
    await r.settle();
    t.groupBuys.getGroupBuy.mockResolvedValue({
      groupBuy: groupBuy(),
      products: [opened(), second(1)],
    });
    t.groupBuys.saveMyOrder.mockRejectedValueOnce(
      new ConnectError('x', Code.ResourceExhausted, undefined, [
        { desc: ErrorDetailSchema, value: create(ErrorDetailSchema, { reason: 'BUNDLE_LIMIT' }) },
      ]),
    );
    must(r.button('送出訂單')).click();
    await r.settle();
    expect(must(r.el.querySelector('[role="alert"]')).textContent).toContain(
      '「盲盒」已經開滿 1 套了。',
    );
    const back = [...r.el.querySelectorAll('a')].find((a) => a.textContent?.includes('回去調整'));
    expect(back?.getAttribute('href')).toBe('/g/g1/p/box2');
  });
});

describe('claims on the list at phone width', () => {
  it('says where they are changed in the bottom bar too', async () => {
    const t = await setup(ShopPageComponent, groupBuy(), [...PRODUCTS, BOX]);
    t.groupBuys.getMyGroupBuyOrder.mockResolvedValue(withClaims());
    const r = await render(t);
    expect(must(r.el.querySelector('app-cart-summary .bar')).textContent).toContain(
      '套組的認領到商品頁改',
    );
  });
});
