import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { Code, ConnectError } from '@connectrpc/connect';
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  ContactPlatform,
  ContactSchema,
  LifecycleStatus,
  PaymentRecordStatus,
  PaymentSchema,
  PaymentStatus,
  PaymentSummarySchema,
  UserRefSchema,
} from '../../core/api/gen/buygo/v1/common_pb';
import {
  EventSchema,
  RegistrationItemSchema,
  RegistrationSchema,
  type Registration,
} from '../../core/api/gen/buygo/v1/event_pb';
import { AuthService } from '../../core/auth/auth.service';
import { EventService } from '../../core/event/event.service';
import { STALE_TEXT } from '../manage/event/registrations/registrations-page.component';
import { CHECKIN_NOT_FOUND_TEXT, CheckinPageComponent } from './checkin-page.component';

/** The value, or a failed test when it is missing. */
function must<T>(value: T | null | undefined): T {
  if (value === null || value === undefined) throw new Error('missing');
  return value;
}

function registration(
  o: { arrived?: boolean; owes?: boolean; pending?: boolean } = {},
): Registration {
  return create(RegistrationSchema, {
    id: 'r1',
    eventId: 'e1',
    eventTitle: '12/20 桌遊聚會',
    user: create(UserRefSchema, { id: 'u1', displayName: 'Mia' }),
    contact: create(ContactSchema, {
      platform: ContactPlatform.DISCORD,
      handle: 'mia#2231',
      note: '便當要素食',
    }),
    items: [
      create(RegistrationItemSchema, {
        eventItemId: 'i1',
        itemName: '入場',
        quantity: 1,
        attendedQuantity: o.arrived ? 1 : 0,
        attendedAt: o.arrived ? timestampFromDate(new Date('2026-12-20T06:02:00Z')) : undefined,
        attendedBy: o.arrived ? create(UserRefSchema, { displayName: '小安' }) : undefined,
      }),
      create(RegistrationItemSchema, { eventItemId: 'i2', itemName: '午餐便當', quantity: 1 }),
    ],
    summary: create(PaymentSummarySchema, {
      payable: 450n,
      confirmedAmount: o.owes === false ? 450n : 0n,
      difference: o.owes === false ? 0n : 450n,
      status: o.owes === false ? PaymentStatus.PAID : PaymentStatus.UNPAID,
      pendingAmount: o.pending ? 180n : 0n,
    }),
    payments: o.pending ? [create(PaymentSchema, { status: PaymentRecordStatus.PENDING })] : [],
  });
}

interface Options {
  lookup?: ReturnType<typeof vi.fn>;
  setAttendance?: ReturnType<typeof vi.fn>;
  status?: LifecycleStatus;
  managesAnything?: boolean;
}

async function setup(o: Options = {}) {
  const registrationByCheckinCode =
    o.lookup ?? vi.fn().mockResolvedValue(registration({ arrived: true }));
  const getEvent = vi.fn().mockResolvedValue({
    event: create(EventSchema, {
      id: 'e1',
      effectiveStatus: o.status ?? LifecycleStatus.OPEN,
      settings: {
        title: '12/20 桌遊聚會',
        // Members may pay either way; a transfer is what their own form starts on.
        payment: { transferEnabled: true, cashEnabled: true },
      },
    }),
    items: [],
    discounts: [],
  });
  const setAttendance = o.setAttendance ?? vi.fn();
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      {
        provide: EventService,
        useValue: { registrationByCheckinCode, getEvent, setAttendance },
      },
      {
        provide: AuthService,
        useValue: { user: () => ({ managesAnything: o.managesAnything ?? true }) },
      },
      {
        provide: ActivatedRoute,
        useValue: { snapshot: { paramMap: convertToParamMap({ code: 'code-1' }) } },
      },
    ],
  });
  const fixture = TestBed.createComponent(CheckinPageComponent);
  // load() and attend() await more than one call: let every pending promise settle.
  const settle = async () => {
    fixture.detectChanges();
    await new Promise((resolve) => setTimeout(resolve));
    await fixture.whenStable();
    fixture.detectChanges();
  };
  await settle();
  const el = fixture.nativeElement as HTMLElement;
  return { el, settle, registrationByCheckinCode, getEvent, setAttendance };
}

function button(el: HTMLElement, name: string): HTMLButtonElement {
  return must(
    [...el.querySelectorAll<HTMLButtonElement>('button')].find(
      (b) => (b.getAttribute('aria-label') ?? b.textContent?.trim()) === name,
    ),
  );
}

describe('CheckinPageComponent', () => {
  afterEach(() => {
    document.querySelectorAll('.cdk-overlay-container').forEach((c) => c.replaceChildren());
  });

  it('looks the code up and shows who it is, the attendance and the money', async () => {
    const { el, registrationByCheckinCode, getEvent } = await setup();
    expect(registrationByCheckinCode).toHaveBeenCalledWith('code-1');
    expect(getEvent).toHaveBeenCalledWith('e1');
    expect(el.querySelector('h1')?.textContent).toBe('Mia');
    expect(el.textContent).toContain('Discord · mia#2231');
    expect(el.textContent).toContain('12/20 桌遊聚會');
    expect(el.querySelector('[data-testid="last-recorded"]')?.textContent?.trim()).toBe(
      '最後登記 14:02 · 小安',
    );
    const pay = must(el.querySelector('[data-testid="checkin-pay"]'));
    expect(pay.textContent).toContain('尚未付款');
    expect(pay.textContent).toMatch(/應補\s*NT\$450/);
    // 應補 is the summary's total, on the warn ground; no pending record, no tag.
    const balance = must(pay.querySelector('[data-testid="checkin-balance"]'));
    expect(balance.classList.contains('is-sum')).toBe(true);
    expect(balance.classList.contains('is-warn')).toBe(true);
    expect(balance.textContent).toMatch(/應補\s*NT\$450/);
    expect(pay.querySelector('[data-testid="checkin-pending"]')).toBeNull();
    expect(el.textContent).toContain('便當要素食');
    const back = must(el.querySelector<HTMLAnchorElement>('ui-page-header a'));
    expect(back.textContent?.trim()).toBe('報名與出席');
    expect(back.getAttribute('href')).toBe('/manage/e/e1/registrations');
    expect(button(el, 'Mia 全部到齊')).toBeTruthy();
  });

  it('names a walk-in by the typed name, or 現場報名 once cleared', async () => {
    for (const [walkInName, shown] of [
      ['小安', '小安'],
      ['', '現場報名'],
    ]) {
      TestBed.resetTestingModule();
      const r = registration();
      r.user = undefined;
      r.walkIn = true;
      r.walkInName = walkInName;
      const { el } = await setup({ lookup: vi.fn().mockResolvedValue(r) });
      expect(el.querySelector('h1')?.textContent).toBe(shown);
      expect(button(el, `${shown} 全部到齊`)).toBeTruthy();
    }
  });

  it('shows pending payments as a warn tag, and 應退 in plain colour', async () => {
    const owing = await setup({
      lookup: vi.fn().mockResolvedValue(registration({ pending: true })),
    });
    const tag = must(owing.el.querySelector('[data-testid="checkin-pending"]'));
    expect(tag.tagName).toBe('UI-TAG');
    expect(tag.classList.contains('tone-warn')).toBe(true);
    expect(tag.textContent?.trim()).toBe('1 筆 · NT$180');
    TestBed.resetTestingModule();
    const refund = registration({ owes: false });
    refund.summary = create(PaymentSummarySchema, { payable: 450n, difference: -50n });
    const over = await setup({ lookup: vi.fn().mockResolvedValue(refund) });
    const balance = must(over.el.querySelector('[data-testid="checkin-balance"]'));
    expect(balance.textContent).toMatch(/應退\s*NT\$50/);
    expect(balance.classList.contains('is-warn')).toBe(false);
  });

  it('says the same thing for an unknown code and for someone who does not run the event', async () => {
    const { el } = await setup({
      lookup: vi.fn().mockRejectedValue(new ConnectError('找不到這筆報名', Code.NotFound)),
    });
    expect(el.textContent).toContain(CHECKIN_NOT_FOUND_TEXT);
    expect(el.querySelector('h1')).toBeNull();
  });

  it.each([
    [true, '我經營的', '/manage'],
    [false, '首頁', '/'],
  ])(
    'leads back from an unknown code (manages something: %s) to %s',
    async (manages, label, to) => {
      const { el } = await setup({
        lookup: vi.fn().mockRejectedValue(new ConnectError('x', Code.NotFound)),
        managesAnything: manages,
      });
      const back = must(el.querySelector('ui-page-header a'));
      expect(back.textContent).toContain(label);
      expect(back.getAttribute('href')).toBe(to);
    },
  );

  it('records 全部到齊, stays on the page and updates the last record', async () => {
    const after = registration({ arrived: true });
    after.items[1].attendedQuantity = 1;
    after.items[1].attendedAt = timestampFromDate(new Date('2026-12-20T06:30:00Z'));
    after.items[1].attendedBy = create(UserRefSchema, { displayName: '阿華' });
    const setAttendance = vi.fn().mockResolvedValue(after);
    const { el, settle } = await setup({ setAttendance });
    button(el, 'Mia 全部到齊').click();
    await settle();
    expect(setAttendance).toHaveBeenCalledTimes(1);
    expect(setAttendance.mock.calls[0][0]).toBe('r1');
    expect(el.querySelector('[data-testid="last-recorded"]')?.textContent?.trim()).toBe(
      '最後登記 14:30 · 阿華',
    );
    expect(el.textContent).toContain('已到齊');
  });

  it('reads the registration again when someone else changed it first', async () => {
    const lookup = vi
      .fn()
      .mockResolvedValueOnce(registration())
      .mockResolvedValueOnce(registration({ arrived: true }));
    const setAttendance = vi.fn().mockRejectedValue(new ConnectError('changed', Code.Aborted));
    const { el, settle } = await setup({ lookup, setAttendance });
    expect(el.querySelector('[data-testid="last-recorded"]')).toBeNull();
    button(el, 'Mia 全部到齊').click();
    await settle();
    expect(lookup).toHaveBeenCalledTimes(2);
    expect(el.querySelector('[role="alert"]')?.textContent).toContain(STALE_TEXT);
    expect(el.querySelector('[data-testid="last-recorded"]')?.textContent).toContain('14:02');
  });

  it('offers 記一筆現場收款 only while something is owed', async () => {
    const owing = await setup();
    expect(button(owing.el, '記一筆現場收款').disabled).toBe(false);
    TestBed.resetTestingModule();
    const paid = await setup({
      lookup: vi.fn().mockResolvedValue(registration({ owes: false })),
    });
    expect(paid.el.textContent).not.toContain('記一筆現場收款');
    expect(paid.el.textContent).toContain('已付清');
  });

  it('opens the proxy payment dialog for a cash payment at the door', async () => {
    const { el, settle } = await setup();
    button(el, '記一筆現場收款').click();
    await settle();
    const overlay = document.querySelector('.cdk-overlay-container');
    expect(overlay?.textContent).toContain('記一筆收款');
    // Cash, though the event takes transfers too.
    const method = overlay?.querySelector<HTMLSelectElement>('[data-testid="pay-method"]');
    expect(method?.selectedOptions[0]?.textContent?.trim()).toBe('現金');
    expect(overlay?.textContent).not.toContain('帳號後五碼');
  });

  it('locks attendance on an archived event but keeps the payment open', async () => {
    const { el } = await setup({ status: LifecycleStatus.ARCHIVED });
    expect(el.textContent).toContain('活動已封存，出席紀錄不能再改');
    expect(button(el, 'Mia 全部到齊').disabled).toBe(true);
    expect(button(el, '記一筆現場收款').disabled).toBe(false);
  });

  it('opens the proxy payment dialog on an archived event too', async () => {
    const { el, settle } = await setup({ status: LifecycleStatus.ARCHIVED });
    button(el, '記一筆現場收款').click();
    await settle();
    const overlay = document.querySelector('.cdk-overlay-container');
    expect(overlay?.textContent).toContain('記一筆收款');
    const method = overlay?.querySelector<HTMLSelectElement>('[data-testid="pay-method"]');
    expect(method?.selectedOptions[0]?.textContent?.trim()).toBe('現金');
  });

  it('has a way back while loading and after a failure', async () => {
    const lookup = vi
      .fn()
      .mockRejectedValueOnce(new ConnectError('x', Code.Internal))
      .mockResolvedValue(registration({ arrived: true }));
    const { el, settle } = await setup({ lookup });
    const back = () => el.querySelector('ui-page-header a');
    expect(back()?.getAttribute('href')).toBe('/manage');
    button(el, '再試一次').click();
    await settle();
    expect(back()?.getAttribute('href')).toBe('/manage/e/e1/registrations');
  });
});
