import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { Code, ConnectError } from '@connectrpc/connect';
import { NEVER } from 'rxjs';
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  LifecycleStatus,
  PaymentMethod,
  PaymentRecordStatus,
  PaymentStatus,
  PaymentTotalsSchema,
} from '../../../../core/api/gen/buygo/v1/common_pb';
import {
  EventSchema,
  ListEventRegistrationsResponseSchema,
  RegistrationSchema,
  type Registration,
} from '../../../../core/api/gen/buygo/v1/event_pb';
import { EventService } from '../../../../core/event/event.service';
import { Busy } from '../../../../core/layout/busy';
import { PaymentDecisionDialogComponent } from '../../group-buy/orders/payment-decision-dialog';
import { PAYMENT_SEARCH_DELAY_MS } from '../../group-buy/payments/payments-view';
import { EventFrameState } from '../event-frame.state';
import { UiDialog } from '../../../../shared/ui/dialog/dialog.service';
import { UiToastService } from '../../../../shared/ui/toast/toast.service';
import { EventPaymentsPageComponent } from './event-payments-page.component';

const reg = (id: string, name: string, status = PaymentRecordStatus.PENDING): Registration =>
  create(RegistrationSchema, {
    id,
    user: { id: `u-${id}`, displayName: name },
    payments: [
      {
        id: `${id}-p`,
        status,
        amount: 400n,
        method: PaymentMethod.TRANSFER,
        accountLast5: '12345',
      },
    ],
    summary: { payable: 400n, difference: 400n, status: PaymentStatus.UNPAID },
  });

const res = (regs = [reg('r1', 'Mia'), reg('r2', 'Kai')], counts = {}) =>
  create(ListEventRegistrationsResponseSchema, {
    registrations: regs,
    pageInfo: { total: regs.length },
    totalCount: 11,
    notFullyPaidCount: 5,
    paymentPendingCount: 2,
    overpaidCount: 1,
    ...counts,
  });

async function setup(status = LifecycleStatus.OPEN, counts = {}, event = {}) {
  const events = {
    listRegistrations: vi.fn().mockResolvedValue(res(undefined, counts)),
    confirmPayment: vi.fn().mockResolvedValue(reg('r1', 'Mia', PaymentRecordStatus.CONFIRMED)),
    rejectPayment: vi.fn(),
    remindUnpaid: vi.fn().mockResolvedValue(2),
  };
  const frame = {
    reopen: vi.fn(),
    event: signal(create(EventSchema, { id: 'e1', effectiveStatus: status, ...event })),
    refresh: vi.fn().mockResolvedValue(undefined),
  };
  TestBed.configureTestingModule({
    providers: [
      provideRouter([]),
      { provide: EventService, useValue: events },
      { provide: EventFrameState, useValue: frame },
      {
        provide: ActivatedRoute,
        useValue: { snapshot: { pathFromRoot: [{ paramMap: convertToParamMap({ id: 'e1' }) }] } },
      },
    ],
  });
  const fixture = TestBed.createComponent(EventPaymentsPageComponent);
  const el = fixture.nativeElement as HTMLElement;
  const settle = async () => {
    fixture.detectChanges();
    await fixture.whenStable();
    await new Promise((r) => setTimeout(r));
    fixture.detectChanges();
  };
  await settle();
  return { el, events, fixture, frame, settle };
}

const text = (n: Element | null | undefined) => n?.textContent?.replace(/\s+/g, ' ').trim() ?? '';

afterEach(() => {
  document.querySelectorAll('.cdk-overlay-container > *').forEach((n) => n.remove());
});

describe('EventPaymentsPageComponent', () => {
  it('starts at 待確認 and counts each chip from the response', async () => {
    const { el, events } = await setup();
    expect(events.listRegistrations).toHaveBeenCalledWith('e1', {
      paymentPendingOnly: true,
      offset: 0,
    });
    const chips = Array.from(
      el.querySelectorAll<HTMLButtonElement>('[role="group"][aria-label="篩選付款"] button'),
    ).map(text);
    expect(chips).toEqual(['全部 11', '待確認 2', '未付清 5', '應退 1']);
    expect(el.querySelector('[role="group"] button[aria-pressed="true"]')?.textContent).toContain(
      '待確認',
    );
    expect(el.querySelectorAll('[data-order]')).toHaveLength(2);
  });

  it('opens on 全部 when no payment waits, and searches within the chosen filter', async () => {
    const { el, events, settle } = await setup(LifecycleStatus.OPEN, { paymentPendingCount: 0 });
    expect(events.listRegistrations).toHaveBeenCalledTimes(2);
    expect(events.listRegistrations).toHaveBeenLastCalledWith('e1', { offset: 0 });
    expect(el.querySelector('[role="group"] button[aria-pressed="true"]')?.textContent).toContain(
      '全部',
    );
    const box = el.querySelector('input[type="search"]') as HTMLInputElement;
    box.value = ' kai ';
    box.dispatchEvent(new Event('input'));
    await settle();
    expect(events.listRegistrations).toHaveBeenCalledTimes(2);
    await new Promise((r) => setTimeout(r, PAYMENT_SEARCH_DELAY_MS + 20));
    await settle();
    expect(events.listRegistrations).toHaveBeenLastCalledWith('e1', { query: 'kai', offset: 0 });
  });

  it('keeps the cards on screen while another chip is read, as a read-again and not a first load', async () => {
    // On the class, so the first read is watched too.
    const reread = vi.spyOn(Busy.prototype, 'reread');
    const { el, events, fixture, settle } = await setup();
    // The first read had nothing on screen: it is not a read-again.
    expect(reread).not.toHaveBeenCalled();
    let answer!: (value: ReturnType<typeof res>) => void;
    events.listRegistrations.mockReturnValue(new Promise((resolve) => (answer = resolve)));
    Array.from(
      el.querySelectorAll<HTMLButtonElement>('[role="group"][aria-label="篩選付款"] button'),
    )[0].click();
    fixture.detectChanges();
    expect(reread).toHaveBeenCalledTimes(1);
    expect(el.querySelector('ui-skeleton')).toBeNull();
    expect(el.querySelector('[data-testid="payment-cards"]')?.closest('.ui-reread')).not.toBeNull();
    answer(res());
    await settle();
    reread.mockRestore();
  });

  it('asks for the flag of the chosen chip', async () => {
    const { el, events, settle } = await setup();
    Array.from(
      el.querySelectorAll<HTMLButtonElement>('[role="group"][aria-label="篩選付款"] button'),
    )[3].click();
    await settle();
    expect(events.listRegistrations).toHaveBeenLastCalledWith('e1', {
      overpaidOnly: true,
      offset: 0,
    });
  });

  it('confirms with the amount on screen and refreshes the tab count', async () => {
    const { el, events, frame, settle } = await setup();
    const confirm = Array.from(el.querySelectorAll<HTMLButtonElement>('button')).find(
      (b) => b.textContent?.trim() === '確認',
    );
    confirm?.click();
    await settle();
    expect(events.confirmPayment).toHaveBeenCalledWith('r1-p', 400n);
    expect(frame.refresh).toHaveBeenCalled();
    // The chips are read again with one row.
    expect(events.listRegistrations).toHaveBeenLastCalledWith('e1', { limit: 1 });
  });

  describe('the 收款 block', () => {
    const totals = (extra = {}) =>
      create(PaymentTotalsSchema, {
        pendingCount: 2,
        pendingAmount: 800n,
        confirmedAmount: 0n,
        unpaidCount: 2,
        unpaidAmount: 800n,
        payableTotal: 800n,
        ...extra,
      });
    const lines = (el: HTMLElement) =>
      Array.from(el.querySelectorAll('[data-testid="payment-totals"] ui-summary-line')).map(text);

    it('is absent when the response has no totals', async () => {
      const { el } = await setup();
      expect(el.querySelector('[data-testid="payment-totals"]')).toBeNull();
    });

    it('shows the totals of the response and changes after a confirm', async () => {
      const { el, events, settle } = await setup(LifecycleStatus.OPEN, {
        paymentTotals: totals(),
      });
      expect(el.querySelector('[data-testid="payment-totals"]')?.getAttribute('aria-label')).toBe(
        '這個活動的收款',
      );
      expect(lines(el)).toEqual([
        '待確認 2 筆NT$800',
        '已確認NT$0',
        '未付清 2 人NT$800',
        '應付合計NT$800',
      ]);
      events.listRegistrations.mockResolvedValue(
        res(undefined, {
          paymentTotals: totals({
            pendingCount: 1,
            pendingAmount: 400n,
            confirmedAmount: 400n,
            unpaidCount: 1,
            unpaidAmount: 400n,
          }),
        }),
      );
      Array.from(el.querySelectorAll<HTMLButtonElement>('button'))
        .find((b) => b.textContent?.trim() === '確認')
        ?.click();
      await settle();
      expect(lines(el)).toEqual([
        '待確認 1 筆NT$400',
        '已確認NT$400',
        '未付清 1 人NT$400',
        '應付合計NT$800',
      ]);
    });
  });

  it('shows the reason on the card when confirming fails', async () => {
    const { el, events, settle } = await setup();
    events.confirmPayment.mockRejectedValue(new ConnectError('x', Code.FailedPrecondition));
    Array.from(el.querySelectorAll<HTMLButtonElement>('button'))
      .find((b) => b.textContent?.trim() === '確認')
      ?.click();
    await settle();
    expect(el.querySelector('[data-order="r1"] [role="alert"]')).not.toBeNull();
  });

  it('opens the reason for a rejection as a sheet on phones', async () => {
    const { el } = await setup();
    const open = vi
      .spyOn(TestBed.inject(UiDialog), 'open')
      .mockReturnValue({ closed: NEVER } as never);
    Array.from(el.querySelectorAll<HTMLButtonElement>('button'))
      .find((b) => text(b) === '退回')
      ?.click();
    expect(open).toHaveBeenCalledExactlyOnceWith(
      PaymentDecisionDialogComponent,
      expect.objectContaining({ sheetOnPhone: true }),
    );
  });

  // PY-14: an archived event's payments are still decided on.
  it('confirms on an archived event too', async () => {
    const { el, events, settle } = await setup(LifecycleStatus.ARCHIVED);
    expect(text(el)).not.toContain('只能查看');
    const decide = (name: string) =>
      Array.from(el.querySelectorAll<HTMLButtonElement>('button')).find(
        (b) => b.textContent?.trim() === name,
      );
    expect(decide('退回')?.disabled).toBe(false);
    expect(decide('確認')?.disabled).toBe(false);
    decide('確認')?.click();
    await settle();
    expect(events.confirmPayment).toHaveBeenCalledWith('r1-p', 400n);
  });

  it('shows no numbers when the list cannot be read, and reads the head again on retry', async () => {
    const { el, events, frame, settle } = await setup();
    events.listRegistrations.mockRejectedValueOnce(new ConnectError('x', Code.Internal));
    const chips = () =>
      Array.from(
        el.querySelectorAll<HTMLButtonElement>('[role="group"][aria-label="篩選付款"] button'),
      ).map(text);
    el.querySelectorAll<HTMLButtonElement>(
      '[role="group"][aria-label="篩選付款"] button',
    )[2].click();
    await settle();
    expect(chips()).toEqual(['全部', '待確認', '未付清', '應退']);
    expect(text(el.querySelector('ui-load-error'))).toBe('讀取失敗再試一次');
    el.querySelector<HTMLButtonElement>('ui-load-error button')?.click();
    await settle();
    expect(frame.reopen).toHaveBeenLastCalledWith('e1');
    expect(chips()[0]).toBe('全部 11');
  });

  it('offers no filter for an event that is not there', async () => {
    const { el, events, settle } = await setup();
    events.listRegistrations.mockRejectedValueOnce(new ConnectError('x', Code.NotFound));
    el.querySelectorAll<HTMLButtonElement>(
      '[role="group"][aria-label="篩選付款"] button',
    )[2].click();
    await settle();
    expect(el.querySelector('ui-not-found')).not.toBeNull();
    expect(el.querySelector('[role="group"], input[type="search"], h2')).toBeNull();
  });

  it('names a walk-in’s card, and searches the list by a name only while there is one', async () => {
    const walkIn = (id: string, walkInName: string) => {
      const r = reg(id, '', PaymentRecordStatus.CONFIRMED);
      r.user = undefined;
      r.walkIn = true;
      r.walkInName = walkInName;
      return r;
    };
    const { el, events, settle } = await setup(LifecycleStatus.OPEN, { paymentPendingCount: 0 });
    events.listRegistrations.mockResolvedValue(res([walkIn('w1', '小安'), walkIn('w2', '')]));
    Array.from(el.querySelectorAll<HTMLButtonElement>('button'))
      .find((b) => text(b).startsWith('未付清'))
      ?.click();
    await settle();
    expect(text(el)).toContain('小安');
    expect(text(el)).toContain('現場報名');
    const links = Array.from(el.querySelectorAll('a'))
      .filter((a) => text(a).startsWith('查看報名'))
      .map((a) => decodeURIComponent(a.getAttribute('href') ?? ''));
    expect(links).toEqual(['/manage/e/e1/registrations?q=小安', '/manage/e/e1/registrations']);
  });
});

describe('EventPaymentsPageComponent: 通知還沒付清的人', () => {
  const button = (el: HTMLElement) =>
    el.querySelector<HTMLButtonElement>('[data-testid="remind-unpaid"]');

  it('records the reminder, says how many and reads the event again', async () => {
    const { el, events, frame, settle } = await setup(
      LifecycleStatus.OPEN,
      {},
      { mailEnabled: true },
    );
    const toast = vi.spyOn(TestBed.inject(UiToastService), 'show');
    button(el)!.click();
    await settle();
    expect(events.remindUnpaid).toHaveBeenCalledWith('e1');
    expect(toast).toHaveBeenCalledWith('會寄通知信給 2 人');
    expect(frame.refresh).toHaveBeenCalled();
  });

  it('says so when those who owe cannot be mailed', async () => {
    const { el, events, settle } = await setup(LifecycleStatus.OPEN, {}, { mailEnabled: true });
    events.remindUnpaid.mockRejectedValue(
      new ConnectError(
        '還沒付清的人都收不到通知信（信箱未確認或通知信已關閉）',
        Code.FailedPrecondition,
      ),
    );
    const toast = vi.spyOn(TestBed.inject(UiToastService), 'error');
    button(el)!.click();
    await settle();
    expect(toast.mock.calls[0][0]).toContain('還沒付清的人都收不到通知信');
  });

  it('is absent when the site sends no mail', async () => {
    const { el } = await setup();
    expect(button(el)).toBeNull();
  });

  it('clears a search that matches nobody and shows the cards again', async () => {
    const { el, events, settle } = await setup();
    const box = el.querySelector('input[type="search"]') as HTMLInputElement;
    events.listRegistrations.mockResolvedValue(res([]));
    box.value = 'zzz';
    box.dispatchEvent(new Event('input'));
    await new Promise((r) => setTimeout(r, PAYMENT_SEARCH_DELAY_MS + 20));
    await settle();
    events.listRegistrations.mockResolvedValue(res());
    el.querySelector<HTMLButtonElement>('ui-empty button')?.click();
    await settle();
    expect(events.listRegistrations).toHaveBeenLastCalledWith('e1', {
      paymentPendingOnly: true,
      offset: 0,
    });
    expect(box.value).toBe('');
    expect(el.querySelectorAll('[data-order]')).toHaveLength(2);
  });
});
