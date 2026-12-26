import { ErrorDetailSchema } from '../../core/api/gen/buygo/v1/common_pb';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, Router, convertToParamMap, provideRouter } from '@angular/router';
import { create, type MessageInitShape } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { Code, ConnectError } from '@connectrpc/connect';
import { BehaviorSubject, NEVER, of } from 'rxjs';
import { afterEach, describe, expect, it, vi } from 'vitest';

import {
  ContactPlatform,
  LifecycleStatus,
  OrganizerContactVisibility,
  PaymentMethod,
  PaymentRecordStatus,
} from '../../core/api/gen/buygo/v1/common_pb';
import {
  GroupBuySchema,
  OrderItemSchema,
  OrderItemStatus,
  OrderSchema,
  PaymentTiming,
  PickupTiming,
  PickupType,
  type GroupBuy,
  type GroupBuySettings,
  type Order,
  ProductSchema,
} from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { AuthService } from '../../core/auth/auth.service';
import { GroupBuyService } from '../../core/groupbuy/groupbuy.service';
import { QrDrawer } from '../event/checkin-qr/checkin-qr-dialog';
import { MyOrderPageComponent } from './my-order-page.component';
import { PayPageComponent } from './pay-page.component';
import { UiDialog } from '../../shared/ui/dialog/dialog.service';
import { ReduceProposedDialog } from './reduce-proposed-dialog';

function must<T>(value: T | null | undefined): T {
  if (value === null || value === undefined) throw new Error('missing');
  return value;
}

function groupBuy(contacts?: GroupBuySettings['organizerContacts']): GroupBuy {
  return create(GroupBuySchema, {
    id: 'g1',
    status: LifecycleStatus.OPEN,
    effectiveStatus: LifecycleStatus.OPEN,
    creator: { id: 'u0', displayName: '小安' },
    settings: {
      title: '9 月首爾美妝代購',
      pickupTiming: PickupTiming.AT_ARRIVAL,
      paymentTiming: PaymentTiming.AT_ORDER,
      payment: {
        cashEnabled: true,
        transferEnabled: true,
        transferInstructions: '玉山銀行（808）\n轉帳帳號：0123-456-789',
      },
      pickupOptions: [
        { type: PickupType.SELF, fee: 0n, note: '面交（限雙北）' },
        { type: PickupType.HOME, fee: 120n, note: '黑貓宅急便' },
      ],
      organizerContacts: contacts,
    },
  });
}

const PAID_AT = timestampFromDate(new Date('2026-11-08T13:30:07Z'));

function order(o: Exclude<MessageInitShape<typeof OrderSchema>, Order> = {}): Order {
  return create(OrderSchema, {
    id: 'o1',
    groupBuyId: 'g1',
    contact: { platform: ContactPlatform.LINE, handle: 'xiaoming' },
    items: [
      {
        id: 'i1',
        specId: 'mask',
        productName: '面膜',
        quantity: 2,
        unitPrice: 300n,
        status: OrderItemStatus.ORDERED,
      },
    ],
    goodsAmount: 600n,
    paymentTiming: PaymentTiming.AT_ORDER,
    summary: { payable: 600n, confirmedAmount: 0n, difference: 600n },
    canEditItems: true,
    canCancel: true,
    payments: [
      {
        id: 'p1',
        method: PaymentMethod.TRANSFER,
        accountLast5: '40217',
        amount: 500n,
        paidAt: PAID_AT,
        status: PaymentRecordStatus.PENDING,
        createdAt: { seconds: 5n },
      },
      {
        id: 'p2',
        method: PaymentMethod.CASH,
        amount: 80n,
        paidAt: PAID_AT,
        status: PaymentRecordStatus.REJECTED,
        rejectReason: '沒收到現金',
      },
      {
        id: 'p3',
        method: PaymentMethod.CASH,
        amount: 20n,
        paidAt: PAID_AT,
        status: PaymentRecordStatus.CONFIRMED,
      },
    ],
    ...o,
  });
}

async function setup<T>(
  component: new () => T,
  o: {
    order?: Order;
    query?: Record<string, string>;
    contacts?: GroupBuySettings['organizerContacts'];
    status?: LifecycleStatus;
    /** Neither cash nor transfer is on: data from before GB-21. */
    noMethod?: boolean;
    products?: MessageInitShape<typeof ProductSchema>[];
  } = {},
) {
  const current = o.order ?? order();
  const gb = groupBuy(o.contacts);
  if (o.noMethod && gb.settings?.payment) {
    gb.settings.payment.cashEnabled = false;
    gb.settings.payment.transferEnabled = false;
  }
  const groupBuys = {
    getGroupBuy: vi.fn().mockResolvedValue({
      groupBuy: {
        ...gb,
        effectiveStatus: o.status ?? LifecycleStatus.OPEN,
      },
      products: (o.products ?? []).map((p) => create(ProductSchema, p)),
    }),
    getMyGroupBuyOrder: vi.fn().mockResolvedValue(current),
    updateMyPickup: vi
      .fn()
      .mockResolvedValue(
        order({ pickup: { type: PickupType.HOME, address: '台北市' }, pickupNote: '黑貓宅急便' }),
      ),
    cancelOrder: vi.fn().mockResolvedValue(undefined),
    saveMyOrder: vi.fn().mockResolvedValue({ order: current, cancelled: false }),
    addMyPayment: vi.fn().mockResolvedValue(current),
    updateMyPayment: vi.fn().mockResolvedValue(current),
    deleteMyPayment: vi.fn().mockResolvedValue(order({ payments: [] })),
  };
  const query = new BehaviorSubject(convertToParamMap(o.query ?? {}));
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: GroupBuyService, useValue: groupBuys },
      {
        provide: AuthService,
        useValue: {
          whenReady: () => Promise.resolve(),
          isAuthenticated: () => true,
          user: () => ({ id: 'u1' }),
        },
      },
      {
        provide: ActivatedRoute,
        useValue: { paramMap: of(convertToParamMap({ id: 'g1' })), queryParamMap: query },
      },
    ],
  });
  const router = TestBed.inject(Router);
  const navigate = vi.spyOn(router, 'navigate').mockResolvedValue(true);
  const fixture = TestBed.createComponent(component);
  const settle = async () => {
    fixture.detectChanges();
    await fixture.whenStable();
    await new Promise((r) => setTimeout(r));
    fixture.detectChanges();
  };
  await settle();
  const el = fixture.nativeElement as HTMLElement;
  const button = (text: string) =>
    [...document.querySelectorAll<HTMLButtonElement>('button')].find(
      (b) => b.textContent?.trim() === text || b.getAttribute('aria-label') === text,
    );
  return { el, groupBuys, navigate, settle, button, query };
}

afterEach(() => {
  document.querySelectorAll('.cdk-overlay-container').forEach((c) => (c.innerHTML = ''));
});

describe('MyOrderPageComponent', () => {
  it('shows the items, the amounts and the payment records as the server sent them', async () => {
    const t = await setup(MyOrderPageComponent);
    const goods = t.el.querySelector('ui-sheet');
    expect(goods?.querySelector('h2')?.textContent).toBe('貨到哪了');
    expect(goods?.querySelector('header .note')?.textContent).toBe('2 件');
    // The route says where the two pieces are.
    expect(
      [...(goods?.querySelectorAll('ui-route li') ?? [])].map((li) =>
        li.textContent?.replace(/\s+/g, ' ').trim(),
      ),
    ).toEqual(['下單完成 2 件', '海外抵達', '海外發送', '國內抵達', '發送完成']);
    expect(t.el.querySelector('[data-alert="due"] a')?.textContent?.trim()).toBe('回報付款');
    expect(t.el.textContent).toContain('NT$300 × 2');
    expect(t.el.querySelector('[data-alert="due"]')?.textContent).toContain('應付 NT$600');
    expect(t.el.querySelector('[data-testid="difference"]')?.textContent).toContain('NT$600');
    const rows = [...t.el.querySelectorAll('[data-testid="payment"]')];
    expect(rows).toHaveLength(3);
    expect(rows[0].textContent).toContain('待確認');
    expect(rows[1].textContent).toContain('退回原因：沒收到現金');
    expect(rows[2].textContent).toContain('已確認');
    // Only the pending one can be changed.
    expect(t.el.querySelectorAll('[data-testid="payment"] button')).toHaveLength(1);
    expect(t.el.textContent).toContain('轉帳帳號：0123-456-789');
  });

  it('shows the proxy fee in the amount card between the goods and the shipping', async () => {
    const t = await setup(MyOrderPageComponent, {
      order: order({
        proxyFee: 18n,
        summary: { payable: 618n, confirmedAmount: 0n, difference: 618n },
      }),
    });
    const card = [...t.el.querySelectorAll('ui-summary')].find((s) =>
      s.textContent?.includes('代購費'),
    );
    const words = card?.textContent?.replace(/\s+/g, ' ') ?? '';
    expect(words).toMatch(/商品 ?(NT\$)?600 ?代購費 ?(NT\$)?18 ?運費/);
  });

  it('lists the domestic tracking numbers under 貨到哪了, each with a copy button', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } });
    try {
      const t = await setup(MyOrderPageComponent, {
        order: order({
          trackingNumbers: [
            { id: 't1', number: 'TW0012345', note: '黑貓，第 1 箱' },
            { id: 't2', number: '998877' },
          ],
        }),
      });
      const goods = must(t.el.querySelector('ui-sheet'));
      const block = must(goods.querySelector('[data-testid="my-tracking"]'));
      expect(block.querySelector('h3')?.textContent).toBe('追蹤號碼');
      const rows = [...block.querySelectorAll('li')];
      expect(rows.map((r) => r.querySelector('strong')?.textContent)).toEqual([
        'TW0012345',
        '998877',
      ]);
      expect(rows[0].textContent).toContain('黑貓，第 1 箱');
      expect(rows[1].querySelector('.muted')).toBeNull();
      expect(block.querySelector('a')).toBeNull();
      must(t.button('複製追蹤號碼 TW0012345')).click();
      await new Promise((r) => setTimeout(r));
      expect(writeText).toHaveBeenCalledWith('TW0012345');
    } finally {
      Reflect.deleteProperty(navigator, 'clipboard');
    }
  });

  it('shows nothing about tracking numbers when the order has none', async () => {
    const t = await setup(MyOrderPageComponent);
    expect(t.el.querySelector('[data-testid="my-tracking"]')).toBeNull();
    expect(t.el.textContent).not.toContain('追蹤號碼');
  });

  it('offers choosing the pickup before arrival, without the loud prompt', async () => {
    const t = await setup(MyOrderPageComponent);
    expect(t.el.querySelector('[data-testid="pickup-line"]')?.textContent).toContain('還沒選');
    expect(t.el.querySelector('[data-alert="pickup"]')).toBeNull();
    must(t.button('選取貨方式')).click();
    expect(t.navigate).toHaveBeenCalledWith(
      [],
      expect.objectContaining({ queryParams: { pickup: 'choose' } }),
    );
  });

  it('prompts loudly once something arrived and no pickup is chosen', async () => {
    const t = await setup(MyOrderPageComponent, {
      order: order({
        needsPickupChoice: true,
        items: [
          {
            specId: 'mask',
            productName: '面膜',
            quantity: 2,
            status: OrderItemStatus.ARRIVED_DOMESTIC,
          },
        ],
      }),
    });
    const prompt = must(t.el.querySelector('[data-alert="pickup"]'));
    expect(prompt.textContent).toContain('你有 2 件商品已到國內');
    // The member's turn: the amber band, with the one button beside the words.
    expect(prompt.classList.contains('tone-warn')).toBe(true);
    expect(prompt.querySelector('button')?.textContent?.trim()).toBe('選取貨方式');
    expect([...t.el.querySelectorAll('ui-route li')].map((li) => !!li.querySelector('b'))).toEqual([
      false,
      false,
      false,
      true,
      false,
    ]);
  });

  it('is read only once the group buy is archived, except for payments (GB-06)', async () => {
    const t = await setup(MyOrderPageComponent, {
      status: LifecycleStatus.ARCHIVED,
      query: { pickup: 'choose' },
      order: order({
        needsPickupChoice: true,
        paymentTimingChanged: true,
        canEditItems: false,
        canCancel: false,
      }),
    });
    expect(t.el.querySelector('[data-alert]')).toBeNull();
    expect(t.el.querySelector('input[type="radio"]')).toBeNull();
    expect(t.button('選取貨方式')).toBeUndefined();
    expect(t.el.querySelector('[data-testid="difference"]')?.textContent).toContain('NT$600');
    expect(t.el.querySelectorAll('[data-testid="payment"]')).toHaveLength(3);
    expect(t.el.querySelector('.sheet-foot a')?.textContent?.trim()).toBe('回報付款');
    expect(t.el.querySelector('[data-testid="locked"]')?.textContent).toContain('已封存，');
  });

  it('keeps the pickup of an archived group buy as it is', async () => {
    const t = await setup(MyOrderPageComponent, {
      status: LifecycleStatus.ARCHIVED,
      order: order({
        pickup: { type: PickupType.HOME, address: '台北市' },
        paymentTiming: PaymentTiming.AT_DELIVERY,
      }),
    });
    expect(t.button('修改取貨方式')).toBeUndefined();
    expect(t.el.textContent).not.toContain('出貨時才');
  });

  it('saves the chosen pickup and shows it with its note', async () => {
    const t = await setup(MyOrderPageComponent, { query: { pickup: 'choose' } });
    const options = [...t.el.querySelectorAll<HTMLInputElement>('input[type="radio"]')];
    expect(options[0].closest('label')?.textContent).toContain('面交（限雙北）');
    expect(options[1].closest('label')?.textContent).toContain('黑貓宅急便');
    options[1].click();
    await t.settle();
    const fill = (field: string, value: string) => {
      const input = must(t.el.querySelector<HTMLInputElement>(`[data-field="${field}"]`));
      input.value = value;
      input.dispatchEvent(new Event('input'));
    };
    fill('address', '台北市');
    fill('recipientName', '王小明');
    fill('recipientPhone', '0912');
    await t.settle();
    must(t.button('儲存取貨方式')).click();
    await t.settle();
    expect(t.groupBuys.updateMyPickup).toHaveBeenCalledWith(
      'o1',
      { type: PickupType.HOME, address: '台北市', recipientName: '王小明', recipientPhone: '0912' },
      false,
    );
    t.query.next(convertToParamMap({}));
    await t.settle();
    const line = t.el.querySelector('[data-testid="pickup-line"]')?.textContent ?? '';
    expect(line.replace(/\s+/g, ' ').trim()).toBe('宅配 · 台北市 黑貓宅急便');
  });

  it('does not save a pickup with empty required fields', async () => {
    const t = await setup(MyOrderPageComponent, { query: { pickup: 'choose' } });
    t.el.querySelectorAll<HTMLInputElement>('input[type="radio"]')[1].click();
    await t.settle();
    must(t.button('儲存取貨方式')).click();
    await t.settle();
    expect(t.groupBuys.updateMyPickup).not.toHaveBeenCalled();
    expect(t.el.textContent).toContain('請填寫地址');
  });

  it('cancels only after confirming', async () => {
    const t = await setup(MyOrderPageComponent);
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
    expect(t.navigate).toHaveBeenCalledWith(['/g', 'g1']);
  });

  it('hides 修改訂單 and 取消訂單 when the server says no, and says why', async () => {
    const t = await setup(MyOrderPageComponent, {
      order: order({ canEditItems: false, canCancel: false }),
    });
    expect(t.button('取消訂單')).toBeUndefined();
    expect(t.el.textContent).not.toContain('修改訂單');
    expect(t.el.textContent).toContain('無法修改或取消訂單；要調整請聯絡主辦人（小安）');
  });

  describe('the organizer contacts', () => {
    const contacts = {
      visibility: OrganizerContactVisibility.PARTICIPANTS,
      contacts: [
        { label: '小安', platform: ContactPlatform.LINE, handle: 'an_buygo' },
        { label: '客服', platform: ContactPlatform.DISCORD, handle: 'help#1' },
      ],
    } as unknown as GroupBuySettings['organizerContacts'];
    const shown = (el: HTMLElement) =>
      [...el.querySelectorAll('[data-testid="organizer-contacts"] li')].map((li) =>
        li.textContent?.replace(/\s+/g, ' ').trim(),
      );

    it('are shown on a locked order, beside the sentence that says to contact the organizer', async () => {
      const t = await setup(MyOrderPageComponent, {
        order: order({ canEditItems: false, canCancel: false }),
        contacts,
      });
      expect(t.el.querySelector('[data-testid="locked"]')?.textContent).toContain(
        '請聯絡主辦人（小安）',
      );
      expect(t.el.querySelector('[data-testid="organizer-contacts"] h2')?.textContent).toBe(
        '主辦人聯絡方式',
      );
      expect(shown(t.el)).toEqual(['小安 LINE · an_buygo', '客服 Discord · help#1']);
    });

    it('are shown on an order that is not locked too', async () => {
      const t = await setup(MyOrderPageComponent, { contacts });
      expect(t.el.querySelector('[data-testid="locked"]')).toBeNull();
      expect(shown(t.el)).toHaveLength(2);
    });

    it('leave nothing on the page when the server sent none', async () => {
      const t = await setup(MyOrderPageComponent, {
        order: order({ canEditItems: false, canCancel: false }),
      });
      expect(t.el.querySelector('[data-testid="organizer-contacts"]')).toBeNull();
      expect(t.el.textContent).not.toContain('主辦人聯絡方式');
      expect(t.el.textContent).toContain('請聯絡主辦人（小安）');
    });
  });

  it('offers 修改訂單 without 取消訂單 when only editing is allowed', async () => {
    const t = await setup(MyOrderPageComponent, {
      order: order({ canEditItems: true, canCancel: false }),
    });
    expect(t.el.textContent).toContain('修改訂單');
    expect(t.button('取消訂單')).toBeUndefined();
    expect(t.el.querySelector('[data-testid="locked"]')?.textContent).toContain(
      '已有商品下單完成，不能自己取消訂單',
    );
  });

  it('deletes a pending payment after confirming', async () => {
    const t = await setup(MyOrderPageComponent);
    must(t.button('刪除 轉帳 · 後五碼 40217 NT$500')).click();
    await t.settle();
    const confirm = [
      ...document.querySelectorAll<HTMLButtonElement>('[role="dialog"] button'),
    ].find((b) => b.textContent?.trim() === '刪除');
    must(confirm).click();
    await t.settle();
    expect(t.groupBuys.deleteMyPayment).toHaveBeenCalledWith('p1');
    expect(t.el.querySelectorAll('[data-testid="payment"]')).toHaveLength(0);
  });
});

describe('bundle claims on my order', () => {
  it('are listed with which bundle they are in, with nothing to change them', async () => {
    const claim = (bundle: number) => ({
      id: `c${bundle}`,
      specId: 'a',
      productName: '公仔',
      specName: 'A 款',
      bundleId: `b${bundle}`,
      bundleNumber: bundle,
      quantity: 1,
      unitPrice: 220n,
      status: OrderItemStatus.UNORDERED,
    });
    const t = await setup(MyOrderPageComponent, {
      order: order({ items: [claim(1), claim(2)], goodsAmount: 440n }),
    });
    const rows = [...t.el.querySelectorAll('.goods li')];
    expect(rows.map((li) => li.querySelector('strong')?.textContent?.trim())).toEqual([
      '公仔・A 款・第 1 套 ×1',
      '公仔・A 款・第 2 套 ×1',
    ]);
    expect(t.el.querySelectorAll('.goods button, .goods input')).toHaveLength(0);
  });
});

describe('the pickup QR', () => {
  it('opens the dialog with the link of this order', async () => {
    const draw = vi.fn().mockResolvedValue(undefined);
    TestBed.overrideProvider(QrDrawer, { useValue: { draw } });
    const t = await setup(MyOrderPageComponent, { order: order({ pickupCode: 'code-9' }) });
    must(t.button('取貨 QR')).click();
    await t.settle();
    const shown = document.querySelector('.cdk-overlay-container [data-testid="pickup-qr"]');
    expect(shown?.getAttribute('data-pickup-url')).toBe(`${location.origin}/pickup/code-9`);
    expect(document.querySelector('.cdk-overlay-container')?.textContent).toContain(
      '9 月首爾美妝代購',
    );
  });

  it('has no button without a code', async () => {
    const t = await setup(MyOrderPageComponent);
    expect(t.button('取貨 QR')).toBeUndefined();
  });

  it('has no button once the group buy is archived', async () => {
    const t = await setup(MyOrderPageComponent, {
      order: order({ pickupCode: 'code-9' }),
      status: LifecycleStatus.ARCHIVED,
    });
    expect(t.button('取貨 QR')).toBeUndefined();
  });
});

describe('a payment that waits for the organizer', () => {
  const waiting = order({
    summary: { payable: 600n, confirmedAmount: 0n, pendingAmount: 600n, difference: 600n },
  });

  it('does not ask to pay again on the order page', async () => {
    const t = await setup(MyOrderPageComponent, { order: waiting });
    expect(t.el.querySelector('[data-alert="due"]')).toBeNull();
    expect(must(t.el.querySelector('[data-alert="reported"]')).textContent).toContain(
      '已回報 NT$600，等主辦人確認',
    );
    const links = [...t.el.querySelectorAll('a')].map((a) => a.textContent?.trim());
    expect(links).toContain('再回報一筆');
    expect(links).not.toContain('回報付款');
  });

  it('leaves the amount of another report empty', async () => {
    const t = await setup(PayPageComponent, { order: waiting });
    expect(t.el.textContent).toContain('已回報 NT$600，等主辦人確認');
    expect(t.el.textContent).toContain('現在不用再付款');
    expect(must(t.el.querySelector<HTMLInputElement>('[data-field="amount"]')).value).toBe('');
    // Nothing is asked for: the band is the blue one, and the page is named for another report.
    expect(t.el.querySelector('ui-alert')?.classList.contains('tone-info')).toBe(true);
    expect(t.el.querySelector('h1')?.textContent?.trim()).toBe('再回報一筆');
  });
});

describe('PayPageComponent', () => {
  it('starts from the last digits and what is due, and sends a new record', async () => {
    const t = await setup(PayPageComponent);
    const value = (f: string) =>
      must(t.el.querySelector<HTMLInputElement>(`[data-field="${f}"]`)).value;
    expect(value('accountLast5')).toBe('40217');
    expect(value('amount')).toBe('600');
    expect(t.el.textContent).toContain('目前應補 NT$600');
    expect(t.el.querySelector('ui-alert')?.classList.contains('tone-warn')).toBe(true);
    // The page is named for what is done on it; the group buy it is for is under the name.
    expect(t.el.querySelector('h1')?.textContent?.trim()).toBe('回報付款');
    expect(t.el.querySelector('ui-page-header')?.textContent).toContain(
      t.el.querySelector('.of')?.textContent ?? 'none',
    );
    expect(t.el.querySelector('.of')?.textContent?.trim()).not.toBe('');
    must(t.button('送出，等待確認')).click();
    await t.settle();
    expect(t.groupBuys.addMyPayment).toHaveBeenCalledWith(
      'o1',
      expect.objectContaining({
        method: PaymentMethod.TRANSFER,
        accountLast5: '40217',
        amount: 600n,
      }),
    );
    expect(t.navigate).toHaveBeenCalledWith(['/g', 'g1', 'order']);
  });

  it('says there is no payment method instead of a form nobody can send', async () => {
    const t = await setup(PayPageComponent, { noMethod: true });
    expect(t.el.querySelector('form')).toBeNull();
    expect(t.el.querySelector('ui-empty')?.textContent).toContain(
      '這個團購還沒有設定付款方式，請聯絡主辦人',
    );
    const back = must(t.el.querySelector('ui-empty a'));
    expect(back.textContent?.trim()).toBe('回到我的訂單');
    expect(back.getAttribute('href')).toBe('/g/g1/order');
    expect(t.button('送出，等待確認')).toBeUndefined();
    expect(t.groupBuys.addMyPayment).not.toHaveBeenCalled();
  });

  it('blocks a bad transfer and shows the error under the field', async () => {
    const t = await setup(PayPageComponent);
    const last5 = must(t.el.querySelector<HTMLInputElement>('[data-field="accountLast5"]'));
    last5.value = '123';
    last5.dispatchEvent(new Event('input'));
    must(t.button('送出，等待確認')).click();
    await t.settle();
    expect(t.groupBuys.addMyPayment).not.toHaveBeenCalled();
    expect(t.el.textContent).toContain('後五碼是五個數字');
  });

  it('changes a pending record, and refuses one that is not pending', async () => {
    const t = await setup(PayPageComponent, { query: { edit: 'p1' } });
    expect(must(t.el.querySelector<HTMLInputElement>('[data-field="amount"]')).value).toBe('500');
    expect(t.el.querySelector('h1')?.textContent?.trim()).toBe('修改付款紀錄');
    must(t.button('儲存修改')).click();
    await t.settle();
    expect(t.groupBuys.updateMyPayment).toHaveBeenCalledWith(
      'p1',
      // The seconds the input cannot show are still there: nothing was typed.
      expect.objectContaining({ amount: 500n, paidAt: new Date('2026-11-08T13:30:07Z') }),
    );

    TestBed.resetTestingModule();
    const r = await setup(PayPageComponent, { query: { edit: 'p3' } });
    expect(r.el.textContent).toContain('這筆付款紀錄已經不能修改');
  });
});

describe('MyOrderPageComponent with a product the member proposed', () => {
  const proposed = (o: MessageInitShape<typeof OrderItemSchema> = {}) => ({
    id: 'i2',
    specId: 'px',
    productName: '限定玩偶',
    quantity: 3,
    unitPrice: 2720n,
    unitProxyFee: 82n,
    status: OrderItemStatus.UNORDERED,
    memberProposed: true,
    ...(o as object),
  });
  const own = { id: 'i1', specId: 'mask', productName: '面膜', quantity: 2 };
  const REDUCE = '減少數量：限定玩偶';
  const stepDown = async (t: Awaited<ReturnType<typeof setup>>, times = 1) => {
    for (let i = 0; i < times; i++) {
      must(t.button('減少 限定玩偶')).click();
      await t.settle();
    }
  };

  it('labels it, and writes its proxy fee under the price', async () => {
    const t = await setup(MyOrderPageComponent, {
      order: order({ items: [own, proposed()] }),
    });
    const rows = [...t.el.querySelectorAll('.goods li')];
    expect(rows[0].textContent).not.toContain('提出的商品');
    expect(rows[1].textContent).toContain('提出的商品');
    expect(rows[1].textContent).toContain('NT$2,720 × 3');
    expect(rows[1].textContent).toContain('代購費 NT$82 × 3');
    expect(rows[0].querySelector('button.reduce')).toBeNull();
  });

  it('names the button with the words written on it (WCAG 2.5.3)', async () => {
    const t = await setup(MyOrderPageComponent, { order: order({ items: [own, proposed()] }) });
    const button = must(t.el.querySelector('button.reduce'));
    expect(button.getAttribute('aria-label')).toContain(button.textContent?.trim());
  });

  it('writes no fee line without a fee of its own (whole-order pricing)', async () => {
    const t = await setup(MyOrderPageComponent, {
      order: order({ items: [proposed({ unitPrice: undefined, unitProxyFee: undefined })] }),
    });
    expect(t.el.querySelector('.goods li')?.textContent).not.toContain('代購費');
  });

  it('opens 減少數量 as a sheet on phones', async () => {
    const t = await setup(MyOrderPageComponent, { order: order({ items: [own, proposed()] }) });
    const open = vi
      .spyOn(TestBed.inject(UiDialog), 'open')
      .mockReturnValue({ closed: NEVER } as never);
    must(t.button(REDUCE)).click();
    expect(open).toHaveBeenCalledExactlyOnceWith(
      ReduceProposedDialog,
      expect.objectContaining({ sheetOnPhone: true }),
    );
  });

  it('only goes down, says so first, and saves that one line with the contact', async () => {
    const t = await setup(MyOrderPageComponent, { order: order({ items: [own, proposed()] }) });
    must(t.button(REDUCE)).click();
    await t.settle();
    const dialog = must(document.querySelector('[role="dialog"]'));
    expect(dialog.textContent).toContain('提出的商品減少後不能自己加回來，要加請再提一筆。');
    expect(must(t.button('增加 限定玩偶')).disabled).toBe(true);
    expect(must(t.button('確定減少')).disabled).toBe(true);
    await stepDown(t);
    expect(t.groupBuys.saveMyOrder).not.toHaveBeenCalled();
    must(t.button('確定減少')).click();
    await t.settle();
    expect(t.groupBuys.saveMyOrder).toHaveBeenCalledWith({
      groupBuyId: 'g1',
      items: [{ specId: 'px', quantity: 2 }],
      contact: { platform: ContactPlatform.LINE, handle: 'xiaoming', note: '' },
    });
  });

  it('cannot go below the pieces already ordered, and has no button when all are', async () => {
    const t = await setup(MyOrderPageComponent, {
      order: order({
        items: [
          proposed({ quantity: 1, status: OrderItemStatus.ORDERED }),
          proposed({ id: 'i3', quantity: 2 }),
        ],
      }),
    });
    must(t.button(REDUCE)).click();
    await t.settle();
    await stepDown(t, 2);
    expect(must(t.button('減少 限定玩偶')).disabled).toBe(true);
    TestBed.resetTestingModule();
    document.querySelectorAll('.cdk-overlay-container').forEach((c) => (c.innerHTML = ''));
    const all = await setup(MyOrderPageComponent, {
      order: order({ items: [proposed({ status: OrderItemStatus.ORDERED })] }),
    });
    expect(all.button(REDUCE)).toBeUndefined();
  });

  it('has no button once the order cannot be edited', async () => {
    const t = await setup(MyOrderPageComponent, {
      order: order({ items: [proposed()], canEditItems: false }),
    });
    expect(t.button(REDUCE)).toBeUndefined();
  });

  it('warns that 0 of the only line cancels the order, and leaves for the group buy', async () => {
    const t = await setup(MyOrderPageComponent, {
      order: order({ items: [proposed({ quantity: 1 })] }),
    });
    t.groupBuys.saveMyOrder.mockResolvedValue({ cancelled: true });
    must(t.button(REDUCE)).click();
    await t.settle();
    await stepDown(t);
    expect(document.body.textContent).toContain('減到 0 會取消整張訂單。');
    must(t.button('確定減少')).click();
    await t.settle();
    await new Promise((r) => setTimeout(r, 400));
    expect(t.navigate).toHaveBeenCalledWith(['/g', 'g1']);
  });

  it('keeps the dialog with the reason when the server refuses', async () => {
    const t = await setup(MyOrderPageComponent, { order: order({ items: [own, proposed()] }) });
    t.groupBuys.saveMyOrder.mockRejectedValue(
      new ConnectError('failed precondition: 團購目前沒有開放下單', Code.FailedPrecondition),
    );
    must(t.button(REDUCE)).click();
    await t.settle();
    await stepDown(t);
    must(t.button('確定減少')).click();
    await t.settle();
    expect(document.querySelector('.ui-dialog__error')?.textContent?.trim()).toBe(
      '團購目前沒有開放下單',
    );
  });

  it('has no 減少數量 on a failed line, which has nothing left to take off', async () => {
    const t = await setup(MyOrderPageComponent, {
      order: order({ items: [own, proposed({ status: OrderItemStatus.FAILED })] }),
    });
    expect(t.button(REDUCE)).toBeUndefined();
  });

  it('takes off the live pieces only when part of the line failed', async () => {
    const t = await setup(MyOrderPageComponent, {
      order: order({
        items: [
          own,
          proposed({ quantity: 2 }),
          proposed({ id: 'i3', quantity: 3, status: OrderItemStatus.FAILED }),
        ],
      }),
    });
    must(t.button(REDUCE)).click();
    await t.settle();
    expect(must(t.button('增加 限定玩偶')).disabled).toBe(true);
    await stepDown(t);
    must(t.button('確定減少')).click();
    await t.settle();
    expect(t.groupBuys.saveMyOrder).toHaveBeenCalledWith(
      expect.objectContaining({ items: [{ specId: 'px', quantity: 1 }] }),
    );
  });

  it('does not warn of cancelling while another line stays on the order', async () => {
    const t = await setup(MyOrderPageComponent, {
      order: order({ items: [own, proposed({ quantity: 1 })] }),
    });
    must(t.button(REDUCE)).click();
    await t.settle();
    await stepDown(t);
    expect(document.body.textContent).not.toContain('會取消整張訂單');
  });

  it("does not warn a bundle's owner: the emptied order stays (BD-22)", async () => {
    const t = await setup(MyOrderPageComponent, {
      order: order({ items: [proposed({ quantity: 1 })], bundles: [{ bundleId: 'b1' }] }),
    });
    must(t.button(REDUCE)).click();
    await t.settle();
    await stepDown(t);
    expect(document.body.textContent).not.toContain('會取消整張訂單');
  });

  it.each([
    ['PICKUP_REQUIRED', '請選擇取貨方式', '/g/g1/checkout', '去「取貨與聯絡」'],
    ['NOTICE_REQUIRED', '請先閱讀並同意注意事項', '/g/g1/notice', '去看注意事項'],
  ])(
    'says why and then leads there when the server says %s',
    async (reason, sentence, href, words) => {
      const t = await setup(MyOrderPageComponent, { order: order({ items: [own, proposed()] }) });
      t.groupBuys.saveMyOrder.mockRejectedValue(
        new ConnectError(`invalid argument: ${sentence}`, Code.InvalidArgument, undefined, [
          { desc: ErrorDetailSchema, value: { reason } },
        ]),
      );
      must(t.button(REDUCE)).click();
      await t.settle();
      await stepDown(t);
      must(t.button('確定減少')).click();
      await t.settle();
      const dialog = must(document.querySelector('[role="dialog"]'));
      const error = must(dialog.querySelector('.ui-dialog__error'));
      expect(error.textContent?.trim()).toBe(sentence);
      expect(dialog.querySelectorAll('.ui-dialog__error')).toHaveLength(1);
      const link = must(dialog.querySelector<HTMLAnchorElement>('a[href]'));
      expect(error.compareDocumentPosition(link) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
      expect(link.getAttribute('href')).toBe(href);
      expect(link.textContent?.trim()).toBe(words);
      expect(dialog.textContent).toContain('送出訂單之後，回到這裡再減少數量。');
    },
  );

  const needsPickup = () =>
    new ConnectError('invalid argument: 請選擇取貨方式', Code.InvalidArgument, undefined, [
      { desc: ErrorDetailSchema, value: { reason: 'PICKUP_REQUIRED' } },
    ]);

  it('closes the dialog when the way on is followed', async () => {
    const t = await setup(MyOrderPageComponent, { order: order({ items: [own, proposed()] }) });
    vi.spyOn(TestBed.inject(Router), 'navigateByUrl').mockResolvedValue(true);
    t.groupBuys.saveMyOrder.mockRejectedValue(needsPickup());
    must(t.button(REDUCE)).click();
    await t.settle();
    await stepDown(t);
    must(t.button('確定減少')).click();
    await t.settle();
    must(document.querySelector<HTMLAnchorElement>('[role="dialog"] a[href]')).click();
    await t.settle();
    expect(document.querySelector('[role="dialog"]')).toBeNull();
  });

  it('takes the last refusal and its link away while it saves again', async () => {
    const t = await setup(MyOrderPageComponent, { order: order({ items: [own, proposed()] }) });
    t.groupBuys.saveMyOrder
      .mockRejectedValueOnce(needsPickup())
      .mockReturnValue(new Promise(() => undefined));
    must(t.button(REDUCE)).click();
    await t.settle();
    await stepDown(t);
    must(t.button('確定減少')).click();
    await t.settle();
    const dialog = must(document.querySelector('[role="dialog"]'));
    expect(dialog.querySelector('a[href]')).not.toBeNull();
    must(t.button('確定減少')).click();
    await t.settle();
    expect(dialog.querySelector('a[href]')).toBeNull();
    expect(dialog.querySelector('.ui-dialog__error')).toBeNull();
  });

  it('offers no such link for another refusal', async () => {
    const t = await setup(MyOrderPageComponent, { order: order({ items: [own, proposed()] }) });
    t.groupBuys.saveMyOrder.mockRejectedValue(
      new ConnectError('failed precondition: 團購目前沒有開放下單', Code.FailedPrecondition),
    );
    must(t.button(REDUCE)).click();
    await t.settle();
    await stepDown(t);
    must(t.button('確定減少')).click();
    await t.settle();
    expect(document.querySelector('[role="dialog"] a[href]')).toBeNull();
  });
});

describe('a bundle I own, on my order', () => {
  const piece = (letter: string, o: { fallback?: boolean; price?: bigint } = {}) => ({
    id: `i-${letter}${o.fallback ? '-f' : ''}`,
    specId: letter,
    productName: '公仔',
    specName: `${letter} 款`,
    bundleId: 'b1',
    bundleNumber: 1,
    bundleFallback: !!o.fallback,
    quantity: 1,
    unitPrice: 'price' in o ? o.price : 220n,
    status: OrderItemStatus.UNORDERED,
  });
  // Amounts that no sum of the pieces would give: they are the server's.
  const owned = {
    bundleId: 'b1',
    productName: '公仔',
    number: 1,
    unclaimed: 3,
    claimedAmount: 441n,
    fallAmount: 661n,
    ownerTotal: 1103n,
  };
  const mine = (o: Record<string, unknown> = {}, more: ReturnType<typeof piece>[] = []) =>
    order({
      items: [piece('A'), piece('B'), ...more],
      goodsAmount: 440n,
      bundles: [{ ...owned, ...o }],
      bundlesFallTotal: 663n,
      canCancel: false,
      payments: [],
    });
  const flat = (e: Element | null | undefined) => e?.textContent?.replace(/\s+/g, ' ').trim() ?? '';

  it('lists my claims apart from the rest with the server’s three amounts', async () => {
    const t = await setup(MyOrderPageComponent, { order: mine({ othersClaimed: true }) });
    const block = must(t.el.querySelector('app-my-bundle'));
    expect(flat(block.querySelector('h2'))).toBe('公仔・第 1 套');
    expect(flat(block.querySelector('[data-testid="claimed"] h3'))).toBe('你認領的NT$441');
    expect(flat(block.querySelector('[data-testid="fallen"] h3'))).toBe('沒人認領、歸你的NT$661');
    expect(flat(block.querySelector('[data-testid="fallen"] p'))).toBe(
      '截止時沒人認領的會歸你：3 個，NT$661。',
    );
    expect(flat(block.querySelector('[data-testid="total"]'))).toBe('這一套你要付NT$1,103');
    expect([...block.querySelectorAll('li strong')].map((s) => flat(s))).toEqual([
      'A 款 ×1',
      'B 款 ×1',
    ]);
    expect(t.el.querySelectorAll('.goods li')).toHaveLength(0);
    expect(t.el.textContent).not.toContain('這張訂單沒有商品');
    expect(flat(t.el.querySelector('[data-testid="fall-note"]'))).toBe(
      '照現在的認領，截止時會再加 NT$663',
    );
    expect(t.el.querySelector('ui-summary [data-testid="fall-note"]')).not.toBeNull();
    expect(flat(block.querySelector('[data-testid="cannot-cancel"]'))).toBe(
      '已經有人認領這一套，你不能退出。要換主人，請聯絡主辦人。',
    );
    expect(t.button('取消這一套')).toBeUndefined();
  });

  it('puts what fell in its own group and says it is settled', async () => {
    const t = await setup(MyOrderPageComponent, {
      order: mine({ unclaimed: 0, settled: true }, [piece('J', { fallback: true })]),
      status: LifecycleStatus.CLOSED,
    });
    const block = must(t.el.querySelector('app-my-bundle'));
    expect(flat(block.querySelector('[data-testid="state"]'))).toBe('已結算');
    expect(flat(block.querySelector('[data-testid="fallen"] li strong'))).toBe('J 款 ×1');
    expect(block.querySelectorAll('[data-testid="claimed"] li')).toHaveLength(2);
    expect(block.querySelector('[data-testid="fallen"] p')).toBeNull();
    expect(block.querySelector('[data-testid="cannot-cancel"]')).toBeNull();
  });

  const box = [{ id: 'box', specs: ['A', 'B', 'C', 'I', 'J', 'K'].map((id) => ({ id })) }];
  const names = (rows: Iterable<Element>) => [...rows].map((row) => flat(row).match(/(.) 款/)?.[1]);

  it('lists both groups of my bundle in the order of the sub-items', async () => {
    const t = await setup(MyOrderPageComponent, {
      order: order({
        items: [
          piece('B'),
          piece('C'),
          piece('A'),
          piece('K', { fallback: true }),
          piece('I', { fallback: true }),
          piece('J', { fallback: true }),
        ],
        bundles: [{ ...owned, unclaimed: 0, settled: true }],
      }),
      status: LifecycleStatus.CLOSED,
      products: box,
    });
    const block = must(t.el.querySelector('app-my-bundle'));
    expect(names(block.querySelectorAll('[data-testid="claimed"] li strong'))).toEqual([
      'A',
      'B',
      'C',
    ]);
    expect(names(block.querySelectorAll('[data-testid="fallen"] li strong'))).toEqual([
      'I',
      'J',
      'K',
    ]);
  });

  it('lists the claims in 貨到哪了 in the order of the sub-items', async () => {
    const t = await setup(MyOrderPageComponent, {
      order: order({ items: [piece('C'), piece('A'), piece('B')] }),
      products: box,
    });
    expect(names(t.el.querySelectorAll('.goods li strong'))).toEqual(['A', 'B', 'C']);
  });

  it('lists a bundle I claim nothing in', async () => {
    const t = await setup(MyOrderPageComponent, {
      order: order({ items: [], bundles: [owned], canCancel: false, payments: [] }),
    });
    expect(t.el.querySelector('app-my-bundle')).not.toBeNull();
    expect(t.el.textContent).not.toContain('這張訂單沒有商品');
  });

  it('disables 取消訂單 and says what to do first', async () => {
    const t = await setup(MyOrderPageComponent, { order: mine({ canCancel: true }) });
    expect(t.button('取消訂單')?.disabled).toBe(true);
    expect(flat(t.el.querySelector('[data-testid="locked"]'))).toBe(
      '你是第 1 套的主人。請先取消那一套，或請主辦人換主人。',
    );
  });

  it('does not tell an owner to cancel a set the server says they cannot cancel', async () => {
    const t = await setup(MyOrderPageComponent, { order: mine() });
    expect(t.button('取消訂單')?.disabled).toBe(true);
    expect(flat(t.el.querySelector('[data-testid="locked"]'))).toBe(
      '你是第 1 套的主人，現在不能取消那一套。請聯絡主辦人。',
    );
  });

  it('tells an owner whose set others claimed in that the order cannot be cancelled', async () => {
    const t = await setup(MyOrderPageComponent, { order: mine({ othersClaimed: true }) });
    expect(flat(t.el.querySelector('[data-testid="locked"]'))).toBe(
      '你是第 1 套的主人，已經有人認領，不能取消訂單。要換主人，請聯絡主辦人。',
    );
  });

  it('writes 整單結算 for a claim without a price', async () => {
    const t = await setup(MyOrderPageComponent, {
      order: mine({}, [piece('C', { price: undefined })]),
    });
    const rows = [...t.el.querySelectorAll('app-my-bundle li')];
    expect(flat(rows.find((r) => flat(r).includes('C 款')))).toContain('整單結算');
  });

  async function confirmCancel(t: Awaited<ReturnType<typeof setup>>) {
    must(t.button('取消這一套')).click();
    await t.settle();
    const confirm = [
      ...document.querySelectorAll<HTMLButtonElement>('[role="dialog"] button'),
    ].find((b) => b.textContent?.trim() === '取消這一套');
    must(confirm).click();
    await t.settle();
    await new Promise((r) => setTimeout(r, 200));
    await t.settle();
  }

  it('cancels the bundle and goes back to the list when the order went too', async () => {
    const t = await setup(MyOrderPageComponent, { order: mine({ canCancel: true }) });
    const cancel = vi.fn().mockResolvedValue({ order: undefined, cancelled: true });
    Object.assign(t.groupBuys, { cancelMyBundle: cancel });
    await confirmCancel(t);
    expect(cancel.mock.calls).toEqual([['b1']]);
    expect(t.navigate).toHaveBeenCalledWith(['/g', 'g1']);
  });

  it('shows the order as it is after cancelling one bundle of it', async () => {
    const t = await setup(MyOrderPageComponent, { order: mine({ canCancel: true }) });
    Object.assign(t.groupBuys, {
      cancelMyBundle: vi.fn().mockResolvedValue({ order: order(), cancelled: false }),
    });
    await confirmCancel(t);
    expect(t.el.querySelector('app-my-bundle')).toBeNull();
    expect(t.navigate).not.toHaveBeenCalled();
  });

  it('reads once more a minute after the deadline while unsettled', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true });
    try {
      const t = await setup(MyOrderPageComponent, {
        order: mine(),
        status: LifecycleStatus.CLOSED,
      });
      expect(flat(t.el.querySelector('app-my-bundle [data-testid="state"]'))).toBe('正在結算');
      expect(flat(t.el.querySelector('app-my-bundle [data-testid="fallen"] p'))).toBe(
        '正在結算，會歸你 3 個，NT$661',
      );
      expect(t.groupBuys.getMyGroupBuyOrder).toHaveBeenCalledTimes(1);
      await vi.advanceTimersByTimeAsync(60_000);
      expect(t.groupBuys.getMyGroupBuyOrder).toHaveBeenCalledTimes(2);
    } finally {
      vi.useRealTimers();
    }
  });
});

describe('取消訂單 while owning a bundle that is settled', () => {
  const bundle = (number: number, o: Record<string, unknown> = {}) => ({
    bundleId: `b${number}`,
    productName: '公仔',
    number,
    ...o,
  });
  const note = async (bundles: ReturnType<typeof bundle>[]) => {
    const t = await setup(MyOrderPageComponent, {
      order: order({ bundles, canCancel: false, payments: [] }),
    });
    return t.el.querySelector('[data-testid="locked"]')?.textContent?.trim();
  };

  it.each([{ settled: true }, { ordered: true }])(
    'does not tell them to cancel it (%o)',
    async (state) => {
      expect(await note([bundle(1, state)])).toBe(
        '你是套組的主人，那一套已經結算，不能取消訂單。要換主人請聯絡主辦人。',
      );
    },
  );

  it('still names the one of several that can be cancelled', async () => {
    expect(await note([bundle(1, { settled: true }), bundle(2, { canCancel: true })])).toBe(
      '你是第 2 套的主人。請先取消那一套，或請主辦人換主人。',
    );
  });
});
