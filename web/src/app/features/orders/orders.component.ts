import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { DOCUMENT, NgTemplateOutlet } from '@angular/common';
import { RouterLink } from '@angular/router';

import { LifecycleStatus } from '../../core/api/gen/buygo/v1/common_pb';
import type { Registration } from '../../core/api/gen/buygo/v1/event_pb';
import type { Order } from '../../core/api/gen/buygo/v1/groupbuy_pb';
import type { Todo } from '../../core/api/gen/buygo/v1/user_pb';
import { AuthService } from '../../core/auth/auth.service';
import { EventService } from '../../core/event/event.service';
import { GroupBuyService } from '../../core/groupbuy/groupbuy.service';
import { HomeService } from '../../core/home/home.service';
import { UiButton } from '../../shared/ui/button/button';
import { UiDialog } from '../../shared/ui/dialog/dialog.service';
import { UiMore } from '../../shared/ui/more/more';
import { UiPage, UiPageHeader } from '../../shared/ui/page/page';
import { UiSkeleton } from '../../shared/ui/skeleton/skeleton';
import { UiEmpty, UiLoadError } from '../../shared/ui/state-card/state-card';
import { loadErrorReason, rpcErrorText } from '../../shared/utils/rpc-error';
import { orderCards } from './my-orders';
import { OrderEntryComponent } from './order-entry';
import { QrDialogComponent, checkinQrData } from '../event/checkin-qr/checkin-qr-dialog';
import { pickupQrData } from '../pickup/pickup-view';
import { registrationCards } from './my-registrations';

/**
 * /orders: one column of the member's orders in the server's order (the
 * ones with something to act on first), one row each with a strip under it
 * that says whose turn it is; and the 活動 section, one row per
 * registration. The kind that has something to act on comes first.
 */
@Component({
  selector: 'app-orders',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    NgTemplateOutlet,
    RouterLink,
    OrderEntryComponent,
    UiButton,
    UiEmpty,
    UiMore,
    UiPage,
    UiPageHeader,
    UiLoadError,
    UiSkeleton,
  ],
  templateUrl: './orders.component.html',
  styleUrl: './orders.component.css',
})
export class OrdersComponent {
  private readonly groupBuyService = inject(GroupBuyService);
  private readonly home = inject(HomeService);
  private readonly events = inject(EventService);
  private readonly auth = inject(AuthService);
  private readonly dialog = inject(UiDialog);
  private readonly origin = inject(DOCUMENT).location.origin;

  protected readonly loading = signal(true);
  protected readonly failed = signal<{ reason: string } | null>(null);
  private readonly orders = signal<Order[]>([]);
  /** The server's count of the member's orders, past the pages read so far. */
  protected readonly total = signal(0);
  protected readonly loadingMore = signal(false);
  protected readonly moreError = signal('');
  private readonly todos = signal<Todo[]>([]);
  private readonly registrations = signal<Registration[]>([]);
  protected readonly registrationTotal = signal(0);
  protected readonly loadingMoreEvents = signal(false);
  protected readonly moreEventsError = signal('');
  private readonly now = signal(new Date());

  protected readonly cards = computed(() => orderCards(this.orders(), this.todos(), this.now()));
  protected readonly hasMore = computed(() => this.orders().length < this.total());
  protected readonly eventCards = computed(() =>
    registrationCards(this.registrations(), this.todos(), this.now()),
  );
  protected readonly hasMoreEvents = computed(
    () => this.registrations().length < this.registrationTotal(),
  );
  /** 活動 goes above 團購 when only the registrations have something to act on. */
  protected readonly eventsFirst = computed(
    () =>
      this.eventCards().some((c) => c.actions.length > 0) &&
      !this.cards().some((c) => c.actions.length > 0),
  );
  /** Registrations that carry a check-in code: their cards get 報到 QR. */
  protected readonly qrIds = computed(
    () =>
      new Set(
        this.registrations()
          .filter((r) => r.checkinCode)
          .map((r) => r.id),
      ),
  );

  /** Orders that carry a pickup code, the archived group buys' left out: their cards get 取貨 QR. */
  protected readonly pickupIds = computed(
    () =>
      new Set(
        this.orders()
          .filter((o) => o.pickupCode && o.groupBuyStatus !== LifecycleStatus.ARCHIVED)
          .map((o) => o.id),
      ),
  );

  constructor() {
    void this.load();
  }

  protected showQr(id: string): void {
    const r = this.registrations().find((x) => x.id === id);
    if (!r?.checkinCode || this.dialog.isOpen) return;
    const data = checkinQrData(this.origin, r);
    if (!data.name) data.name = this.auth.user()?.displayName ?? '';
    this.dialog.open(QrDialogComponent, { data });
  }

  protected showPickupQr(id: string): void {
    const o = this.orders().find((x) => x.id === id);
    if (!o?.pickupCode || this.dialog.isOpen) return;
    const data = pickupQrData(this.origin, o);
    if (!data.name) data.name = this.auth.user()?.displayName ?? '';
    this.dialog.open(QrDialogComponent, { data });
  }

  protected async load(): Promise<void> {
    this.failed.set(null);
    await this.auth.whenReady();
    try {
      const [page, regs, todos] = await Promise.all([
        this.groupBuyService.getMyOrders(),
        this.events.getMyRegistrations(),
        this.home.todos().catch(() => []),
      ]);
      this.registrations.set(regs.rows);
      this.registrationTotal.set(regs.total);
      this.orders.set(page.orders);
      this.total.set(page.total);
      this.todos.set(todos);
      this.now.set(new Date());
    } catch (err) {
      this.failed.set({ reason: loadErrorReason(err) });
    } finally {
      this.loading.set(false);
    }
  }

  /** The next page, after the orders read so far (the server keeps the order). */
  protected async loadMore(): Promise<void> {
    this.moreError.set('');
    this.loadingMore.set(true);
    try {
      const page = await this.groupBuyService.getMyOrders(this.orders().length);
      this.orders.update((orders) => [...orders, ...page.orders]);
      this.total.set(page.total);
    } catch (err) {
      this.moreError.set(rpcErrorText(err));
    } finally {
      this.loadingMore.set(false);
    }
  }

  protected async loadMoreEvents(): Promise<void> {
    this.moreEventsError.set('');
    this.loadingMoreEvents.set(true);
    try {
      const page = await this.events.getMyRegistrations(this.registrations().length);
      this.registrations.update((list) => [...list, ...page.rows]);
      this.registrationTotal.set(page.total);
    } catch (err) {
      this.moreEventsError.set(rpcErrorText(err));
    } finally {
      this.loadingMoreEvents.set(false);
    }
  }
}
