import { Injectable, inject, signal } from '@angular/core';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { createClient, type Transport } from '@connectrpc/connect';

import type { Contact, LifecycleStatus, UserRef } from '../api/gen/buygo/v1/common_pb';
import {
  EventService as EventServiceDef,
  type AttendanceInput,
  type CreateEventManagerInviteResponse,
  type CreateEventResponse,
  type Event,
  type EventDiscount,
  type EventItemInput,
  type EventSettings,
  type GetEventResponse,
  type ListEventRegistrationsResponse,
  type ManagerEvent,
  type Registration,
  type RegistrationItemInput,
  type UpdateEventResponse,
} from '../api/gen/buygo/v1/event_pb';
import { paymentInput, type MyPayment } from '../groupbuy/groupbuy.service';
import { TransportToken } from '../providers/transport.token';

/** Rows asked for per ListManagerEvents request (the server's cap). */
export const MANAGER_EVENTS_PAGE_SIZE = 200;

/** Rows asked for per ListEvents, ListAllEvents and GetMyRegistrations request. */
export const EVENTS_PAGE_SIZE = 200;

/** Rows asked for per ListEventRegistrations request. */
export const REGISTRATIONS_PAGE_SIZE = 200;

/** One SaveMyRegistration call (A-3 style). `items` is the full wanted list. */
export interface SaveMyRegistrationInput {
  eventId: string;
  items: RegistrationItemInput[];
  contact: Contact;
  /** Required while the event has a notice the member has not agreed to. */
  noticeAgreed?: boolean;
}

/** How UpdateEventStatus treats the deadline when reopening. */
export type ReopenDeadline = { newDeadline: Date } | { clearDeadline: true } | undefined;

/** Filters of ListEventRegistrations; all optional. */
export interface RegistrationFilter {
  eventItemId?: string;
  query?: string;
  notFullyPaidOnly?: boolean;
  notFullyAttendedOnly?: boolean;
  paymentPendingOnly?: boolean;
  overpaidOnly?: boolean;
  offset?: number;
  /** Rows per page; 1 when only the counts are wanted. */
  limit?: number;
}

/** A page of events or registrations and how many there are in all. */
export interface Paged<T> {
  rows: T[];
  total: number;
}

/**
 * Event data for the screens: read-only signals plus methods, written like
 * GroupBuyService. Each page keeps the answers it asks for; only the
 * manager's list is held here. Amounts, payment status, `can_modify` and
 * `can_cancel` all come from the server's Registration; nothing here
 * computes them.
 */
@Injectable({ providedIn: 'root' })
export class EventService {
  private transport = inject(TransportToken) as Transport;
  protected client = createClient(EventServiceDef, this.transport);

  private readonly managerRows = signal<ManagerEvent[]>([]);
  private readonly managerTotalCount = signal(0);
  /** Events the caller created or manages, newest first (ListManagerEvents). */
  readonly managerEvents = this.managerRows.asReadonly();
  /** How many there are in all; more than the loaded ones means 載入更多. */
  readonly managerTotal = this.managerTotalCount.asReadonly();

  /** Drops the answer of a request that a newer one has replaced. */
  private managerGeneration = 0;

  /**
   * Reads the manager's list from the start. The old rows stay in the signal
   * until the new ones arrive; on failure they stay and the error is thrown.
   */
  async loadManagerEvents(includeArchived: boolean): Promise<void> {
    const generation = ++this.managerGeneration;
    const res = await this.client.listManagerEvents({
      page: { limit: MANAGER_EVENTS_PAGE_SIZE, offset: 0 },
      includeArchived,
    });
    if (generation !== this.managerGeneration) return;
    this.managerRows.set(res.events);
    this.managerTotalCount.set(res.pageInfo?.total ?? res.events.length);
  }

  /** Appends the next page of the list that was last read with `includeArchived`. */
  async loadMoreManagerEvents(includeArchived: boolean): Promise<void> {
    const generation = this.managerGeneration;
    const res = await this.client.listManagerEvents({
      page: { limit: MANAGER_EVENTS_PAGE_SIZE, offset: this.managerRows().length },
      includeArchived,
    });
    if (generation !== this.managerGeneration) return;
    this.managerRows.update((rows) => [...rows, ...res.events]);
    this.managerTotalCount.set(res.pageInfo?.total ?? this.managerRows().length);
  }

  /** Forgets the list (sign-out must not leave one user's list for the next). */
  clearManagerEvents(): void {
    this.managerGeneration++;
    this.managerRows.set([]);
    this.managerTotalCount.set(0);
  }

  // --- Events (detail page, settings page); the page holds the answers. ---

  /** One event with its items and discounts. */
  getEvent(id: string): Promise<GetEventResponse> {
    return this.client.getEvent({ id });
  }

  /** Open and closed events for everyone (the home page's list). */
  async listEvents(offset = 0): Promise<Paged<Event>> {
    const res = await this.client.listEvents({ page: { limit: EVENTS_PAGE_SIZE, offset } });
    return { rows: res.events, total: res.pageInfo?.total ?? res.events.length };
  }

  /** Every event, drafts and archived ones included, matching `query` by name (sysadmin, SA-02). */
  async listAllEvents(
    query: string,
    limit: number,
    offset: number,
  ): Promise<{ events: Event[]; total: number }> {
    const res = await this.client.listAllEvents({ page: { limit, offset }, query });
    return { events: res.events, total: res.pageInfo?.total ?? res.events.length };
  }

  createEvent(
    settings: EventSettings,
    items: EventItemInput[],
    discounts: EventDiscount[],
  ): Promise<CreateEventResponse> {
    return this.client.createEvent({ settings, items, discounts });
  }

  /**
   * Replaces every setting, item and discount; send the full lists. Items
   * are matched by ID: with an ID is an update, without is an add, missing
   * is a delete.
   */
  updateEvent(
    id: string,
    settings: EventSettings,
    items: EventItemInput[],
    discounts: EventDiscount[],
  ): Promise<UpdateEventResponse> {
    return this.client.updateEvent({ id, settings, items, discounts });
  }

  async updateStatus(id: string, status: LifecycleStatus, reopen?: ReopenDeadline): Promise<Event> {
    const res = await this.client.updateEventStatus({
      id,
      status,
      newDeadline:
        reopen && 'newDeadline' in reopen ? timestampFromDate(reopen.newDeadline) : undefined,
      clearDeadline: !!reopen && 'clearDeadline' in reopen,
    });
    return required(res.event);
  }

  async deleteEvent(id: string): Promise<void> {
    await this.client.deleteEvent({ id });
  }

  async transferEvent(id: string, newCreatorUserId: string): Promise<Event> {
    return required((await this.client.transferEvent({ id, newCreatorUserId })).event);
  }

  // --- Managers ---

  /** The response carries the link's secret, which exists nowhere else. */
  createManagerInvite(
    eventId: string,
    expiresAt?: Date,
  ): Promise<CreateEventManagerInviteResponse> {
    return this.client.createEventManagerInvite({
      eventId,
      expiresAt: expiresAt && timestampFromDate(expiresAt),
    });
  }

  async revokeManagerInvite(inviteId: string): Promise<void> {
    await this.client.revokeEventManagerInvite({ inviteId });
  }

  /** Stores the Discord channel's webhook address; '' clears it (NT-25). */
  async setDiscordWebhook(id: string, webhookUrl: string): Promise<void> {
    await this.client.setEventDiscordWebhook({ id, webhookUrl });
  }

  /** Sends one test message to the stored channel (NT-32). */
  async sendDiscordTest(id: string): Promise<Event> {
    return required((await this.client.sendEventDiscordTest({ id })).event);
  }

  /** Removes a manager; a manager may remove themself. */
  async removeManager(eventId: string, userId: string): Promise<void> {
    await this.client.removeEventManager({ eventId, userId });
  }

  /** Makes favourites managers right away; returns every manager after it. */
  async addManagersFromFavorites(eventId: string, userIds: string[]): Promise<UserRef[]> {
    return (await this.client.addEventManagersFromFavorites({ eventId, userIds })).managers;
  }

  // --- The member's own registration. ---

  /** The caller's registration for the event; undefined when they have none. */
  async getMyEventRegistration(eventId: string): Promise<Registration | undefined> {
    return (await this.client.getMyEventRegistration({ eventId })).registration;
  }

  /** The caller's registrations across events (the orders page's 活動 tab). */
  async getMyRegistrations(offset = 0): Promise<Paged<Registration>> {
    const res = await this.client.getMyRegistrations({
      page: { limit: EVENTS_PAGE_SIZE, offset },
    });
    return { rows: res.registrations, total: res.pageInfo?.total ?? res.registrations.length };
  }

  /**
   * Saves the registration. Removing every item cancels it: then
   * `registration` is undefined and `cancelled` true.
   */
  async saveMyRegistration(
    input: SaveMyRegistrationInput,
  ): Promise<{ registration?: Registration; cancelled: boolean }> {
    const res = await this.client.saveMyRegistration({
      eventId: input.eventId,
      items: input.items,
      contact: input.contact,
      noticeAgreed: input.noticeAgreed ?? false,
    });
    return { registration: res.registration, cancelled: res.cancelled };
  }

  /** Cancels the registration; the server says why when it may not. */
  async cancelRegistration(registrationId: string): Promise<void> {
    await this.client.cancelRegistration({ registrationId });
  }

  async addMyPayment(registrationId: string, payment: MyPayment): Promise<Registration> {
    return required(
      (
        await this.client.addMyRegistrationPayment({
          registrationId,
          payment: paymentInput(payment),
        })
      ).registration,
    );
  }

  /** Edits a pending payment record. */
  async updateMyPayment(paymentId: string, payment: MyPayment): Promise<Registration> {
    return required(
      (
        await this.client.updateMyRegistrationPayment({
          paymentId,
          payment: paymentInput(payment),
        })
      ).registration,
    );
  }

  /** Deletes a pending payment record. */
  async deleteMyPayment(paymentId: string): Promise<Registration> {
    return required((await this.client.deleteMyRegistrationPayment({ paymentId })).registration);
  }

  // --- The manager's side. ---

  /** One page of an event's registrations with the counts the filters show. */
  listRegistrations(
    eventId: string,
    filter: RegistrationFilter = {},
  ): Promise<ListEventRegistrationsResponse> {
    return this.client.listEventRegistrations({
      eventId,
      page: { limit: filter.limit ?? REGISTRATIONS_PAGE_SIZE, offset: filter.offset ?? 0 },
      eventItemId: filter.eventItemId ?? '',
      query: filter.query ?? '',
      notFullyPaidOnly: filter.notFullyPaidOnly ?? false,
      notFullyAttendedOnly: filter.notFullyAttendedOnly ?? false,
      paymentPendingOnly: filter.paymentPendingOnly ?? false,
      overpaidOnly: filter.overpaidOnly ?? false,
    });
  }

  /** Changes a member's registration for them; creates it if they have none. */
  async adjustRegistration(
    eventId: string,
    userId: string,
    items: RegistrationItemInput[],
    contact: Contact,
  ): Promise<Registration> {
    return required(
      (await this.client.adjustRegistration({ eventId, userId, items, contact })).registration,
    );
  }

  /** Registers a person with no account, by a typed name (RG-21). Never resent. */
  async addWalkInRegistration(
    eventId: string,
    name: string,
    items: RegistrationItemInput[],
    note: string,
  ): Promise<Registration> {
    return required(
      (await this.client.addWalkInRegistration({ eventId, name, items, note })).registration,
    );
  }

  /** Replaces a walk-in's name, items (the complete list) and note. */
  async updateWalkInRegistration(
    registrationId: string,
    name: string,
    items: RegistrationItemInput[],
    note: string,
  ): Promise<Registration> {
    return required(
      (await this.client.updateWalkInRegistration({ registrationId, name, items, note }))
        .registration,
    );
  }

  async removeRegistration(registrationId: string): Promise<void> {
    await this.client.removeRegistration({ registrationId });
  }

  /** Records a payment already confirmed; a negative amount is a refund. */
  async addRegistrationPayment(registrationId: string, payment: MyPayment): Promise<Registration> {
    return required(
      (
        await this.client.addRegistrationPayment({
          registrationId,
          payment: paymentInput(payment),
        })
      ).registration,
    );
  }

  /** Records a letter for everyone with something left to pay; returns how many. */
  async remindUnpaid(eventId: string): Promise<number> {
    return (await this.client.remindUnpaidEvent({ eventId })).recipientCount;
  }

  /** `expectedAmount` is what the manager saw; the server refuses if it changed. */
  async confirmPayment(paymentId: string, expectedAmount: bigint): Promise<Registration> {
    return required(
      (await this.client.confirmRegistrationPayment({ paymentId, expectedAmount })).registration,
    );
  }

  async rejectPayment(paymentId: string, reason = ''): Promise<Registration> {
    return required(
      (await this.client.rejectRegistrationPayment({ paymentId, reason })).registration,
    );
  }

  /** Sets how many seats of each listed item have arrived; others stay as they are. */
  async setAttendance(
    registrationId: string,
    entries: Pick<
      AttendanceInput,
      'eventItemId' | 'attendedQuantity' | 'expectedAttendedQuantity'
    >[],
  ): Promise<Registration> {
    return required((await this.client.setAttendance({ registrationId, entries })).registration);
  }

  /**
   * Finds the registration a scanned check-in code belongs to. An unknown code and a caller
   * who does not manage that event get the same NotFound.
   */
  async registrationByCheckinCode(code: string): Promise<Registration> {
    return required((await this.client.getRegistrationByCheckinCode({ code })).registration);
  }
}

function required<T>(value: T | undefined): T {
  if (value === undefined) throw new Error('EventService: the response is missing its message');
  return value;
}
