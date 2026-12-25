import { computed, signal } from '@angular/core';
import { Code, ConnectError } from '@connectrpc/connect';

import type { BundleSeen } from '../../../../core/api/gen/buygo/v1/common_pb';
import { outcomeUnknown } from '../../../../core/groupbuy/order-error';
import { loadErrorReason, rpcServerText } from '../../../../shared/utils/rpc-error';
import { conflictBundles } from './bundle-view';

export const CHANGED = '剛剛有變動，請再確認一次';
export const UNKNOWN = '沒有收到回應，不確定有沒有改成功。已重新讀取，請看清楚再確認一次';

export interface FlowOptions<T> {
  /** Reads everything the dialog draws, the preview included. */
  read: () => Promise<T>;
  /** After a lost answer: the fresh data already shows the change. */
  done?: (fresh: T) => boolean;
  /** A move answers NotFound for a line that changed: handled like CONFLICT. */
  notFoundIsChange?: boolean;
}

/**
 * The state of one dialog that writes what it shows. `drawn` is what the
 * screen was drawn from; `send` hands exactly that to the request, so the
 * write carries what the manager read. A CONFLICT or a lost answer reads
 * again, redraws and waits for another press: `send` calls the request once
 * per press.
 */
export class ChangeFlow<T> {
  readonly drawn = signal<T | null>(null);
  readonly reading = signal(false);
  readonly sending = signal(false);
  /** Why the last read failed; the confirm button is off meanwhile. */
  readonly readError = signal('');
  /** Why the server refused the last send. */
  readonly error = signal('');
  /** 剛剛有變動 or the lost answer. */
  readonly notice = signal('');
  /** The bundles the last CONFLICT named, for the sentence about their owners. */
  readonly conflicts = signal<BundleSeen[]>([]);
  readonly ready = computed(() => !this.reading() && !this.sending() && this.drawn() !== null);

  private current = 0;

  constructor(private readonly options: FlowOptions<T>) {}

  /** Back to nothing chosen: the drawing and what was said go, and a read under way is dropped. */
  clear(): void {
    this.current++;
    this.drawn.set(null);
    this.reading.set(false);
    this.readError.set('');
    this.error.set('');
    this.notice.set('');
    this.conflicts.set([]);
  }

  /** Reads and redraws; an older read that answers late is dropped. */
  async load(): Promise<void> {
    const mine = ++this.current;
    this.reading.set(true);
    this.readError.set('');
    this.drawn.set(null);
    try {
      const data = await this.options.read();
      if (mine === this.current) this.drawn.set(data);
    } catch (err) {
      if (mine === this.current) this.readError.set(loadErrorReason(err));
    } finally {
      if (mine === this.current) this.reading.set(false);
    }
  }

  /** A new choice in the dialog: what was said about the last send goes. */
  async reload(): Promise<void> {
    this.error.set('');
    this.notice.set('');
    this.conflicts.set([]);
    await this.load();
  }

  /** True when the change is made and the dialog can close. */
  async send(request: (drawn: T) => Promise<unknown>): Promise<boolean> {
    const drawn = this.drawn();
    if (drawn === null || !this.ready()) return false;
    this.error.set('');
    this.notice.set('');
    this.conflicts.set([]);
    this.sending.set(true);
    try {
      await request(drawn);
      return true;
    } catch (err) {
      const conflicts = conflictBundles(err);
      const gone = this.options.notFoundIsChange && ConnectError.from(err).code === Code.NotFound;
      if (conflicts || gone) {
        this.conflicts.set(conflicts ?? []);
        this.notice.set(CHANGED);
        await this.load();
      } else if (outcomeUnknown(err)) {
        await this.load();
        const fresh = this.drawn();
        if (fresh !== null && this.options.done?.(fresh)) return true;
        this.notice.set(UNKNOWN);
      } else {
        this.error.set(
          rpcServerText(err, [Code.FailedPrecondition, Code.InvalidArgument, Code.Aborted]),
        );
      }
      return false;
    } finally {
      this.sending.set(false);
    }
  }
}
