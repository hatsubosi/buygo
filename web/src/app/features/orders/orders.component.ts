import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';
import { ConnectError } from '@connectrpc/connect';

import type { GroupBuy, Order } from '../../core/api/gen/buygo/v1/groupbuy_pb';
import type { Todo } from '../../core/api/gen/buygo/v1/user_pb';
import { AuthService } from '../../core/auth/auth.service';
import { GroupBuyService } from '../../core/groupbuy/groupbuy.service';
import { HomeService } from '../../core/home/home.service';
import { UiButton } from '../../shared/ui/button/button';
import { UiSkeleton } from '../../shared/ui/skeleton/skeleton';
import { UiEmpty, UiLoadError } from '../../shared/ui/state-card/state-card';
import { UiTag } from '../../shared/ui/tag/tag';
import { rpcErrorText } from '../../shared/utils/rpc-error';
import { orderCards } from './my-orders';

/**
 * /orders (canvas MyOrders; 3-13): the member's orders in the server's
 * order, the ones with something to act on first and in a colour block.
 * The 活動 section says 還沒有 until events arrive (stage 5).
 */
@Component({
  selector: 'app-orders',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, UiButton, UiEmpty, UiLoadError, UiSkeleton, UiTag],
  templateUrl: './orders.component.html',
  styleUrls: ['./orders.component.css', './orders-card.css'],
})
export class OrdersComponent {
  private readonly groupBuyService = inject(GroupBuyService);
  private readonly home = inject(HomeService);
  private readonly auth = inject(AuthService);

  protected readonly loading = signal(true);
  protected readonly failed = signal<{ reason: string } | null>(null);
  private readonly orders = signal<Order[]>([]);
  /** The server's count of the member's orders, past the pages read so far. */
  protected readonly total = signal(0);
  protected readonly loadingMore = signal(false);
  protected readonly moreError = signal('');
  private readonly todos = signal<Todo[]>([]);
  private readonly groupBuys = signal<GroupBuy[]>([]);
  private readonly now = signal(new Date());

  protected readonly cards = computed(() =>
    orderCards(this.orders(), this.todos(), this.groupBuys(), this.now()),
  );
  protected readonly hasMore = computed(() => this.orders().length < this.total());

  constructor() {
    void this.load();
  }

  protected async load(): Promise<void> {
    this.failed.set(null);
    await this.auth.whenReady();
    try {
      const [page, todos, groupBuys] = await Promise.all([
        this.groupBuyService.getMyOrders(),
        this.home.todos().catch(() => []),
        this.home.groupBuys().catch(() => []),
      ]);
      this.orders.set(page.orders);
      this.total.set(page.total);
      this.todos.set(todos);
      this.groupBuys.set(groupBuys);
      this.now.set(new Date());
    } catch (err) {
      this.failed.set({ reason: err instanceof ConnectError ? err.rawMessage : '' });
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
}
