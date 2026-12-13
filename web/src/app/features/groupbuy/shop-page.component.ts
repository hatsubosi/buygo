import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  inject,
  signal,
} from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';

import { AuthService } from '../../core/auth/auth.service';
import { GroupBuyCart } from '../../core/groupbuy/cart';
import { UiButton } from '../../shared/ui/button/button';
import { UiIcon } from '../../shared/ui/icon/icon';
import { UiSkeleton } from '../../shared/ui/skeleton/skeleton';
import { UiEmpty, UiLoadError, UiNotFound } from '../../shared/ui/state-card/state-card';
import { UiStatusStrip } from '../../shared/ui/status-strip/status-strip';
import { CartSummaryComponent } from './cart-summary';
import { ProductCardComponent } from './product-card';
import { groupBuyMeta, isOpen, nextStepLabel, nextStepPath, stripView, summaryLines } from './shop';
import { GroupBuyShop } from './shop.store';
import { isPublic, OrganizerContactsComponent } from './organizer-contacts';
import { pageSubject } from '../../core/layout/page-title';

/** How often the strip's countdown is worked out again. */
export const CLOCK_TICK_MS = 30_000;

/**
 * /g/:id, the group-buy page (canvases G2Violet, ShopDesktop, StatusStrips;
 * frontend.md 團購頁的規則). Guests can look; 下一步 asks them to sign in,
 * keeping the selection in sessionStorage across the redirect.
 */
@Component({
  selector: 'app-shop-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    RouterLink,
    UiButton,
    UiIcon,
    UiSkeleton,
    UiEmpty,
    UiLoadError,
    UiNotFound,
    UiStatusStrip,
    CartSummaryComponent,
    OrganizerContactsComponent,
    ProductCardComponent,
  ],
  templateUrl: './shop-page.component.html',
  styleUrl: './shop-page.component.css',
})
export class ShopPageComponent {
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly auth = inject(AuthService);
  protected readonly shop = inject(GroupBuyShop);
  protected readonly cart = inject(GroupBuyCart);

  private readonly id = signal('');
  protected readonly now = signal(new Date());

  protected readonly groupBuy = this.shop.groupBuy;
  protected readonly open = computed(() => {
    const gb = this.groupBuy();
    return !!gb && isOpen(gb, this.now());
  });
  protected readonly strip = computed(() => {
    const gb = this.groupBuy();
    return gb ? stripView(gb, this.now()) : null;
  });
  protected readonly meta = computed(() => {
    const gb = this.groupBuy();
    return gb ? groupBuyMeta(gb) : '';
  });
  /**
   * The organizer contacts set to everyone. A manager or a member with an
   * order is also sent the participants-only ones: those belong to the order
   * page, not here.
   */
  protected readonly publicContacts = computed(() => {
    const contacts = this.groupBuy()?.settings?.organizerContacts;
    return isPublic(contacts) ? contacts : undefined;
  });
  protected readonly lines = computed(() =>
    summaryLines(this.shop.products(), this.cart.quantities()),
  );
  /** The summary shows while one can order, or to reach an existing order. */
  protected readonly showSummary = computed(() => this.open() || !!this.shop.order());
  protected readonly actionLabel = computed(() => {
    const gb = this.groupBuy();
    return gb && this.open() ? nextStepLabel(gb, this.shop.order()) : '查看我的訂單';
  });
  /** Nothing to go on with: no units and no change to an order. */
  protected readonly actionDisabled = computed(
    () => this.open() && this.cart.count() === 0 && !this.cart.changed(),
  );

  constructor() {
    pageSubject(() => this.shop.groupBuy()?.settings?.title, { alone: true });
    this.route.paramMap.pipe(takeUntilDestroyed()).subscribe((params) => {
      this.id.set(params.get('id') ?? '');
      void this.shop.load(this.id());
    });
    const timer = setInterval(() => this.now.set(new Date()), CLOCK_TICK_MS);
    inject(DestroyRef).onDestroy(() => clearInterval(timer));
  }

  protected retry(): void {
    void this.shop.load(this.id());
  }

  /** 下一步, or 查看我的訂單 once closed. */
  protected go(): void {
    const gb = this.groupBuy();
    if (!gb) return;
    if (!this.open()) {
      void this.router.navigate(['/g', gb.id, 'order']);
      return;
    }
    if (!this.auth.isAuthenticated()) {
      this.cart.stash();
      void this.router.navigate(['/login'], { queryParams: { redirect: `/g/${gb.id}` } });
      return;
    }
    void this.router.navigateByUrl(nextStepPath(gb, this.shop.order()));
  }
}
