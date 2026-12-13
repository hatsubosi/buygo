import { Injectable, inject, signal } from '@angular/core';
import type { Event } from '../../../core/api/gen/buygo/v1/event_pb';
import { EventService } from '../../../core/event/event.service';
import { isNotFound } from '../../../shared/utils/rpc-error';
import type { FrameFailure } from '../../../shared/utils/frame-failure';

/**
 * What the event-management frame shows (provided by EventFrameComponent,
 * so it lives as long as one event's management pages). The tab pages
 * read what they need themselves and hand the event back with `show`, so
 * the head follows their saves.
 */
@Injectable()
export class EventFrameState {
  private readonly events = inject(EventService);
  private readonly shown = signal<Event | null>(null);
  /** The event the head shows; null until read, or when it cannot be managed. */
  readonly event = this.shown.asReadonly();
  private readonly unread = signal<FrameFailure>('');
  /** Why the head has no event: 'failed' (read again may help) or 'missing'. */
  readonly failure = this.unread.asReadonly();
  /** Drops the answer of a read that a newer one has replaced. */
  private generation = 0;

  async open(id: string): Promise<void> {
    const generation = ++this.generation;
    if (this.shown()?.id !== id) this.shown.set(null);
    this.unread.set('');
    try {
      const ev = (await this.events.getEvent(id)).event;
      if (generation !== this.generation) return;
      this.shown.set(ev?.canManage ? ev : null);
      if (!ev?.canManage) this.unread.set('missing');
    } catch (err) {
      if (generation !== this.generation) return;
      this.shown.set(null);
      this.unread.set(isNotFound(err) ? 'missing' : 'failed');
    }
  }

  /** A page reads again after a failure: so does the head, if it failed too. */
  reopen(id: string): void {
    if (this.unread() === 'failed') void this.open(id);
  }

  /** Reads the event again (after a payment decision, for the 付款 tab's count). */
  async refresh(): Promise<void> {
    const ev = this.shown();
    if (!ev) return;
    const generation = this.generation;
    const next = (await this.events.getEvent(ev.id)).event;
    if (generation !== this.generation || !next?.canManage) return;
    this.show(next);
  }

  /** A page read or saved the event: the head shows it from now on. */
  show(ev: Event): void {
    if (this.shown() && this.shown()?.id !== ev.id) return;
    this.shown.set(ev);
  }
}
