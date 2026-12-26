import {
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  inject,
  type OnInit,
  signal,
} from '@angular/core';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { Code, ConnectError } from '@connectrpc/connect';
import { type Order, OrderFilter } from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { formatTwd } from '../../../../core/groupbuy/money-format';
import { Busy } from '../../../../core/layout/busy';
import { ManagerService } from '../../../../core/manager/manager.service';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiFilters, type UiFilterOption } from '../../../../shared/ui/filters/filters';
import { UiIcon } from '../../../../shared/ui/icon/icon';
import { UiMore } from '../../../../shared/ui/more/more';
import { UiPage, UiPageHeader } from '../../../../shared/ui/page/page';
import { UiReread } from '../../../../shared/ui/reread/reread';
import { UiSheet } from '../../../../shared/ui/sheet/sheet';
import { UiSkeleton } from '../../../../shared/ui/skeleton/skeleton';
import { UiStationNames, UiStations } from '../../../../shared/ui/stations/stations';
import { UiEmpty, UiLoadError, UiNotFound } from '../../../../shared/ui/state-card/state-card';
import { UiTag } from '../../../../shared/ui/tag/tag';
import { loadErrorReason } from '../../../../shared/utils/rpc-error';
import { platformLabel } from '../../../groupbuy/checkout';
import { itemCount } from '../../../groupbuy/my-order';
import { groupBuyIdOf } from '../progress/group-buy-id';
import { STOP_NAMES } from '../progress/progress.store';
import {
  canDeliver,
  FILTERS,
  offRoute,
  orderStations,
  paymentCell,
  pickupCell,
} from './order-view';

/** Orders read per page; the server caps it at 100. */
export const PAGE_SIZE = 50;
/** How long a typed search waits before it is sent. */
export const SEARCH_DELAY_MS = 300;

/**
 * /manage/g/:id/orders: a search, the filters with the server's counts, and
 * one row per order in the server's order (oldest first). The row opens the
 * order to adjust it; 出貨 is a button of its own, there only when goods have
 * arrived in Taiwan. Below 1100px each person is a block instead of a table row.
 */
@Component({
  selector: 'app-orders-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    RouterLink,
    UiButton,
    UiEmpty,
    UiFilters,
    UiIcon,
    UiLoadError,
    UiMore,
    UiNotFound,
    UiPage,
    UiPageHeader,
    UiReread,
    UiSheet,
    UiSkeleton,
    UiStationNames,
    UiStations,
    UiTag,
  ],
  templateUrl: './orders-page.component.html',
  styleUrl: './orders-page.component.css',
})
export class OrdersPageComponent implements OnInit {
  private readonly manager = inject(ManagerService);
  private readonly router = inject(Router);
  private readonly busy = inject(Busy);

  protected readonly id = groupBuyIdOf(inject(ActivatedRoute));
  protected readonly stationNames = STOP_NAMES;

  protected readonly loading = signal(true);
  protected readonly loadingMore = signal(false);
  protected readonly loadFailed = signal<{ reason: string } | null>(null);
  protected readonly notFound = signal(false);
  protected readonly filter = signal(OrderFilter.UNSPECIFIED);
  protected readonly query = signal('');
  protected readonly orders = signal<Order[]>([]);
  protected readonly total = signal(0);
  protected readonly counts = signal<Record<number, number> | null>(null);

  /** The filters with their counts; no number while the counts are unknown. */
  protected readonly filterOptions = computed<UiFilterOption<OrderFilter>[]>(() => {
    const counts = this.counts();
    return FILTERS.map((f) => ({
      value: f.filter,
      label: f.label,
      count: counts && (counts[f.filter] ?? 0),
    }));
  });

  protected readonly rows = computed(() => {
    const gb = this.manager.groupBuy();
    return this.orders().map((o) => ({
      order: o,
      name: o.user?.displayName ?? '',
      contact: o.contact ? `${platformLabel(o.contact.platform)}・${o.contact.handle}` : '',
      /** The contact as the start of the phone block's second line: 「LINE・id，」. */
      contactLead: o.contact ? `${platformLabel(o.contact.platform)}・${o.contact.handle}，` : '',
      pieces: itemCount(o.items),
      payable: formatTwd(o.summary?.payable ?? 0n),
      payment: paymentCell(o),
      pickup: pickupCell(gb, o),
      stations: orderStations(o.items),
      off: offRoute(o.items),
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

  /**
   * A click anywhere on a table row opens the order, as its name does; a link
   * or a button in the row keeps its own destination.
   */
  protected openRow(event: Event, orderId: string): void {
    if ((event.target as Element).closest('a, button')) return;
    void this.router.navigate(['/manage/g', this.id, 'orders', orderId]);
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

  protected clearFilters(): void {
    this.filter.set(OrderFilter.UNSPECIFIED);
    this.query.set('');
    void this.load();
  }

  /** Reads the first page again for the current filter and search. */
  async load(): Promise<void> {
    clearTimeout(this.timer);
    const generation = ++this.generation;
    // Rows already on screen stay while they are read again (another filter, a search).
    const keep = this.orders().length > 0;
    this.loading.set(!keep && !this.loadFailed());
    this.loadFailed.set(null);
    this.manager.reopenFrame(this.id);
    try {
      const res = await (keep ? this.busy.reread(this.read(0)) : this.read(0));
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
