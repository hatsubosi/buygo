import { signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { ActivatedRoute, convertToParamMap, provideRouter } from '@angular/router';
import { create } from '@bufbuild/protobuf';
import { Code, ConnectError } from '@connectrpc/connect';
import { afterEach, describe, expect, it, vi } from 'vitest';
import {
  LifecycleStatus,
  PaymentMethod,
  PaymentRecordStatus,
  PaymentStatus,
} from '../../../../core/api/gen/buygo/v1/common_pb';
import {
  EventSchema,
  ListEventRegistrationsResponseSchema,
  RegistrationSchema,
  type Registration,
} from '../../../../core/api/gen/buygo/v1/event_pb';
import { EventService } from '../../../../core/event/event.service';
import { EventFrameState } from '../event-frame.state';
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

const res = (regs = [reg('r1', 'Mia'), reg('r2', 'Kai')]) =>
  create(ListEventRegistrationsResponseSchema, {
    registrations: regs,
    pageInfo: { total: regs.length },
    totalCount: 11,
    notFullyPaidCount: 5,
    paymentPendingCount: 2,
    overpaidCount: 1,
  });

async function setup(status = LifecycleStatus.OPEN) {
  const events = {
    listRegistrations: vi.fn().mockResolvedValue(res()),
    confirmPayment: vi.fn().mockResolvedValue(reg('r1', 'Mia', PaymentRecordStatus.CONFIRMED)),
    rejectPayment: vi.fn(),
  };
  const frame = {
    reopen: vi.fn(),
    event: signal(create(EventSchema, { id: 'e1', effectiveStatus: status })),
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
  return { el, events, frame, settle };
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
    const chips = Array.from(el.querySelectorAll('.chip')).map(text);
    expect(chips).toEqual(['待確認 2', '未付清 5', '應退 1', '全部 11']);
    expect(el.querySelector('.chip[aria-pressed="true"]')?.textContent).toContain('待確認');
    expect(el.querySelectorAll('.card')).toHaveLength(2);
  });

  it('asks for the flag of the chosen chip', async () => {
    const { el, events, settle } = await setup();
    Array.from(el.querySelectorAll<HTMLButtonElement>('.chip'))[2].click();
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

  it('shows the reason on the card when confirming fails', async () => {
    const { el, events, settle } = await setup();
    events.confirmPayment.mockRejectedValue(new ConnectError('x', Code.FailedPrecondition));
    Array.from(el.querySelectorAll<HTMLButtonElement>('button'))
      .find((b) => b.textContent?.trim() === '確認')
      ?.click();
    await settle();
    expect(el.querySelector('[data-order="r1"] [role="alert"]')).not.toBeNull();
  });

  it('only shows the payments of an archived event', async () => {
    const { el } = await setup(LifecycleStatus.ARCHIVED);
    expect(text(el)).toContain('活動已封存，付款只能查看。');
  });

  it('shows no numbers when the list cannot be read, and reads the head again on retry', async () => {
    const { el, events, frame, settle } = await setup();
    events.listRegistrations.mockRejectedValueOnce(new ConnectError('x', Code.Internal));
    const chips = () => Array.from(el.querySelectorAll('.chip')).map(text);
    el.querySelectorAll<HTMLButtonElement>('.chip')[1].click();
    await settle();
    expect(chips()).toEqual(['待確認', '未付清', '應退', '全部']);
    expect(text(el.querySelector('ui-load-error'))).toBe('讀取失敗再試一次');
    el.querySelector<HTMLButtonElement>('ui-load-error button')?.click();
    await settle();
    expect(frame.reopen).toHaveBeenLastCalledWith('e1');
    expect(chips()[3]).toBe('全部 11');
  });

  it('offers no filter for an event that is not there', async () => {
    const { el, events, settle } = await setup();
    events.listRegistrations.mockRejectedValueOnce(new ConnectError('x', Code.NotFound));
    el.querySelectorAll<HTMLButtonElement>('.chip')[1].click();
    await settle();
    expect(el.querySelector('ui-not-found')).not.toBeNull();
    expect(el.querySelector('.chips')).toBeNull();
  });
});
