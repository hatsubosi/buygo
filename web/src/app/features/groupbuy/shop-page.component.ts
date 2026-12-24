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

import { PricingMode } from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { AuthService } from '../../core/auth/auth.service';
import { GroupBuyCart } from '../../core/groupbuy/cart';
import { GroupBuyService } from '../../core/groupbuy/groupbuy.service';
import { UiButton } from '../../shared/ui/button/button';
import { UiColumns } from '../../shared/ui/columns/columns';
import { UiFact, UiFacts } from '../../shared/ui/facts/facts';
import { UiPage, UiPageHeader } from '../../shared/ui/page/page';
import { UiSheet } from '../../shared/ui/sheet/sheet';
import { UiSkeleton } from '../../shared/ui/skeleton/skeleton';
import { UiEmpty, UiLoadError, UiNotFound } from '../../shared/ui/state-card/state-card';
import { UiTag } from '../../shared/ui/tag/tag';
import { CartSummaryComponent } from './cart-summary';
import { ProductCardComponent } from './product-card';
import {
  groupBuyFacts,
  isOpen,
  nextStepLabel,
  nextStepPath,
  stateTone,
  stateWords,
  stripView,
  summaryLines,
} from './shop';
import { canPropose, proxyFeeSentence } from './proposals';
import { GroupBuyShop } from './shop.store';
import { isPublic, OrganizerContactsComponent } from './organizer-contacts';
import { preloadWhenIdle } from '../../core/layout/idle-preload';
import { pageSubject } from '../../core/layout/page-title';

/** How often the countdown is worked out again. */
export const CLOCK_TICK_MS = 30_000;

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
    UiSheet,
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
  private readonly groupBuys = inject(GroupBuyService);
  private readonly el = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  protected readonly shop = inject(GroupBuyShop);
  protected readonly cart = inject(GroupBuyCart);

  private readonly id = signal('');
  /** On while the contacts show the frame that says "here" after the link brought the page to them. */
  protected readonly contactsArrived = signal(false);
  protected readonly now = signal(new Date());

  protected readonly groupBuy = this.shop.groupBuy;
  /** How many this member proposed here; 0 for a guest, and until it is read. */
  protected readonly proposalCount = signal(0);
  /** The block that offers to propose something (the switch on, the group buy open). */
  protected readonly proposing = computed(() => {
    const gb = this.groupBuy();
    return !!gb && canPropose(gb, this.now());
  });
  protected readonly proxyFee = computed(() => {
    const gb = this.groupBuy();
    return gb ? proxyFeeSentence(gb) : '';
  });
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
    return { label: view.label, tone: stateTone(view), words: stateWords(view) };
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
  protected readonly wholeOrder = computed(
    () => this.groupBuy()?.settings?.pricingMode === PricingMode.WHOLE_ORDER,
  );
  protected readonly lines = computed(() => [
    ...summaryLines(
      this.shop.products(),
      this.cart.quantities(),
      this.cart.vip(),
      this.cart.order(),
    ),
    ...this.cart.bundleLines(),
    ...this.cart.proposedLines(),
  ]);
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
      void this.countProposals(this.id());
    });
    const timer = setInterval(() => this.now.set(new Date()), CLOCK_TICK_MS);
    inject(DestroyRef).onDestroy(() => clearInterval(timer));
  }

  /** For the link 我提出的商品（N）; without an answer there is no link. */
  private async countProposals(id: string): Promise<void> {
    this.proposalCount.set(0);
    await this.auth.whenReady();
    if (!this.auth.isAuthenticated()) return;
    try {
      const { total } = await this.groupBuys.listMyProposals(id, 0, 1);
      if (id === this.id()) this.proposalCount.set(total);
    } catch {
      // The page is about ordering; it goes on without the link.
    }
  }

  /** 提出商品: a guest signs in first, keeping what they chose. */
  protected propose(): void {
    const gb = this.groupBuy();
    if (!gb) return;
    const target = `/g/${gb.id}/proposals/new`;
    if (!this.auth.isAuthenticated()) {
      this.cart.stash('');
      void this.router.navigate(['/login'], { queryParams: { redirect: target } });
      return;
    }
    void this.router.navigateByUrl(target);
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
