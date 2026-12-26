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
import type { PaymentTotals } from '../../../../core/api/gen/buygo/v1/common_pb';
import { type Order, OrderFilter } from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { orderErrorMessage } from '../../../../core/groupbuy/order-error';
import { Busy } from '../../../../core/layout/busy';
import { ManagerService } from '../../../../core/manager/manager.service';
import { UiToastService } from '../../../../shared/ui/toast/toast.service';
import { UiDialog } from '../../../../shared/ui/dialog/dialog.service';
import { loadErrorReason } from '../../../../shared/utils/rpc-error';
import { groupBuyIdOf } from '../progress/group-buy-id';
import {
  PaymentDecisionDialogComponent,
  type PaymentDecisionData,
} from '../orders/payment-decision-dialog';
import {
  PaymentsBoardComponent,
  type PaymentCardLink,
  type PaymentChip,
} from '../../payments/payments-board';
import {
  EMPTY_TEXT,
  PAYMENT_FILTERS,
  PAYMENT_SEARCH_DELAY_MS,
  paymentCard,
  remindButton,
  remindedText,
  type PaymentCard,
  type PendingRecord,
} from './payments-view';

/** Orders read per page; the server caps it at 100. */
export const PAGE_SIZE = 50;

/**
 * /manage/g/:id/payments: one card per order with
 * its pending payment records, each confirmed or rejected on its own (PY-07).
 */
@Component({
  selector: 'app-payments-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [PaymentsBoardComponent],
  templateUrl: './payments-page.component.html',
  styleUrl: './payments-page.component.css',
})
export class PaymentsPageComponent implements OnInit {
  private readonly manager = inject(ManagerService);
  private readonly pageBusy = inject(Busy);
  private readonly dialog = inject(UiDialog);

  protected readonly id = groupBuyIdOf(inject(ActivatedRoute));
  protected readonly filters = PAYMENT_FILTERS;

  protected readonly reminding = signal(false);
  protected readonly remind = computed(() =>
    remindButton(this.manager.groupBuy()?.id === this.id ? this.manager.groupBuy() : null),
  );
  private readonly toast = inject(UiToastService);

  protected readonly loading = signal(true);
  protected readonly loadingMore = signal(false);
  protected readonly loadFailed = signal<{ reason: string } | null>(null);
  protected readonly notFound = signal(false);
  protected readonly filter = signal(OrderFilter.PAYMENT_PENDING);
  protected readonly query = signal('');
  protected readonly orders = signal<Order[]>([]);
  protected readonly total = signal(0);
  protected readonly counts = signal<Record<number, number> | null>(null);
  /** The money of the whole group buy, read with the counts; null while unknown. */
  protected readonly totals = signal<PaymentTotals | null>(null);
  /** Payment IDs with a ConfirmPayment in flight. */
  protected readonly busy = signal<ReadonlySet<string>>(new Set());
  /** Payment IDs decided here: they keep their rows until the list is read again. */
  private readonly decided = signal<ReadonlySet<string>>(new Set());
  /** Order ID → the server's message for the last failed decision. */
  protected readonly errors = signal<Readonly<Record<string, string>>>({});

  protected readonly cards = computed(() => {
    const decided = this.decided();
    return this.orders().map((o) => paymentCard(o, decided));
  });
  protected readonly emptyText = computed(() => EMPTY_TEXT[this.filter()] ?? '');
  protected readonly chips = computed<PaymentChip[]>(() =>
    this.filters.map((f) => ({ key: `${f.filter}`, label: f.label, count: this.count(f.filter) })),
  );
  /** A card with nothing pending opens its order. */
  protected readonly link = (card: PaymentCard): PaymentCardLink => ({
    text: '查看訂單',
    commands: ['/manage/g', this.id, 'orders', card.id],
  });

  private generation = 0;
  private timer: ReturnType<typeof setTimeout> | undefined;
  /** Until the first answer, or the first choice of the organizer's own. */
  private opening = true;

  ngOnInit(): void {
    void this.load();
  }

  /** Null while unknown: not read yet, or the last read failed. */
  protected count(filter: OrderFilter): number | null {
    const counts = this.counts();
    return counts && (counts[filter] ?? 0);
  }

  protected pickKey(key: string): void {
    this.pick(Number(key) as OrderFilter);
  }

  /** Choosing a filter reads the list again. */
  protected pick(filter: OrderFilter): void {
    this.opening = false;
    this.filter.set(filter);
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
    const keep = this.orders().length > 0;
    this.loading.set(!keep && !this.loadFailed());
    this.loadFailed.set(null);
    this.manager.reopenFrame(this.id);
    try {
      const res = await (keep ? this.pageBusy.reread(this.read(0)) : this.read(0));
      if (generation !== this.generation) return;
      // The page opens on 待確認; with nothing waiting it shows everybody instead.
      const nothingWaits = (res.filterCounts[OrderFilter.PAYMENT_PENDING] ?? 0) === 0;
      if (this.opening && nothingWaits && this.filter() === OrderFilter.PAYMENT_PENDING) {
        this.opening = false;
        this.filter.set(OrderFilter.UNSPECIFIED);
        return void (await this.load());
      }
      this.opening = false;
      this.orders.set(res.orders);
      this.decided.set(new Set());
      this.total.set(res.pageInfo?.total ?? res.orders.length);
      this.counts.set({ ...res.filterCounts });
      this.totals.set(res.paymentTotals ?? null);
      this.errors.set({});
    } catch (err) {
      if (generation !== this.generation) return;
      this.counts.set(null);
      this.totals.set(null);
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
      const res = await this.read(this.orders().length);
      if (generation !== this.generation) return;
      this.orders.update((list) => [...list, ...res.orders]);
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
      const res = await this.manager.confirmPayment(record.id, record.amount);
      this.decide(record.id);
      this.take(card.id, res.order);
    } catch (err) {
      this.setError(card.id, orderErrorMessage(err));
      void this.reread(card.id);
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
      this.toast.show(remindedText(await this.manager.remindUnpaid(this.id)));
      await this.manager.openGroupBuy(this.id).catch(() => undefined);
    } catch (err) {
      this.toast.error(orderErrorMessage(err));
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
          const res = await this.manager.rejectPayment(record.id, reason);
          this.decide(record.id);
          this.take(card.id, res.order);
        } catch (err) {
          void this.reread(card.id);
          throw new Error(orderErrorMessage(err), { cause: err });
        }
      },
    };
    this.dialog.open(PaymentDecisionDialogComponent, { data, sheetOnPhone: true });
  }

  private decide(paymentId: string): void {
    this.decided.update((s) => new Set(s).add(paymentId));
  }

  /** Puts the server's order in place of the card and refreshes the counts and the tab badge. */
  private take(orderId: string, order: Order | undefined): void {
    if (order) this.orders.update((list) => list.map((o) => (o.id === orderId ? order : o)));
    void this.manager.refreshPendingPayments(this.id).catch(() => undefined);
    void this.refreshCounts();
  }

  /** After a failed decision: shows the order as it is now. */
  private async reread(orderId: string): Promise<void> {
    try {
      const res = await this.manager.getOrder(orderId);
      if (res.order) this.take(orderId, res.order);
    } catch {
      // The message already on the card stays.
    }
  }

  /** A quiet read for the chips' numbers; the list is left as it is. */
  private async refreshCounts(): Promise<void> {
    try {
      const res = await this.manager.listGroupBuyOrders({
        groupBuyId: this.id,
        filter: OrderFilter.UNSPECIFIED,
        page: { limit: 1, offset: 0 },
      });
      this.counts.set({ ...res.filterCounts });
      this.totals.set(res.paymentTotals ?? null);
    } catch {
      // Stale numbers until the next load.
    }
  }

  private setError(orderId: string, message: string): void {
    this.errors.update((e) => {
      const next = { ...e };
      if (message) next[orderId] = message;
      else delete next[orderId];
      return next;
    });
  }

  /** The search text, when there is any. */
  private searched(): { query?: string } {
    const query = this.query().trim();
    return query ? { query } : {};
  }

  private read(offset: number) {
    return this.manager.listGroupBuyOrders({
      groupBuyId: this.id,
      filter: this.filter(),
      ...this.searched(),
      page: { limit: PAGE_SIZE, offset },
    });
  }
}
