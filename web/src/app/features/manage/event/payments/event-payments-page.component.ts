import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  type OnInit,
  signal,
} from '@angular/core';
import { ActivatedRoute } from '@angular/router';
import { Code, ConnectError } from '@connectrpc/connect';
import type {
  ListEventRegistrationsResponse,
  Registration,
} from '../../../../core/api/gen/buygo/v1/event_pb';
import { EventService, type RegistrationFilter } from '../../../../core/event/event.service';
import { WALK_IN_LABEL } from '../../../../core/event/registrant-name';
import { Busy } from '../../../../core/layout/busy';
import { registrationErrorMessage } from '../../../../core/event/registration-error';
import { UiToastService } from '../../../../shared/ui/toast/toast.service';
import { UiDialog } from '../../../../shared/ui/dialog/dialog.service';
import { loadErrorReason } from '../../../../shared/utils/rpc-error';
import {
  PaymentDecisionDialogComponent,
  type PaymentDecisionData,
} from '../../group-buy/orders/payment-decision-dialog';
import {
  paymentCard,
  PAYMENT_SEARCH_DELAY_MS,
  remindButton,
  remindedText,
  type PaymentCard,
  type PendingRecord,
} from '../../group-buy/payments/payments-view';
import { groupBuyIdOf } from '../../group-buy/progress/group-buy-id';
import {
  PaymentsBoardComponent,
  type PaymentCardLink,
  type PaymentChip,
} from '../../payments/payments-board';
import { EventFrameState } from '../event-frame.state';

type FilterKey = 'pending' | 'unpaid' | 'overpaid' | 'all';

/** The chips, in order, with the request flag and the count each reads. */
export const EVENT_PAYMENT_FILTERS: {
  key: FilterKey;
  label: string;
  empty: string;
  filter: RegistrationFilter;
  count: (r: ListEventRegistrationsResponse) => number;
}[] = [
  { key: 'all', label: '全部', empty: '還沒有人報名', filter: {}, count: (r) => r.totalCount },
  {
    key: 'pending',
    label: '待確認',
    empty: '沒有待確認的付款',
    filter: { paymentPendingOnly: true },
    count: (r) => r.paymentPendingCount,
  },
  {
    key: 'unpaid',
    label: '未付清',
    empty: '沒有未付清的報名',
    filter: { notFullyPaidOnly: true },
    count: (r) => r.notFullyPaidCount,
  },
  {
    key: 'overpaid',
    label: '應退',
    empty: '沒有需要退款的報名',
    filter: { overpaidOnly: true },
    count: (r) => r.overpaidCount,
  },
];

/**
 * /manage/e/:id/payments: the group buy's 付款 cards for an event,
 * one card per registration (ListEventRegistrations), confirmed with
 * ConfirmRegistrationPayment and rejected with RejectRegistrationPayment.
 */
@Component({
  selector: 'app-event-payments-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [PaymentsBoardComponent],
  template: `
    <app-payments-board
      notFoundText="找不到這個活動"
      totalsLabel="這個活動的收款"
      [totals]="totals()"
      [chips]="chips()"
      [current]="filter()"
      [query]="query()"
      [loading]="loading()"
      [notFound]="notFound()"
      [loadFailed]="loadFailed()"
      [cards]="cards()"
      [emptyText]="emptyText()"
      [busy]="busy()"
      [errors]="errors()"
      [total]="total()"
      [loadingMore]="loadingMore()"
      [link]="link"
      [remind]="remind()"
      [reminding]="reminding()"
      (reminded)="remindUnpaid()"
      (pick)="pick($any($event))"
      (queryChange)="search($event)"
      (clearSearch)="clearSearch()"
      (retry)="load()"
      (more)="more()"
      (confirmed)="confirm($event.card, $event.record)"
      (rejected)="reject($event.card, $event.record)"
    />
  `,
  styles: `
    :host {
      display: block;
    }
  `,
})
export class EventPaymentsPageComponent implements OnInit {
  private readonly events = inject(EventService);
  private readonly pageBusy = inject(Busy);
  private readonly frame = inject(EventFrameState, { optional: true });
  private readonly dialog = inject(UiDialog);

  protected readonly id = groupBuyIdOf(inject(ActivatedRoute));

  protected readonly reminding = signal(false);
  protected readonly remind = computed(() => remindButton(this.frame?.event()));
  private readonly toast = inject(UiToastService);

  protected readonly loading = signal(true);
  protected readonly loadingMore = signal(false);
  protected readonly loadFailed = signal<{ reason: string } | null>(null);
  protected readonly notFound = signal(false);
  protected readonly filter = signal<FilterKey>('pending');
  protected readonly query = signal('');
  protected readonly registrations = signal<Registration[]>([]);
  protected readonly total = signal(0);
  private readonly counts = signal<ListEventRegistrationsResponse | null>(null);
  protected readonly busy = signal<ReadonlySet<string>>(new Set());
  /** Payment IDs decided here: they keep their rows until the list is read again. */
  private readonly decided = signal<ReadonlySet<string>>(new Set());
  protected readonly errors = signal<Readonly<Record<string, string>>>({});

  protected readonly cards = computed(() => {
    const decided = this.decided();
    return this.registrations().map((r) => paymentCard(r, decided));
  });
  /** The money of the whole event, from the same read as the chips. */
  protected readonly totals = computed(() => this.counts()?.paymentTotals ?? null);
  protected readonly chips = computed<PaymentChip[]>(() => {
    const res = this.counts();
    return EVENT_PAYMENT_FILTERS.map((f) => ({
      key: f.key,
      label: f.label,
      count: res && f.count(res),
    }));
  });
  protected readonly emptyText = computed(
    () => EVENT_PAYMENT_FILTERS.find((f) => f.key === this.filter())?.empty ?? '',
  );
  /** A card with nothing pending opens the registration list, searched by name. */
  protected readonly link = (card: PaymentCard): PaymentCardLink => ({
    text: '查看報名',
    commands: ['/manage/e', this.id, 'registrations'],
    // A walk-in whose name was cleared (EV-04) has nothing to be searched by.
    queryParams: card.name === WALK_IN_LABEL ? {} : { q: card.name },
  });

  private generation = 0;
  private timer: ReturnType<typeof setTimeout> | undefined;
  /** Until the first answer, or the first choice of the organizer's own. */
  private opening = true;

  ngOnInit(): void {
    void this.load();
  }

  /** Choosing a filter reads the list again. */
  protected pick(key: FilterKey): void {
    this.opening = false;
    this.filter.set(key);
    void this.load();
  }

  /** Reads again a moment after the last keystroke. */
  protected search(text: string): void {
    this.opening = false;
    this.query.set(text);
    clearTimeout(this.timer);
    this.timer = setTimeout(() => void this.load(), PAYMENT_SEARCH_DELAY_MS);
  }

  protected clearSearch(): void {
    this.query.set('');
    void this.load();
  }

  /** Reads the first page again for the current filter and search. */
  async load(): Promise<void> {
    clearTimeout(this.timer);
    const generation = ++this.generation;
    // Cards already on screen stay while they are read again (another filter, a search).
    const keep = this.registrations().length > 0;
    this.loading.set(!keep && !this.loadFailed());
    this.loadFailed.set(null);
    this.frame?.reopen(this.id);
    try {
      const res = await (keep ? this.pageBusy.reread(this.read(0)) : this.read(0));
      if (generation !== this.generation) return;
      // The page opens on 待確認; with nothing waiting it shows everybody instead.
      if (this.opening && res.paymentPendingCount === 0 && this.filter() === 'pending') {
        this.opening = false;
        this.filter.set('all');
        return void (await this.load());
      }
      this.opening = false;
      this.show(res);
      this.errors.set({});
    } catch (err) {
      if (generation !== this.generation) return;
      this.counts.set(null);
      if (err instanceof ConnectError && err.code === Code.NotFound) this.notFound.set(true);
      else this.loadFailed.set({ reason: loadErrorReason(err) });
    } finally {
      if (generation === this.generation) this.loading.set(false);
    }
  }

  protected async more(): Promise<void> {
    if (this.loadingMore()) return;
    const generation = this.generation;
    this.loadingMore.set(true);
    try {
      const res = await this.read(this.registrations().length);
      if (generation !== this.generation) return;
      this.registrations.update((list) => [...list, ...res.registrations]);
      this.total.set(res.pageInfo?.total ?? this.total());
    } catch (err) {
      this.loadFailed.set({ reason: loadErrorReason(err) });
    } finally {
      this.loadingMore.set(false);
    }
  }

  /**
   * 確認: one click, with the amount on screen as expected_amount. The whole
   * card waits for the answer; the record then keeps its row as 已確認.
   */
  protected async confirm(card: PaymentCard, record: PendingRecord): Promise<void> {
    if (record.done || card.records.some((r) => this.busy().has(r.id))) return;
    this.busy.update((s) => new Set(s).add(record.id));
    this.setError(card.id, '');
    try {
      const registration = await this.events.confirmPayment(record.id, record.amount);
      this.decide(record.id);
      this.take(registration);
    } catch (err) {
      this.setError(card.id, registrationErrorMessage(err));
      void this.reread();
    } finally {
      this.busy.update((s) => {
        const next = new Set(s);
        next.delete(record.id);
        return next;
      });
    }
  }

  /** 通知還沒付清的人: the server picks who, once in 24 hours. */
  protected async remindUnpaid(): Promise<void> {
    if (this.reminding()) return;
    this.reminding.set(true);
    try {
      this.toast.show(remindedText(await this.events.remindUnpaid(this.id)));
      await (this.frame?.refresh() ?? Promise.resolve()).catch(() => undefined);
    } catch (err) {
      this.toast.error(registrationErrorMessage(err));
    } finally {
      this.reminding.set(false);
    }
  }

  /** 退回: asks for an optional reason first. */
  protected reject(card: PaymentCard, record: PendingRecord): void {
    if (record.done) return;
    this.setError(card.id, '');
    const data: PaymentDecisionData = {
      mode: 'reject',
      payment: record.summary,
      run: async (reason) => {
        try {
          const registration = await this.events.rejectPayment(record.id, reason);
          this.decide(record.id);
          this.take(registration);
        } catch (err) {
          void this.reread();
          throw new Error(registrationErrorMessage(err), { cause: err });
        }
      },
    };
    this.dialog.open(PaymentDecisionDialogComponent, { data, sheetOnPhone: true });
  }

  private decide(paymentId: string): void {
    this.decided.update((s) => new Set(s).add(paymentId));
  }

  /** Puts the server's registration in place of the card; refreshes the chips and the tab's count. */
  private take(registration: Registration): void {
    this.registrations.update((list) =>
      list.map((r) => (r.id === registration.id ? registration : r)),
    );
    void this.frame?.refresh().catch(() => undefined);
    void this.refreshCounts();
  }

  /**
   * After a failed decision: reads what is on screen again (there is no
   * single-registration read for managers), keeping the card's message.
   */
  private async reread(): Promise<void> {
    try {
      const res = await this.events.listRegistrations(this.id, {
        ...this.current(),
        offset: 0,
      });
      const fresh = new Map(res.registrations.map((r) => [r.id, r]));
      this.registrations.update((list) => list.map((r) => fresh.get(r.id) ?? r));
      this.counts.set(res);
      void this.frame?.refresh().catch(() => undefined);
    } catch {
      // The message already on the card stays.
    }
  }

  /** A quiet read for the chips' numbers; the list is left as it is. */
  private async refreshCounts(): Promise<void> {
    try {
      this.counts.set(await this.events.listRegistrations(this.id, { limit: 1 }));
    } catch {
      // Stale numbers until the next load.
    }
  }

  private show(res: ListEventRegistrationsResponse): void {
    this.registrations.set(res.registrations);
    this.decided.set(new Set());
    this.total.set(res.pageInfo?.total ?? res.registrations.length);
    this.counts.set(res);
  }

  private setError(id: string, message: string): void {
    this.errors.update((e) => {
      const next = { ...e };
      if (message) next[id] = message;
      else delete next[id];
      return next;
    });
  }

  private current(): RegistrationFilter {
    const filter = EVENT_PAYMENT_FILTERS.find((f) => f.key === this.filter())?.filter ?? {};
    const query = this.query().trim();
    return query ? { ...filter, query } : filter;
  }

  private read(offset: number) {
    return this.events.listRegistrations(this.id, { ...this.current(), offset });
  }
}
