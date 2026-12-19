import { Injectable, inject, signal } from '@angular/core';
import { Code, ConnectError } from '@connectrpc/connect';

import type {
  Event,
  EventDiscount,
  EventItem,
  Registration,
} from '../../core/api/gen/buygo/v1/event_pb';
import { AuthService } from '../../core/auth/auth.service';
import { EventService } from '../../core/event/event.service';
import { loadErrorReason } from '../../shared/utils/rpc-error';

/**
 * What the event page and its payment page read (GetEvent and, for a
 * signed-in member, GetMyEventRegistration), kept so that moving between the
 * two does not show a skeleton again. Written like GroupBuyShop.
 */
@Injectable({ providedIn: 'root' })
export class EventPageStore {
  private readonly events = inject(EventService);
  private readonly auth = inject(AuthService);

  private readonly _loadedFor = signal('');
  private readonly _event = signal<Event | null>(null);
  private readonly _items = signal<readonly EventItem[]>([]);
  private readonly _discounts = signal<readonly EventDiscount[]>([]);
  private readonly _registration = signal<Registration | undefined>(undefined);
  private readonly _notFound = signal(false);
  private readonly _loadFailed = signal<{ reason: string } | null>(null);

  readonly event = this._event.asReadonly();
  readonly items = this._items.asReadonly();
  readonly discounts = this._discounts.asReadonly();
  /** The member's registration here; undefined for a guest or without one. */
  readonly registration = this._registration.asReadonly();
  readonly notFound = this._notFound.asReadonly();
  readonly loadFailed = this._loadFailed.asReadonly();

  private generation = 0;

  /** Puts the registration an RPC answered with (or none, once cancelled) on screen. */
  setRegistration(r: Registration | undefined): void {
    this._registration.set(r);
  }

  /**
   * Reads event `id`. An event already shown keeps its content while the new
   * read runs; a failure then leaves it as it was.
   */
  async load(id: string): Promise<void> {
    const generation = ++this.generation;
    await this.auth.whenReady();
    if (generation !== this.generation) return;
    const key = `${id}|${this.auth.user()?.id ?? ''}`;
    const fresh = this._loadedFor() !== key || this._event() === null;
    if (fresh) {
      this._loadedFor.set(key);
      this._event.set(null);
      this._items.set([]);
      this._discounts.set([]);
      this._registration.set(undefined);
    }
    this._notFound.set(false);
    this._loadFailed.set(null);
    try {
      const [res, registration] = await Promise.all([
        this.events.getEvent(id),
        this.auth.isAuthenticated() ? this.events.getMyEventRegistration(id) : undefined,
      ]);
      if (generation !== this.generation) return;
      if (!res.event) throw new ConnectError('', Code.NotFound);
      this._event.set(res.event);
      this._items.set(res.items);
      this._discounts.set(res.discounts);
      this._registration.set(registration);
    } catch (err) {
      if (generation !== this.generation || !fresh) return;
      // An event only signed-in people can see (EV-07): see GroupBuyShop.
      if (err instanceof ConnectError && err.code === Code.Unauthenticated) return;
      if (err instanceof ConnectError && err.code === Code.NotFound) this._notFound.set(true);
      else this._loadFailed.set({ reason: loadErrorReason(err) });
    }
  }
}
