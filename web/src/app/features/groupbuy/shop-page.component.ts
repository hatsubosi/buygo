import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  computed,
  inject,
  signal,
} from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';

import { AuthService } from '../../core/auth/auth.service';
import { GroupBuyCart } from '../../core/groupbuy/cart';
import { UiButton } from '../../shared/ui/button/button';
import { UiColumns } from '../../shared/ui/columns/columns';
import { UiFact, UiFacts } from '../../shared/ui/facts/facts';
import { UiPage, UiPageHeader } from '../../shared/ui/page/page';
import { UiSkeleton } from '../../shared/ui/skeleton/skeleton';
import { UiEmpty, UiLoadError, UiNotFound } from '../../shared/ui/state-card/state-card';
import { UiTag, type UiTagTone } from '../../shared/ui/tag/tag';
import { CartSummaryComponent } from './cart-summary';
import { ProductCardComponent } from './product-card';
import {
  groupBuyFacts,
  isOpen,
  nextStepLabel,
  nextStepPath,
  stateWords,
  stripView,
  summaryLines,
  type StripState,
} from './shop';
import { GroupBuyShop } from './shop.store';
import { isPublic, OrganizerContactsComponent } from './organizer-contacts';
import { preloadWhenIdle } from '../../core/layout/idle-preload';
import { pageSubject } from '../../core/layout/page-title';

/** How often the countdown is worked out again. */
export const CLOCK_TICK_MS = 30_000;

const STATE_TONES: Record<StripState, UiTagTone> = {
  open: 'selected',
  closing: 'warn',
  closed: 'closed',
};

/**
 * /g/:id, the group-buy page (frontend.md 團購頁的規則). Guests can look; 下一步 asks them to sign in,
 * keeping the selection in sessionStorage across the redirect.
 */
@Component({
  selector: 'app-shop-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    RouterLink,
    UiButton,
    UiColumns,
    UiFact,
    UiFacts,
    UiPage,
    UiPageHeader,
    UiSkeleton,
    UiEmpty,
    UiLoadError,
    UiNotFound,
    UiTag,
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
  private readonly el = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  protected readonly shop = inject(GroupBuyShop);
  protected readonly cart = inject(GroupBuyCart);

  private readonly id = signal('');
  /** On while the contacts show the frame that says "here" after the link brought the page to them. */
  protected readonly contactsArrived = signal(false);
  protected readonly now = signal(new Date());

  protected readonly groupBuy = this.shop.groupBuy;
  protected readonly open = computed(() => {
    const gb = this.groupBuy();
    return !!gb && isOpen(gb, this.now());
  });
  /**
   * The line under the name: a tag (開放中, 最後 24 小時, 已截止, 草稿, 已封存) and
   * 還有 15 天截止. A draft and an archived one are not a result, so their tag
   * is the plain grey one, not the stamp.
   */
  protected readonly state = computed(() => {
    const gb = this.groupBuy();
    if (!gb) return null;
    const view = stripView(gb, this.now());
    const stamp = view.state !== 'closed' || view.label === '已截止';
    return {
      label: view.label,
      tone: stamp ? STATE_TONES[view.state] : ('neutral' as UiTagTone),
      words: stateWords(view),
    };
  });
  protected readonly facts = computed(() => {
    const gb = this.groupBuy();
    return gb ? groupBuyFacts(gb, this.now()) : [];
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
    // 下一步 opens the checkout page: have its code ready.
    preloadWhenIdle(() => import('./checkout-page.component'));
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

  /** 聯絡方式 N 個: to the contacts under the products, which take the focus. */
  protected showContacts(): void {
    const contacts = this.el.querySelector<HTMLElement>('app-organizer-contacts');
    const still =
      typeof matchMedia === 'function' && matchMedia('(prefers-reduced-motion: reduce)').matches;
    contacts?.scrollIntoView({ block: 'center', behavior: still ? 'auto' : 'smooth' });
    contacts?.focus({ preventScroll: true });
    this.contactsArrived.set(true);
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
      this.cart.stash('');
      void this.router.navigate(['/login'], { queryParams: { redirect: `/g/${gb.id}` } });
      return;
    }
    void this.router.navigateByUrl(nextStepPath(gb, this.shop.order()));
  }
}
