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
  GroupBuySchema,
  PaymentTiming,
  PickupType,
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

async function setup<T>(component: new () => T, gb = groupBuy()) {
  const groupBuys = {
    getGroupBuy: vi.fn().mockResolvedValue({ groupBuy: gb, products: PRODUCTS }),
    getMyGroupBuyOrder: vi.fn().mockResolvedValue(undefined),
    getMyOrders: vi.fn().mockResolvedValue({ orders: [] }),
    saveMyOrder: vi.fn().mockResolvedValue({ cancelled: false }),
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
    const options = [...r.el.querySelectorAll('label.option')].map((o) => o.textContent);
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
    must(r.button('確認訂單內容')).click();
    await r.settle();
    await new Promise((res) => setTimeout(res));

    expect(t.navigate).not.toHaveBeenCalledWith(['/g', 'g1', 'confirm']);
    expect(r.el.textContent).toContain('請填寫超商');
    expect(r.el.textContent).toContain('請填寫門市名稱');
    expect(r.el.textContent).toContain('請選擇聯絡方式');
    expect(document.activeElement?.getAttribute('data-field')).toBe('storeBrand');
  });

  it('goes on to confirm once the fields are filled', async () => {
    const t = await setup(CheckoutPageComponent);
    filled(t);
    const r = await render(t);
    must(r.button('確認訂單內容')).click();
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

  it('cannot send once the group buy is closed', async () => {
    const t = await ready(groupBuy(LifecycleStatus.CLOSED));
    expect(t.button('送出訂單')?.disabled).toBe(true);
  });
});
