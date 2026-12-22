import { TestBed } from '@angular/core/testing';
import { create } from '@bufbuild/protobuf';
import { timestampDate } from '@bufbuild/protobuf/wkt';
import { Code, ConnectError, createRouterTransport } from '@connectrpc/connect';
import { describe, expect, it } from 'vitest';

import { ContactPlatform, LifecycleStatus, PaymentMethod } from '../api/gen/buygo/v1/common_pb';
import {
  EventSchema,
  EventService as EventServiceDef,
  EventSettingsSchema,
  ManagerEventSchema,
  RegistrationSchema,
  type AddMyRegistrationPaymentRequest,
  type AddRegistrationPaymentRequest,
  type AdjustRegistrationRequest,
  type CreateEventManagerInviteRequest,
  type CreateEventRequest,
  type GetMyRegistrationsRequest,
  type ListEventRegistrationsRequest,
  type ListManagerEventsRequest,
  type SaveMyRegistrationRequest,
  type SetAttendanceRequest,
  type UpdateEventRequest,
  type UpdateEventStatusRequest,
  type UpdateMyRegistrationPaymentRequest,
} from '../api/gen/buygo/v1/event_pb';
import { TransportToken } from '../providers/transport.token';
import {
  EVENTS_PAGE_SIZE,
  EventService,
  MANAGER_EVENTS_PAGE_SIZE,
  REGISTRATIONS_PAGE_SIZE,
} from './event.service';
import { registrationErrorMessage } from './registration-error';

type Impl = Record<string, (req: never) => unknown>;

function setup(impl: Impl) {
  const calls: Record<string, unknown[]> = {};
  const handlers: Record<string, unknown> = {};
  for (const [name, fn] of Object.entries(impl)) {
    calls[name] = [];
    handlers[name] = (req: never) => {
      calls[name].push(req);
      return fn(req);
    };
  }
  const transport = createRouterTransport((router) => {
    router.service(EventServiceDef, handlers as never);
  });
  TestBed.configureTestingModule({
    providers: [{ provide: TransportToken, useValue: transport }],
  });
  return { service: TestBed.inject(EventService), calls };
}

const ev = (id: string) => create(EventSchema, { id });
const reg = (id: string) => create(RegistrationSchema, { id });
const row = (id: string) => create(ManagerEventSchema, { event: ev(id), registrationCount: 2 });
const paidAt = new Date('2026-12-01T09:00:00Z');

describe('EventService manager list', () => {
  it('reads the list from the start and keeps the total', async () => {
    const { service, calls } = setup({
      listManagerEvents: () => ({ events: [row('a'), row('b')], pageInfo: { total: 5 } }),
    });
    await service.loadManagerEvents(true);
    expect(service.managerEvents().map((r) => r.event?.id)).toEqual(['a', 'b']);
    expect(service.managerTotal()).toBe(5);
    const req = calls['listManagerEvents'][0] as ListManagerEventsRequest;
    expect(req.includeArchived).toBe(true);
    expect(req.page?.offset).toBe(0);
    expect(req.page?.limit).toBe(MANAGER_EVENTS_PAGE_SIZE);
  });

  it('appends the next page after the rows it already has', async () => {
    const { service, calls } = setup({
      listManagerEvents: (req: ListManagerEventsRequest) => ({
        events: req.page?.offset ? [row('c')] : [row('a'), row('b')],
        pageInfo: { total: 3 },
      }),
    });
    await service.loadManagerEvents(false);
    await service.loadMoreManagerEvents(false);
    expect(service.managerEvents().map((r) => r.event?.id)).toEqual(['a', 'b', 'c']);
    expect((calls['listManagerEvents'][1] as ListManagerEventsRequest).page?.offset).toBe(2);
  });

  it('falls back to the row count when the answer has no page info', async () => {
    const { service } = setup({ listManagerEvents: () => ({ events: [row('a')] }) });
    await service.loadManagerEvents(false);
    expect(service.managerTotal()).toBe(1);
    await service.loadMoreManagerEvents(false);
    expect(service.managerTotal()).toBe(2);
  });

  it('keeps the old rows when a reload fails', async () => {
    let fail = false;
    const { service } = setup({
      listManagerEvents: () => {
        if (fail) throw new ConnectError('down', Code.Unavailable);
        return { events: [row('a')], pageInfo: { total: 1 } };
      },
    });
    await service.loadManagerEvents(false);
    fail = true;
    await expect(service.loadManagerEvents(true)).rejects.toThrow();
    expect(service.managerEvents()).toHaveLength(1);
  });

  it('drops the answer of a request a newer one replaced, and forgets on clear', async () => {
    let release!: () => void;
    const gate = new Promise<void>((r) => (release = r));
    let n = 0;
    const { service } = setup({
      listManagerEvents: async () => {
        if (n++ === 0) await gate;
        return { events: [row(n === 1 ? 'old' : 'new')], pageInfo: { total: 1 } };
      },
    });
    const first = service.loadManagerEvents(false);
    await service.loadManagerEvents(false);
    release();
    await first;
    expect(service.managerEvents().map((r) => r.event?.id)).toEqual(['new']);
    service.clearManagerEvents();
    expect(service.managerEvents()).toEqual([]);
    expect(service.managerTotal()).toBe(0);
  });
});

describe('EventService events', () => {
  const full = { event: ev('e1'), items: [], discounts: [] };

  it('reads one event and pages the public and admin lists', async () => {
    const { service, calls } = setup({
      getEvent: () => full,
      listEvents: () => ({ events: [ev('a')], pageInfo: { total: 9 } }),
      listAllEvents: () => ({ events: [ev('b')] }),
    });
    expect((await service.getEvent('e1')).event?.id).toBe('e1');
    expect(calls['getEvent'][0]).toMatchObject({ id: 'e1' });
    const pub = await service.listEvents(200);
    expect(pub.total).toBe(9);
    expect(pub.rows.map((e) => e.id)).toEqual(['a']);
    const req = calls['listEvents'][0] as { page?: { limit: number; offset: number } };
    expect([req.page?.offset, req.page?.limit]).toEqual([200, EVENTS_PAGE_SIZE]);
    const all = await service.listAllEvents('春酒', 20, 5);
    expect(all.total).toBe(1);
    expect(all.events.map((e) => e.id)).toEqual(['b']);
    expect(calls['listAllEvents'][0]).toMatchObject({
      query: '春酒',
      page: { limit: 20, offset: 5 },
    });
  });

  it('sends the full settings, items and discounts on create and update', async () => {
    const { service, calls } = setup({ createEvent: () => full, updateEvent: () => full });
    const settings = create(EventSettingsSchema, { title: '春酒' });
    const items = [{ id: '', name: '午餐', price: 300n, allowMultiple: true }] as never;
    const discounts = [{ minDistinctItems: 2, discountAmount: 50n }] as never;
    expect((await service.createEvent(settings, items, discounts)).event?.id).toBe('e1');
    const c = calls['createEvent'][0] as CreateEventRequest;
    expect(c.settings?.title).toBe('春酒');
    expect(c.items[0].name).toBe('午餐');
    expect(c.discounts[0].discountAmount).toBe(50n);
    await service.updateEvent('e1', settings, items, discounts);
    const u = calls['updateEvent'][0] as UpdateEventRequest;
    expect(u.id).toBe('e1');
    expect(u.items).toHaveLength(1);
    expect(u.discounts).toHaveLength(1);
  });

  it('reopens with a new deadline, with none, or leaves the deadline alone', async () => {
    const { service, calls } = setup({ updateEventStatus: () => ({ event: ev('e1') }) });
    const when = new Date('2026-12-31T15:59:00Z');
    await service.updateStatus('e1', LifecycleStatus.OPEN, { newDeadline: when });
    await service.updateStatus('e1', LifecycleStatus.OPEN, { clearDeadline: true });
    await service.updateStatus('e1', LifecycleStatus.CLOSED);
    const reqs = calls['updateEventStatus'] as UpdateEventStatusRequest[];
    expect(reqs[0].newDeadline && timestampDate(reqs[0].newDeadline)).toEqual(when);
    expect(reqs[0].clearDeadline).toBe(false);
    expect(reqs[1].newDeadline).toBeUndefined();
    expect(reqs[1].clearDeadline).toBe(true);
    expect([reqs[2].status, reqs[2].newDeadline, reqs[2].clearDeadline]).toEqual([
      LifecycleStatus.CLOSED,
      undefined,
      false,
    ]);
  });

  it('deletes, transfers and manages managers with the IDs passed through', async () => {
    const { service, calls } = setup({
      deleteEvent: () => ({}),
      transferEvent: () => ({ event: ev('e1') }),
      createEventManagerInvite: () => ({ token: 'secret', invite: { id: 'i1' } }),
      revokeEventManagerInvite: () => ({}),
      removeEventManager: () => ({}),
      addEventManagersFromFavorites: () => ({ managers: [{ id: 'u2' }] }),
    });
    await service.deleteEvent('e1');
    expect((await service.transferEvent('e1', 'u9')).id).toBe('e1');
    expect((await service.createManagerInvite('e1')).token).toBe('secret');
    const expires = new Date('2026-12-20T00:00:00Z');
    await service.createManagerInvite('e1', expires);
    await service.revokeManagerInvite('i1');
    await service.removeManager('e1', 'u2');
    expect((await service.addManagersFromFavorites('e1', ['u2'])).map((u) => u.id)).toEqual(['u2']);
    expect(calls['deleteEvent'][0]).toMatchObject({ id: 'e1' });
    expect(calls['transferEvent'][0]).toMatchObject({ id: 'e1', newCreatorUserId: 'u9' });
    const [noExpiry, withExpiry] = calls[
      'createEventManagerInvite'
    ] as CreateEventManagerInviteRequest[];
    expect(noExpiry.eventId).toBe('e1');
    expect(noExpiry.expiresAt).toBeUndefined();
    expect(withExpiry.expiresAt && timestampDate(withExpiry.expiresAt)).toEqual(expires);
    expect(calls['revokeEventManagerInvite'][0]).toMatchObject({ inviteId: 'i1' });
    expect(calls['removeEventManager'][0]).toMatchObject({ eventId: 'e1', userId: 'u2' });
    expect(calls['addEventManagersFromFavorites'][0]).toMatchObject({
      eventId: 'e1',
      userIds: ['u2'],
    });
  });

  it('treats an answer without an event as an error', async () => {
    const { service } = setup({ updateEventStatus: () => ({}), transferEvent: () => ({}) });
    await expect(service.updateStatus('e1', LifecycleStatus.OPEN)).rejects.toThrow();
    await expect(service.transferEvent('e1', 'u')).rejects.toThrow();
  });
});

describe('EventService member registration', () => {
  it('reads my registration, undefined when there is none', async () => {
    let has = true;
    const { service } = setup({
      getMyEventRegistration: () => (has ? { registration: reg('r1') } : {}),
    });
    expect((await service.getMyEventRegistration('e1'))?.id).toBe('r1');
    has = false;
    expect(await service.getMyEventRegistration('e1')).toBeUndefined();
  });

  it('pages my registrations and keeps the total', async () => {
    const { service, calls } = setup({
      getMyRegistrations: () => ({ registrations: [reg('a')], pageInfo: { total: 7 } }),
    });
    const page = await service.getMyRegistrations(200);
    expect([page.rows.map((r) => r.id), page.total]).toEqual([['a'], 7]);
    const req = calls['getMyRegistrations'][0] as GetMyRegistrationsRequest;
    expect([req.page?.offset, req.page?.limit]).toEqual([200, EVENTS_PAGE_SIZE]);
  });

  it('saves the whole selection and reports a cancel', async () => {
    let cancel = false;
    const { service, calls } = setup({
      saveMyRegistration: () => (cancel ? { cancelled: true } : { registration: reg('r1') }),
    });
    const saved = await service.saveMyRegistration({
      eventId: 'e1',
      items: [{ eventItemId: 'i1', quantity: 2 }] as never,
      contact: { platform: ContactPlatform.LINE, handle: '@me' } as never,
      noticeAgreed: true,
    });
    expect(saved.registration?.id).toBe('r1');
    expect(saved.cancelled).toBe(false);
    const req = calls['saveMyRegistration'][0] as SaveMyRegistrationRequest;
    expect(req.eventId).toBe('e1');
    expect(req.items.map((i) => [i.eventItemId, i.quantity])).toEqual([['i1', 2]]);
    expect(req.contact?.handle).toBe('@me');
    expect(req.noticeAgreed).toBe(true);

    cancel = true;
    const gone = await service.saveMyRegistration({
      eventId: 'e1',
      items: [],
      contact: {} as never,
    });
    expect(gone).toEqual({ registration: undefined, cancelled: true });
    expect((calls['saveMyRegistration'][1] as SaveMyRegistrationRequest).noticeAgreed).toBe(false);
  });

  it('cancels the registration', async () => {
    const { service, calls } = setup({ cancelRegistration: () => ({}) });
    await service.cancelRegistration('r1');
    expect(calls['cancelRegistration'][0]).toMatchObject({ registrationId: 'r1' });
  });

  it('sends payments with their time and returns the registration', async () => {
    const respond = () => ({ registration: reg('r1') });
    const { service, calls } = setup({
      addMyRegistrationPayment: respond,
      updateMyRegistrationPayment: respond,
      deleteMyRegistrationPayment: respond,
    });
    const r = await service.addMyPayment('r1', {
      method: PaymentMethod.TRANSFER,
      accountLast5: '12345',
      amount: 250n,
      paidAt,
    });
    expect(r.id).toBe('r1');
    const add = calls['addMyRegistrationPayment'][0] as AddMyRegistrationPaymentRequest;
    expect(add.registrationId).toBe('r1');
    expect(add.payment?.method).toBe(PaymentMethod.TRANSFER);
    expect(add.payment?.accountLast5).toBe('12345');
    expect(add.payment?.amount).toBe(250n);
    expect(add.payment?.paidAt && timestampDate(add.payment.paidAt)).toEqual(paidAt);

    await service.updateMyPayment('p1', { method: PaymentMethod.CASH, amount: 10n, paidAt });
    const upd = calls['updateMyRegistrationPayment'][0] as UpdateMyRegistrationPaymentRequest;
    expect(upd.paymentId).toBe('p1');
    expect(upd.payment?.accountLast5).toBe('');

    await service.deleteMyPayment('p1');
    expect(calls['deleteMyRegistrationPayment'][0]).toMatchObject({ paymentId: 'p1' });
  });

  it('looks a registration up by the scanned check-in code', async () => {
    const { service, calls } = setup({
      getRegistrationByCheckinCode: () => ({ registration: reg('r1') }),
    });
    const got = await service.registrationByCheckinCode('code-1');
    expect(got.id).toBe('r1');
    expect((calls['getRegistrationByCheckinCode'][0] as { code: string }).code).toBe('code-1');
  });

  it('treats an answer without a registration as an error', async () => {
    const { service } = setup({
      addMyRegistrationPayment: () => ({}),
      updateMyRegistrationPayment: () => ({}),
      deleteMyRegistrationPayment: () => ({}),
    });
    const p = { method: PaymentMethod.CASH, amount: 1n, paidAt };
    await expect(service.addMyPayment('r1', p)).rejects.toThrow();
    await expect(service.updateMyPayment('p1', p)).rejects.toThrow();
    await expect(service.deleteMyPayment('p1')).rejects.toThrow();
  });
});

describe('EventService manager side', () => {
  it('lists registrations with the filters and the counts', async () => {
    const { service, calls } = setup({
      listEventRegistrations: () => ({
        registrations: [reg('r1')],
        totalCount: 4,
        paymentPendingCount: 2,
      }),
    });
    const all = await service.listRegistrations('e1');
    expect(all.registrations.map((r) => r.id)).toEqual(['r1']);
    expect([all.totalCount, all.paymentPendingCount]).toEqual([4, 2]);
    await service.listRegistrations('e1', {
      eventItemId: 'i1',
      query: 'amy',
      notFullyPaidOnly: true,
      notFullyAttendedOnly: true,
      paymentPendingOnly: true,
      overpaidOnly: true,
      offset: 200,
    });
    const [plain, filtered] = calls['listEventRegistrations'] as ListEventRegistrationsRequest[];
    expect([plain.eventItemId, plain.query, plain.page?.offset, plain.page?.limit]).toEqual([
      '',
      '',
      0,
      REGISTRATIONS_PAGE_SIZE,
    ]);
    expect([
      plain.notFullyPaidOnly,
      plain.notFullyAttendedOnly,
      plain.paymentPendingOnly,
      plain.overpaidOnly,
    ]).toEqual([false, false, false, false]);
    expect(filtered).toMatchObject({
      eventId: 'e1',
      eventItemId: 'i1',
      query: 'amy',
      notFullyPaidOnly: true,
      notFullyAttendedOnly: true,
      paymentPendingOnly: true,
      overpaidOnly: true,
      page: { offset: 200 },
    });
  });

  it("adjusts, removes and records payments on a member's behalf", async () => {
    const respond = () => ({ registration: reg('r1') });
    const { service, calls } = setup({
      adjustRegistration: respond,
      removeRegistration: () => ({}),
      addRegistrationPayment: respond,
    });
    await service.adjustRegistration(
      'e1',
      'u1',
      [{ eventItemId: 'i1', quantity: 1 }] as never,
      {
        platform: ContactPlatform.LINE,
        handle: 'x',
      } as never,
    );
    const adj = calls['adjustRegistration'][0] as AdjustRegistrationRequest;
    expect([adj.eventId, adj.userId, adj.items[0].eventItemId, adj.contact?.handle]).toEqual([
      'e1',
      'u1',
      'i1',
      'x',
    ]);
    await service.removeRegistration('r1');
    expect(calls['removeRegistration'][0]).toMatchObject({ registrationId: 'r1' });
    await service.addRegistrationPayment('r1', {
      method: PaymentMethod.CASH,
      amount: -100n,
      paidAt,
    });
    const pay = calls['addRegistrationPayment'][0] as AddRegistrationPaymentRequest;
    expect([pay.registrationId, pay.payment?.amount]).toEqual(['r1', -100n]);
  });

  it('confirms with the amount the manager saw and rejects with a reason', async () => {
    const respond = () => ({ registration: reg('r1') });
    const { service, calls } = setup({
      confirmRegistrationPayment: respond,
      rejectRegistrationPayment: respond,
    });
    await service.confirmPayment('p1', 300n);
    expect(calls['confirmRegistrationPayment'][0]).toMatchObject({
      paymentId: 'p1',
      expectedAmount: 300n,
    });
    await service.rejectPayment('p1', '金額不符');
    await service.rejectPayment('p2');
    const rej = calls['rejectRegistrationPayment'] as { paymentId: string; reason: string }[];
    expect([rej[0].reason, rej[1].paymentId, rej[1].reason]).toEqual(['金額不符', 'p2', '']);
  });

  it('sets attendance with the value the manager last saw', async () => {
    const { service, calls } = setup({ setAttendance: () => ({ registration: reg('r1') }) });
    await service.setAttendance('r1', [
      { eventItemId: 'i1', attendedQuantity: 2, expectedAttendedQuantity: 1 },
    ]);
    const req = calls['setAttendance'][0] as SetAttendanceRequest;
    expect(req.registrationId).toBe('r1');
    expect(
      req.entries.map((e) => [e.eventItemId, e.attendedQuantity, e.expectedAttendedQuantity]),
    ).toEqual([['i1', 2, 1]]);
  });

  it('adds and changes a walk-in by name', async () => {
    const respond = () => ({ registration: reg('r1') });
    const { service, calls } = setup({
      addWalkInRegistration: respond,
      updateWalkInRegistration: respond,
    });
    const items = [{ eventItemId: 'i1', quantity: 1 }] as never;
    await service.addWalkInRegistration('e1', '小安', items, 'n');
    await service.updateWalkInRegistration('r1', '小美', items, '');
    expect(calls['addWalkInRegistration'][0]).toMatchObject({
      eventId: 'e1',
      name: '小安',
      note: 'n',
      items: [{ eventItemId: 'i1', quantity: 1 }],
    });
    expect(calls['updateWalkInRegistration'][0]).toMatchObject({
      registrationId: 'r1',
      name: '小美',
    });
  });

  it('treats an answer without a registration as an error', async () => {
    const { service } = setup({
      adjustRegistration: () => ({}),
      addRegistrationPayment: () => ({}),
      confirmRegistrationPayment: () => ({}),
      rejectRegistrationPayment: () => ({}),
      setAttendance: () => ({}),
      getRegistrationByCheckinCode: () => ({}),
    });
    const p = { method: PaymentMethod.CASH, amount: 1n, paidAt };
    await expect(service.adjustRegistration('e', 'u', [], {} as never)).rejects.toThrow();
    await expect(service.addRegistrationPayment('r', p)).rejects.toThrow();
    await expect(service.confirmPayment('p', 1n)).rejects.toThrow();
    await expect(service.rejectPayment('p')).rejects.toThrow();
    await expect(service.setAttendance('r', [])).rejects.toThrow();
    await expect(service.registrationByCheckinCode('c')).rejects.toThrow();
  });

  it('passes the server refusal on, where the error helper can read it', async () => {
    const { service } = setup({
      cancelRegistration: () => {
        throw new ConnectError('已有確認的付款，不能取消', Code.FailedPrecondition);
      },
    });
    const err = await service.cancelRegistration('r1').catch((e: unknown) => e);
    expect(registrationErrorMessage(err)).toBe('已有確認的付款，不能取消');
  });
});
