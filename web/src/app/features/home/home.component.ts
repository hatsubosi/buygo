import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  inject,
  signal,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { ConnectError } from '@connectrpc/connect';

import type { GroupBuy, Order } from '../../core/api/gen/buygo/v1/groupbuy_pb';
import {
  UserRole,
  type GetHomeFeaturedResponse,
  type Todo,
} from '../../core/api/gen/buygo/v1/user_pb';
import { AuthService } from '../../core/auth/auth.service';
import { GroupBuyService } from '../../core/groupbuy/groupbuy.service';
import { HomeService } from '../../core/home/home.service';
import { UiButton } from '../../shared/ui/button/button';
import { UiIcon } from '../../shared/ui/icon/icon';
import { UiSkeleton } from '../../shared/ui/skeleton/skeleton';
import { UiLoadError } from '../../shared/ui/state-card/state-card';
import { UiTag } from '../../shared/ui/tag/tag';
import { ProductImageComponent } from '../groupbuy/product-image';
import { card, emptyText, greeting, hero, homeCase, isOpenNow, todoRows } from './home';

/** How often the countdowns move on. */
export const HOME_TICK_MS = 60_000;

/**
 * / (canvases Home, HomeDesktop, HomeEmpty; ticket 19): the greeting, the
 * signed-in member's todos, the featured group buy (or event) with its
 * countdown, then the other group buys. Without anything open: an
 * explanation and the closed group buys, faded; on a fresh site only the
 * explanation. Countdowns move every minute and turn amber in the last 24
 * hours. Announcements (stage 6) and the events list (5-9) come later.
 */
@Component({
  selector: 'app-home',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, UiButton, UiIcon, UiSkeleton, UiLoadError, UiTag, ProductImageComponent],
  templateUrl: './home.component.html',
  styleUrls: ['./home.component.css', './home-list.css'],
})
export class HomeComponent {
  private readonly home = inject(HomeService);
  private readonly groupBuyService = inject(GroupBuyService);
  private readonly auth = inject(AuthService);

  protected readonly now = signal(new Date());
  protected readonly loading = signal(true);
  protected readonly failed = signal<{ reason: string } | null>(null);
  private readonly featured = signal<GetHomeFeaturedResponse | undefined>(undefined);
  private readonly list = signal<GroupBuy[]>([]);
  private readonly todos = signal<Todo[]>([]);
  private readonly orders = signal<Order[]>([]);

  protected readonly signedIn = computed(() => !!this.auth.user());
  protected readonly greeting = computed(() =>
    greeting(this.auth.user()?.displayName ?? '', this.now()),
  );
  protected readonly case = computed(() => homeCase(this.featured(), this.list()));
  protected readonly openCount = computed(
    () => this.list().filter((gb) => isOpenNow(gb, this.now())).length,
  );
  protected readonly headline = computed(() =>
    this.openCount() > 0 ? `現在有 ${this.openCount()} 個團購開放中` : '目前沒有開放中的團購',
  );
  protected readonly hero = computed(() => {
    const f = this.featured();
    return f && this.case() === 'featured' ? hero(f, this.now()) : null;
  });
  protected readonly cards = computed(() => {
    const featuredId = this.featured()?.groupBuyId ?? '';
    const byGroupBuy = new Map(this.orders().map((o) => [o.groupBuyId, o]));
    return this.list()
      .filter((gb) => gb.id !== featuredId)
      .map((gb) => card(gb, byGroupBuy.get(gb.id), this.now()));
  });
  protected readonly todoRows = computed(() => todoRows(this.todos(), this.orders()));
  protected readonly emptyText = computed(() => emptyText(this.todos()));
  protected readonly hasOrders = computed(() => this.orders().length > 0);
  protected readonly canCreate = computed(() => {
    const role = this.auth.user()?.role;
    return role === UserRole.ORGANIZER || role === UserRole.SYSADMIN;
  });

  constructor() {
    const timer = setInterval(() => this.now.set(new Date()), HOME_TICK_MS);
    inject(DestroyRef).onDestroy(() => clearInterval(timer));
    void this.load();
  }

  protected async load(): Promise<void> {
    this.failed.set(null);
    await this.auth.whenReady();
    try {
      const signedIn = this.auth.isAuthenticated();
      const [featured, list, todos, orders] = await Promise.all([
        this.home.featured(),
        this.home.groupBuys(),
        signedIn ? this.home.todos().catch(() => []) : [],
        signedIn
          ? this.groupBuyService.getMyOrders().then(
              (r) => r.orders,
              () => [],
            )
          : [],
      ]);
      this.featured.set(featured);
      this.list.set(list);
      this.todos.set(todos);
      this.orders.set(orders);
      this.now.set(new Date());
    } catch (err) {
      this.failed.set({ reason: err instanceof ConnectError ? err.rawMessage : '' });
    } finally {
      this.loading.set(false);
    }
  }
}
