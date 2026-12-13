import {
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  inject,
  type OnInit,
  signal,
} from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { Code, ConnectError } from '@connectrpc/connect';
import { type Order, OrderFilter } from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { formatTwd } from '../../../../core/groupbuy/money-format';
import { ManagerService } from '../../../../core/manager/manager.service';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiIcon } from '../../../../shared/ui/icon/icon';
import { UiSkeleton } from '../../../../shared/ui/skeleton/skeleton';
import { UiEmpty, UiLoadError, UiNotFound } from '../../../../shared/ui/state-card/state-card';
import { UiTag } from '../../../../shared/ui/tag/tag';
import { loadErrorReason } from '../../../../shared/utils/rpc-error';
import { platformLabel } from '../../../groupbuy/checkout';
import { itemCount } from '../../../groupbuy/my-order';
import { groupBuyIdOf } from '../progress/group-buy-id';
import { canDeliver, FILTERS, paymentCell, pickupCell, progressText } from './order-view';

/** Orders read per page; the server caps it at 100. */
export const PAGE_SIZE = 50;
/** How long a typed search waits before it is sent. */
export const SEARCH_DELAY_MS = 300;

/**
 * /manage/g/:id/orders (canvas `Orders`): filter chips with the server's
 * counts, a search, and one row per order in the server's order (oldest
 * first) with 調整訂單 and 出貨. On phones a row shows the name, what is owed,
 * the payment state and 出貨; pressing it opens the rest.
 */
@Component({
  selector: 'app-orders-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, UiButton, UiEmpty, UiIcon, UiLoadError, UiNotFound, UiSkeleton, UiTag],
  templateUrl: './orders-page.component.html',
  styleUrl: './orders-page.component.css',
})
export class OrdersPageComponent implements OnInit {
  private readonly manager = inject(ManagerService);

  protected readonly id = groupBuyIdOf(inject(ActivatedRoute));
  protected readonly filters = FILTERS;

  protected readonly loading = signal(true);
  protected readonly loadingMore = signal(false);
  protected readonly loadFailed = signal<{ reason: string } | null>(null);
  protected readonly notFound = signal(false);
  protected readonly filter = signal(OrderFilter.UNSPECIFIED);
  protected readonly query = signal('');
  protected readonly orders = signal<Order[]>([]);
  protected readonly total = signal(0);
  protected readonly counts = signal<Record<number, number> | null>(null);

  /** Phones: the orders opened to show everything. */
  protected readonly open = signal<ReadonlySet<string>>(new Set());

  protected readonly rows = computed(() => {
    const gb = this.manager.groupBuy();
    return this.orders().map((o) => ({
      order: o,
      name: o.user?.displayName ?? '',
      contact: o.contact ? `${platformLabel(o.contact.platform)}・${o.contact.handle}` : '',
      pieces: itemCount(o.items),
      payable: formatTwd(o.summary?.payable ?? 0n),
      payment: paymentCell(o),
      pickup: pickupCell(gb, o),
      progress: progressText(o.items) || '沒有商品',
      deliverable: canDeliver(o),
    }));
  });

  private timer: ReturnType<typeof setTimeout> | undefined;
  private generation = 0;

  constructor() {
    inject(DestroyRef).onDestroy(() => clearTimeout(this.timer));
  }

  ngOnInit(): void {
    void this.load();
  }

  /** Null while unknown: not read yet, or the last read failed. */
  protected count(filter: OrderFilter): number | null {
    const counts = this.counts();
    return counts && (counts[filter] ?? 0);
  }

  protected toggle(orderId: string): void {
    this.open.update((set) => {
      const next = new Set(set);
      if (!next.delete(orderId)) next.add(orderId);
      return next;
    });
  }

  protected pick(filter: OrderFilter): void {
    if (filter === this.filter()) return;
    this.filter.set(filter);
    void this.load();
  }

  protected search(event: Event): void {
    this.query.set((event.target as HTMLInputElement).value);
    clearTimeout(this.timer);
    this.timer = setTimeout(() => void this.load(), SEARCH_DELAY_MS);
  }

  /** Reads the first page again for the current filter and search. */
  async load(): Promise<void> {
    clearTimeout(this.timer);
    const generation = ++this.generation;
    this.loading.set(this.orders().length === 0 && !this.loadFailed());
    this.loadFailed.set(null);
    this.manager.reopenFrame(this.id);
    try {
      const res = await this.read(0);
      if (generation !== this.generation) return;
      this.orders.set(res.orders);
      this.total.set(res.pageInfo?.total ?? res.orders.length);
      this.counts.set({ ...res.filterCounts });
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

  private read(offset: number) {
    return this.manager.listGroupBuyOrders({
      groupBuyId: this.id,
      filter: this.filter(),
      query: this.query().trim(),
      page: { limit: PAGE_SIZE, offset },
    });
  }
}
