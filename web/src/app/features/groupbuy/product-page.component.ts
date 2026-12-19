import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router } from '@angular/router';

import { GroupBuyCart } from '../../core/groupbuy/cart';
import { formatTwd } from '../../core/groupbuy/money-format';
import { UiButton } from '../../shared/ui/button/button';
import { UiIcon } from '../../shared/ui/icon/icon';
import { UiPage, UiPageHeader } from '../../shared/ui/page/page';
import { UiSkeleton } from '../../shared/ui/skeleton/skeleton';
import { UiLoadError, UiNotFound } from '../../shared/ui/state-card/state-card';
import { ProductImageComponent } from './product-image';
import {
  externalLink,
  isOpen,
  isPlainProduct,
  priceLabel,
  productCount,
  summaryLines,
} from './shop';
import { GroupBuyShop } from './shop.store';
import { SpecChoiceComponent } from './spec-choice';
import { pageSubject } from '../../core/layout/page-title';
import { UiBottomBar } from '../../shared/ui/bottom-bar/bottom-bar';

/**
 * /g/:id/p/:productId, the product detail: big picture,
 * description, source link and every spec with a stepper, on the same
 * selection as the list, so going back shows the same quantities.
 */
@Component({
  selector: 'app-product-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    UiBottomBar,
    UiButton,
    UiIcon,
    UiPage,
    UiPageHeader,
    UiSkeleton,
    UiLoadError,
    UiNotFound,
    ProductImageComponent,
    SpecChoiceComponent,
  ],
  templateUrl: './product-page.component.html',
  styleUrl: './product-page.component.css',
})
export class ProductPageComponent {
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  protected readonly shop = inject(GroupBuyShop);
  protected readonly cart = inject(GroupBuyCart);

  protected readonly id = signal('');
  private readonly productId = signal('');

  /** The way back is named after where it goes: the group buy. */
  protected readonly backLabel = computed(
    () => this.shop.groupBuy()?.settings?.title || '回到商品清單',
  );
  protected readonly product = computed(() =>
    this.shop.products().find((p) => p.id === this.productId()),
  );
  protected readonly closed = computed(() => {
    const gb = this.shop.groupBuy();
    return !gb || !isOpen(gb, new Date());
  });
  protected readonly plain = computed(() => {
    const p = this.product();
    return !!p && isPlainProduct(p);
  });
  protected readonly price = computed(() => {
    const p = this.product();
    return p ? priceLabel(p) : '';
  });
  protected readonly source = computed(() => externalLink(this.product()?.sourceUrl ?? ''));
  /** 這項商品已選 1 件 · NT$320 */
  protected readonly productLine = computed(() => {
    const p = this.product();
    if (!p) return '';
    const amount = summaryLines([p], this.cart.quantities()).reduce((s, l) => s + l.amount, 0n);
    return `這項商品已選 ${productCount(p, this.cart.quantities())} 件 · ${formatTwd(amount)}`;
  });
  /** 共 4 件 NT$1,240 (估計) */
  protected readonly totalLine = computed(
    () => `共 ${this.cart.count()} 件 ${formatTwd(this.cart.estimate())}`,
  );

  constructor() {
    pageSubject(() => this.product()?.name, { alone: true });
    this.route.paramMap.pipe(takeUntilDestroyed()).subscribe((params) => {
      this.id.set(params.get('id') ?? '');
      this.productId.set(params.get('productId') ?? '');
      void this.shop.load(this.id());
    });
  }

  protected retry(): void {
    void this.shop.load(this.id());
  }

  protected back(): void {
    void this.router.navigate(['/g', this.id()]);
  }
}
