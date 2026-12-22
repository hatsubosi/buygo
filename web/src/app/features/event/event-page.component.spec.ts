import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, Router, convertToParamMap, provideRouter } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { Code, ConnectError } from '@connectrpc/connect';
import { BehaviorSubject, of } from 'rxjs';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { overrideDeviceTimeZone } from '../../shared/utils/local-time';

import {
  ContactPlatform,
  ErrorDetailSchema,
  LifecycleStatus,
  OrganizerContactVisibility,
  PaymentMethod,
  PaymentRecordStatus,
  PaymentStatus,
} from '../../core/api/gen/buygo/v1/common_pb';
import {
  EventSchema,
  RegistrationSchema,
  type Registration,
} from '../../core/api/gen/buygo/v1/event_pb';
import { AuthService } from '../../core/auth/auth.service';
import { EventService } from '../../core/event/event.service';
import { QrDrawer } from './checkin-qr/checkin-qr-dialog';
import { EventPageComponent } from './event-page.component';
import { EventPayPageComponent } from './event-pay-page.component';

function must<T>(value: T | null | undefined): T {
  if (value === null || value === undefined) throw new Error('missing');
  return value;
}

// Ten days from the real today: in late December it falls in next year, and the
// page then writes the year in front (2027/01/01).
const DEADLINE = timestampFromDate(new Date(Date.now() + 10 * 24 * 60 * 60 * 1000));
/** Midnight UTC, a week from now. */
const EVENT_DAY = Math.floor((Date.now() + 7 * 24 * 3_600_000) / 86_400_000) * 86_400_000;

function event(
  o: {
    allowModification?: boolean;
    notice?: string;
    status?: LifecycleStatus;
    contacts?: OrganizerContactVisibility;
    canManage?: boolean;
    /** The event's own zone, with a start and end at 05:00Z and 09:00Z a week from now. */
    zone?: string;
  } = {},
) {
  return create(EventSchema, {
    id: 'e1',
    effectiveStatus: o.status ?? LifecycleStatus.OPEN,
    canManage: o.canManage ?? false,
    creator: { id: 'u0', displayName: '小安' },
    settings: {
      organizerContacts: o.contacts
        ? {
            visibility: o.contacts,
            contacts: [{ label: '小安', platform: ContactPlatform.LINE, handle: 'an_buygo' }],
          }
        : undefined,
      title: '12/20 桌遊聚會',
      timeZone: o.zone ?? '',
      startTime: o.zone ? timestampFromDate(new Date(EVENT_DAY + 5 * 3_600_000)) : undefined,
      endTime: o.zone ? timestampFromDate(new Date(EVENT_DAY + 9 * 3_600_000)) : undefined,
      registrationDeadline: DEADLINE,
      allowModification: o.allowModification ?? true,
      noticeText: o.notice ?? '',
      payment: { cashEnabled: true, transferEnabled: true },
    },
  });
}

const items = [
  {
    id: 'entry',
    name: '入場',
    price: 300n,
    maxParticipants: 24,
    registeredQuantity: 18,
    remaining: 6,
    allowMultiple: true,
  },
  { id: 'lunch', name: '午餐便當', price: 150n, registeredQuantity: 11, allowMultiple: true },
  {
    id: 'dice',
    name: '紀念骰子',
    price: 80n,
    maxParticipants: 10,
    registeredQuantity: 10,
    remaining: 0,
  },
];
const discounts = [{ minDistinctItems: 2, discountAmount: 50n }];

function registration(
  o: { canModify?: boolean; canCancel?: boolean; attended?: number; code?: string } = {},
): Registration {
  return create(RegistrationSchema, {
    id: 'r1',
    eventId: 'e1',
    checkinCode: o.code ?? '',
    user: { id: 'u1', displayName: '小明' },
    items: [
      {
        eventItemId: 'entry',
        itemName: '入場',
        quantity: 2,
        unitPrice: 300n,
        attendedQuantity: o.attended ?? 0,
      },
      { eventItemId: 'lunch', itemName: '午餐便當', quantity: 1, unitPrice: 150n },
    ],
    subtotal: 750n,
    discount: 50n,
    summary: { payable: 700n, confirmedAmount: 0n, difference: 700n, status: PaymentStatus.UNPAID },
    contact: { platform: ContactPlatform.LINE, handle: 'xiaoming' },
    noticeAgreedAt: timestampFromDate(new Date('2026-11-01T00:00:00Z')),
    canModify: o.canModify ?? true,
    canCancel: o.canCancel ?? true,
    payments: [
      {
        id: 'p1',
        method: PaymentMethod.TRANSFER,
        accountLast5: '40217',
        amount: 300n,
        paidAt: timestampFromDate(new Date('2026-11-08T13:30:07Z')),
        status: PaymentRecordStatus.PENDING,
      },
    ],
  });
}

async function setup<T>(
  component: new () => T,
  o: {
    reg?: Registration;
    ev?: ReturnType<typeof event>;
    signedIn?: boolean;
    query?: Record<string, string>;
    noItems?: boolean;
  } = {},
) {
  const events = {
    getEvent: vi
      .fn()
      .mockResolvedValue({ event: o.ev ?? event(), items: o.noItems ? [] : items, discounts }),
    getMyEventRegistration: vi.fn().mockResolvedValue(o.reg),
    saveMyRegistration: vi
      .fn()
      .mockResolvedValue({ registration: registration(), cancelled: false }),
    cancelRegistration: vi.fn().mockResolvedValue(undefined),
    addMyPayment: vi.fn().mockResolvedValue(registration()),
    updateMyPayment: vi.fn().mockResolvedValue(registration()),
    deleteMyPayment: vi
      .fn()
      .mockResolvedValue(create(RegistrationSchema, { ...registration(), payments: [] })),
  };
  const signedIn = o.signedIn ?? true;
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: EventService, useValue: events },
      { provide: QrDrawer, useValue: { draw: vi.fn().mockResolvedValue(undefined) } },
      {
        provide: AuthService,
        useValue: {
          whenReady: () => Promise.resolve(),
          isAuthenticated: () => signedIn,
          user: () =>
            signedIn
              ? {
                  id: 'u1',
                  defaultContact: { platform: ContactPlatform.DISCORD, handle: 'ming', note: '' },
                }
              : null,
        },
      },
      {
        provide: ActivatedRoute,
        useValue: {
          paramMap: of(convertToParamMap({ id: 'e1' })),
          queryParamMap: new BehaviorSubject(convertToParamMap(o.query ?? {})),
        },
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
  return { el, events, navigate, settle, button };
}

afterEach(() => {
  document.querySelectorAll('.cdk-overlay-container').forEach((c) => (c.innerHTML = ''));
});

describe('EventPageComponent', () => {
  it('shows a Tokyo event in Tokyo time with the suffix, and the deadline in the device time without', async () => {
    const t = await setup(EventPageComponent, { ev: event({ zone: 'Asia/Tokyo' }) });
    // 05:00Z to 09:00Z is 14:00 to 18:00 in Tokyo, on a Taipei device (default Taipei).
    expect(t.el.textContent).toMatch(/14:00–18:00（GMT\+9）/);
    expect(t.el.textContent).toMatch(/報名截止\s*(\d{4}\/)?\d\d\/\d\d（.）\d\d:\d\d(?!（GMT)/);
  });

  it('shows a Taipei event in Taipei time with the suffix on a Tokyo device', async () => {
    overrideDeviceTimeZone('Asia/Tokyo');
    const t = await setup(EventPageComponent, { ev: event({ zone: 'Asia/Taipei' }) });
    expect(t.el.textContent).toMatch(/13:00–17:00（GMT\+8）/);
    // The deadline is in the device's time, which is not the default's.
    expect(t.el.textContent).toMatch(/報名截止\s*(\d{4}\/)?\d\d\/\d\d（.）\d\d:\d\d（GMT\+9）/);
  });

  it('shows an event in the zone of the default, a Taipei one on a Taipei device, with no suffix at all', async () => {
    const t = await setup(EventPageComponent, { ev: event({ zone: 'Asia/Taipei' }) });
    expect(t.el.textContent).toMatch(/13:00–17:00/);
    expect(t.el.textContent).not.toContain('GMT');
  });

  it('registers: steppers, a checkbox for one-seat items, the estimate and the notice', async () => {
    const t = await setup(EventPageComponent, { ev: event({ notice: '活動前五天起不退費。' }) });
    expect(t.el.textContent).toContain('上限 24，已報 18');
    expect(t.el.textContent).toContain('不限，已報 11');
    // The full item cannot be chosen: the stamp stands where its checkbox would be.
    const dice = must(
      [...t.el.querySelectorAll('[data-testid="event-item"]')].find((r) =>
        r.textContent?.includes('紀念骰子'),
      ),
    );
    expect(dice.querySelector('ui-tag')?.textContent).toContain('已額滿');
    expect(dice.querySelector('input, button')).toBeNull();
    expect(t.el.querySelector('ui-sheet .note')?.textContent).toBe('選 2 個項目折 NT$50');
    // The profile's default contact is filled in.
    expect(must(t.el.querySelector<HTMLInputElement>('[data-field="handle"]')).value).toBe('ming');
    expect(must(t.button('報名')).disabled).toBe(true);

    must(t.button('增加 入場')).click();
    must(t.button('增加 午餐便當')).click();
    await t.settle();
    expect(t.el.querySelector('[data-testid="discount-hint"]')?.textContent).toContain(
      '已選 2 個項目，折 NT$50（估計）',
    );
    expect(t.el.querySelector('[data-testid="payable"]')?.textContent).toContain('NT$400');
    expect(t.el.textContent).toContain('應付金額（估計）');
    // The summary beside the items: a line an item, the discount, what to pay and the button.
    const side = must(t.el.querySelector('ui-summary[aria-label="報名摘要"]'));
    expect(side.querySelector('h2')?.textContent).toBe('你選了 2 個項目');
    const lines = [...side.querySelectorAll('ui-summary-line')].map((l) =>
      l.textContent?.replace(/\s+/g, ' ').trim(),
    );
    expect(lines).toEqual([
      '入場 ×1300',
      '午餐便當 ×1150',
      '多項目優惠-50',
      '應付金額（估計）NT$400',
    ]);
    expect(side.querySelector('button')?.textContent?.trim()).toBe('報名');
    // The bar of a phone: how many items and the discount in one line, the amount, the button.
    const bar = must(t.el.querySelector('footer'));
    expect(bar.querySelector('[data-testid="bar-line"]')?.textContent).toBe(
      '2 個項目，已折 NT$50，估計',
    );
    expect(bar.querySelector('[data-testid="payable"]')?.textContent).toBe('NT$400');
    expect(bar.querySelector('button')?.textContent?.trim()).toBe('報名');
    // The notice must be agreed first.
    expect(must(t.button('報名')).disabled).toBe(true);
    const agree = [...t.el.querySelectorAll<HTMLInputElement>('ui-choice input')].at(-1);
    must(agree).click();
    await t.settle();
    // From now on the server has the registration.
    t.events.getMyEventRegistration.mockResolvedValue(registration());
    must(t.button('報名')).click();
    await t.settle();
    expect(t.events.saveMyRegistration).toHaveBeenCalledWith(
      expect.objectContaining({
        eventId: 'e1',
        items: [
          expect.objectContaining({ eventItemId: 'entry', quantity: 1 }),
          expect.objectContaining({ eventItemId: 'lunch', quantity: 1 }),
        ],
        contact: expect.objectContaining({ platform: ContactPlatform.DISCORD, handle: 'ming' }),
        noticeAgreed: true,
      }),
    );
    // Now the saved registration shows, with the server's amounts.
    expect(t.el.querySelector('[data-testid="registered"]')?.textContent).toContain('應付 NT$700');
  });

  it('stops a typed number of seats at 100,000', async () => {
    const t = await setup(EventPageComponent, { ev: event() });
    const seats = must(t.el.querySelector<HTMLInputElement>('input[aria-label="午餐便當 名額數"]'));
    seats.value = '150000';
    seats.dispatchEvent(new Event('change'));
    await t.settle();
    expect(seats.value).toBe('100000');
    expect(must(t.button('增加 午餐便當')).disabled).toBe(true);
  });

  it('says when the event has no items yet', async () => {
    const { el } = await setup(EventPageComponent, { noItems: true });
    expect(el.querySelector('ul[aria-label="報名項目"]')?.textContent).toContain(
      '這個活動還沒有項目',
    );
  });

  it('asks for a contact before sending', async () => {
    const t = await setup(EventPageComponent);
    const handle = must(t.el.querySelector<HTMLInputElement>('[data-field="handle"]'));
    handle.value = '';
    handle.dispatchEvent(new Event('input'));
    must(t.button('增加 入場')).click();
    await t.settle();
    // From now on the server has the registration.
    t.events.getMyEventRegistration.mockResolvedValue(registration());
    must(t.button('報名')).click();
    await t.settle();
    expect(t.el.textContent).toContain('請填寫 ID');
    expect(t.events.saveMyRegistration).not.toHaveBeenCalled();
  });

  it('edits a registration: floors at the seats arrived, saves changes, cancels', async () => {
    const t = await setup(EventPageComponent, { reg: registration({ attended: 1 }) });
    must(t.button('修改報名')).click();
    await t.settle();
    expect(must(t.button('儲存修改')).disabled).toBe(true);
    must(t.button('減少 入場')).click();
    await t.settle();
    // One seat arrived: minus stops at 1.
    expect(must(t.button('減少 入場')).disabled).toBe(true);
    expect(must(t.button('儲存修改')).disabled).toBe(false);
    must(t.button('儲存修改')).click();
    await t.settle();
    expect(t.events.saveMyRegistration).toHaveBeenCalledWith(
      expect.objectContaining({ noticeAgreed: false }),
    );
    // Saved: back to the registration.
    expect(t.el.querySelector('footer')).toBeNull();

    must(t.button('取消報名')).click();
    await t.settle();
    const confirm = [
      ...document.querySelectorAll<HTMLButtonElement>('.cdk-overlay-container button'),
    ].find((b) => b.textContent?.trim() === '取消報名');
    must(confirm).click();
    await t.settle();
    expect(t.events.cancelRegistration).toHaveBeenCalledWith('r1');
  });

  it('shows what was registered first; 修改報名 opens the form and 取消 throws its changes away', async () => {
    const t = await setup(EventPageComponent, { reg: registration() });
    // Only the items held, as counts; the contact on one line; no form.
    expect(t.el.querySelectorAll('[data-testid="event-item"]')).toHaveLength(2);
    expect(t.el.textContent).toContain('×2');
    expect(t.el.textContent).toContain('LINE · xiaoming');
    expect(t.button('增加 入場')).toBeUndefined();
    expect(t.el.querySelector('form')).toBeNull();
    expect(t.el.querySelector('footer')).toBeNull();

    must(t.button('修改報名')).click();
    await t.settle();
    expect(t.el.querySelectorAll('[data-testid="event-item"]')).toHaveLength(3);
    // Payments and 取消報名 wait until the form is done with.
    expect(t.el.querySelector('[data-testid="registered"]')).toBeNull();
    expect(t.el.querySelector('[data-testid="payment"]')).toBeNull();
    expect(t.button('取消報名')).toBeUndefined();
    // The contact stays one line until asked for.
    expect(t.el.querySelector('[data-field="handle"]')).toBeNull();
    must(t.button('修改聯絡方式')).click();
    await t.settle();
    expect(must(t.el.querySelector<HTMLInputElement>('[data-field="handle"]')).value).toBe(
      'xiaoming',
    );
    must(t.button('增加 入場')).click();
    await t.settle();

    must(t.button('取消修改')).click();
    await t.settle();
    expect(t.events.saveMyRegistration).not.toHaveBeenCalled();
    expect(t.el.querySelector('footer')).toBeNull();
    expect(t.el.textContent).toContain('×2');
    expect(t.el.textContent).not.toContain('×3');
    must(t.button('修改報名')).click();
    await t.settle();
    expect(must(t.button('儲存修改')).disabled).toBe(true);
    expect(t.el.querySelector('[data-field="handle"]')).toBeNull();
  });

  it('says why 取消報名 is missing while 修改報名 is there', async () => {
    const t = await setup(EventPageComponent, {
      reg: registration({ canCancel: false, attended: 1 }),
    });
    expect(t.button('修改報名')).toBeDefined();
    expect(t.button('取消報名')).toBeUndefined();
    expect(t.el.querySelector('[role="note"]')?.textContent).toContain(
      '已經有人到場，不能自己取消報名',
    );
  });

  it('shows the member their 報到 QR, holding the check-in link', async () => {
    const t = await setup(EventPageComponent, { reg: registration({ code: 'code-9' }) });
    must(t.button('報到 QR')).click();
    await t.settle();
    const qr = must(document.querySelector('.cdk-overlay-container [data-testid="checkin-qr"]'));
    expect(qr.getAttribute('data-checkin-url')).toBe(`${location.origin}/checkin/code-9`);
    expect(qr.closest('.cdk-overlay-container')?.textContent).toContain('小明');
  });

  it('has no 報到 QR without a check-in code', async () => {
    const t = await setup(EventPageComponent, { reg: registration() });
    expect(t.button('報到 QR')).toBeUndefined();
  });

  it('explains BELOW_ATTENDED as the page must', async () => {
    const t = await setup(EventPageComponent, { reg: registration() });
    const err = new ConnectError('', Code.FailedPrecondition, undefined, [
      { desc: ErrorDetailSchema, value: { reason: 'BELOW_ATTENDED' } },
    ]);
    t.events.saveMyRegistration.mockRejectedValueOnce(err);
    must(t.button('修改報名')).click();
    await t.settle();
    must(t.button('減少 入場')).click();
    await t.settle();
    must(t.button('儲存修改')).click();
    await t.settle();
    expect(t.el.querySelector('[role="alert"]')?.textContent).toContain(
      '已經有人到場，這個項目不能減到比已到的少，也不能取消報名',
    );
  });

  it('locks a registration that cannot be changed: counts only, no controls, no bar', async () => {
    const t = await setup(EventPageComponent, {
      reg: registration({ canModify: false, canCancel: false }),
      ev: event({ allowModification: false }),
    });
    expect(t.el.querySelector('[role="note"]')?.textContent).toBe(
      '主辦人不開放自行修改或取消報名；要調整請聯絡主辦人（小安）。',
    );
    expect(t.button('修改報名')).toBeUndefined();
    expect(t.el.textContent).toContain('×2');
    expect(t.button('增加 入場')).toBeUndefined();
    expect(t.button('取消報名')).toBeUndefined();
    expect(t.el.querySelector('footer')).toBeNull();
    expect(t.el.querySelector('[data-field="handle"]')).toBeNull();
    expect(t.el.textContent).toContain('LINE · xiaoming');
    expect(t.el.querySelectorAll('[data-testid="event-item"]')).toHaveLength(2);
  });

  it('deletes a pending payment record', async () => {
    const t = await setup(EventPageComponent, { reg: registration() });
    must(t.button('刪除 轉帳 · 後五碼 40217 NT$300')).click();
    await t.settle();
    const confirm = [
      ...document.querySelectorAll<HTMLButtonElement>('.cdk-overlay-container button'),
    ].find((b) => b.textContent?.trim() === '刪除');
    must(confirm).click();
    await t.settle();
    expect(t.events.deleteMyPayment).toHaveBeenCalledWith('p1');
  });

  it('sends a guest to sign in, and tells newcomers when it is closed', async () => {
    const t = await setup(EventPageComponent, { signedIn: false });
    expect(t.button('增加 入場')).toBeUndefined();
    must(t.button('登入後報名')).click();
    expect(t.navigate).toHaveBeenCalledWith(['/login'], { queryParams: { redirect: '/e/e1' } });
  });

  it('tells a newcomer registration is closed', async () => {
    const t = await setup(EventPageComponent, { ev: event({ status: LifecycleStatus.CLOSED }) });
    expect(t.el.textContent).toContain('報名已截止');
    expect(t.el.querySelector('footer')).toBeNull();
  });
});

describe('EventPayPageComponent', () => {
  it('says there is no payment method instead of a form nobody can send', async () => {
    const ev = event();
    if (ev.settings?.payment) {
      ev.settings.payment.cashEnabled = false;
      ev.settings.payment.transferEnabled = false;
    }
    const t = await setup(EventPayPageComponent, { reg: registration(), ev });
    expect(t.el.querySelector('form')).toBeNull();
    expect(t.el.querySelector('ui-empty')?.textContent).toContain(
      '這個活動還沒有設定付款方式，請聯絡主辦人',
    );
    const back = must(t.el.querySelector('ui-empty a'));
    expect(back.textContent?.trim()).toBe('回到活動頁');
    expect(back.getAttribute('href')).toBe('/e/e1');
    expect(t.button('送出，等待確認')).toBeUndefined();
    expect(t.events.addMyPayment).not.toHaveBeenCalled();
  });

  it('reports a payment on the registration and goes back to the event', async () => {
    const t = await setup(EventPayPageComponent, { reg: registration() });
    expect(t.el.textContent).toContain('目前應補 NT$700');
    must(t.button('送出，等待確認')).click();
    await t.settle();
    expect(t.events.addMyPayment).toHaveBeenCalledWith(
      'r1',
      expect.objectContaining({ amount: 700n, accountLast5: '40217' }),
    );
    expect(t.navigate).toHaveBeenCalledWith(['/e', 'e1']);
  });

  it('changes a pending record', async () => {
    const t = await setup(EventPayPageComponent, { reg: registration(), query: { edit: 'p1' } });
    must(t.button('儲存修改')).click();
    await t.settle();
    expect(t.events.updateMyPayment).toHaveBeenCalledWith(
      'p1',
      expect.objectContaining({
        amount: 300n,
        paidAt: new Date('2026-11-08T13:30:07Z'),
      }),
    );
  });
});

describe('the organizer contacts on the event page (EV-05)', () => {
  const contactsOn = (el: HTMLElement) =>
    el.querySelector('[data-testid="organizer-contacts"]')?.textContent?.replace(/\s+/g, ' ');

  it('shows them to a guest when they are set to everyone', async () => {
    const t = await setup(EventPageComponent, {
      signedIn: false,
      ev: event({ contacts: OrganizerContactVisibility.EVERYONE }),
    });
    expect(contactsOn(t.el)).toContain('主辦人聯絡方式');
    expect(contactsOn(t.el)).toContain('小安 LINE · an_buygo');
  });

  it('shows participants-only contacts to someone who registered', async () => {
    const t = await setup(EventPageComponent, {
      reg: registration(),
      ev: event({ contacts: OrganizerContactVisibility.PARTICIPANTS }),
    });
    expect(contactsOn(t.el)).toContain('小安 LINE · an_buygo');
  });

  it('does not show participants-only contacts to a manager who has not registered', async () => {
    // The server sends managers every contact; here they are not the participants.
    const t = await setup(EventPageComponent, {
      ev: event({ contacts: OrganizerContactVisibility.PARTICIPANTS, canManage: true }),
    });
    expect(contactsOn(t.el)).toBeUndefined();
    expect(t.el.textContent).not.toContain('an_buygo');
  });

  it('shows everyone-contacts to a manager who has not registered', async () => {
    const t = await setup(EventPageComponent, {
      ev: event({ contacts: OrganizerContactVisibility.EVERYONE, canManage: true }),
    });
    expect(contactsOn(t.el)).toContain('小安 LINE · an_buygo');
  });

  it('shows nothing when there are none', async () => {
    const t = await setup(EventPageComponent, { reg: registration() });
    expect(contactsOn(t.el)).toBeUndefined();
    expect(t.el.textContent).not.toContain('主辦人聯絡方式');
  });
});
