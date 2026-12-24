import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router } from '@angular/router';

import { PricingMode } from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { estimatedGoods, GroupBuyCart, totalCount } from '../../core/groupbuy/cart';
import { formatTwd } from '../../core/groupbuy/money-format';
import { UiButton } from '../../shared/ui/button/button';
import { UiIcon } from '../../shared/ui/icon/icon';
import { UiPage, UiPageHeader } from '../../shared/ui/page/page';
import { UiSkeleton } from '../../shared/ui/skeleton/skeleton';
import { UiLoadError, UiNotFound } from '../../shared/ui/state-card/state-card';
import { UiTag } from '../../shared/ui/tag/tag';
import { PriceLabelComponent } from './price-label';
import { BundleProductComponent } from './bundle-product';
import { ProductImageComponent } from './product-image';
import {
  bundlePrice,
  externalLink,
  isOpen,
  isPlainProduct,
  nextStepLabel,
  nextStepPath,
  openBundleCount,
  priceParts,
  productCount,
  stateTone,
  stripView,
  summaryLines,
} from './shop';
import { GroupBuyShop } from './shop.store';
import { SpecChoiceComponent } from './spec-choice';
import { pageSubject } from '../../core/layout/page-title';
import { UiBottomBar } from '../../shared/ui/bottom-bar/bottom-bar';

/**
 * /g/:id/p/:productId, the product detail: big picture,
 * description, source link and every spec with a stepper, on the same
 * selection as the list, so going back shows the same quantities. A bundle
 * product has its opened bundles instead (app-bundle-product).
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
    UiTag,
    BundleProductComponent,
    PriceLabelComponent,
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
    return !!p && !p.bundle && isPlainProduct(p);
  });
  protected readonly price = computed(() => {
    const p = this.product();
    if (!p) return { lead: '', amount: '' };
    if (!p.bundle) return priceParts(p, this.cart.vip());
    const currency = this.shop.groupBuy()?.settings?.sourceCurrency;
    return bundlePrice(p, this.cart.vip(), currency);
  });
  /** 最多 4 套，已開 2 套 of a bundle product; empty for an ordinary one. */
  protected readonly bundleNote = computed(() => {
    const p = this.product();
    if (!p?.bundle) return '';
    const n = openBundleCount(p);
    return `最多 ${p.bundle.maxBundles} 套，${n > 0 ? `已開 ${n} 套` : '還沒有人開套'}`;
  });
  /** The ordering steps, while a claim or an opening waits for them. */
  protected readonly next = computed(() => {
    const gb = this.shop.groupBuy();
    if (!gb || this.closed()) return null;
    if (this.cart.pendingClaims().length + this.cart.openings().length === 0) return null;
    const order = this.shop.order();
    return { label: nextStepLabel(gb, order), path: nextStepPath(gb, order) };
  });
  protected readonly source = computed(() => externalLink(this.product()?.sourceUrl ?? ''));
  /** Said under the name only once nobody can order: 已截止 無法再下單. */
  protected readonly state = computed(() => {
    const gb = this.shop.groupBuy();
    if (!gb || !this.closed()) return null;
    const view = stripView(gb, new Date());
    return { label: view.label, tone: stateTone(view), words: view.headline };
  });
  /** What the bar counts: the choice while open, what was ordered once closed. */
  private readonly picked = computed(() =>
    this.closed() ? this.cart.ordered() : this.cart.quantities(),
  );
  /** Whether the member ordered any of this product: without it a closed bar has nothing to count. */
  protected readonly orderedHere = computed(() => {
    const p = this.product();
    if (!p) return false;
    return (
      productCount(p, this.cart.ordered()) > 0 ||
      this.cart.bundleLines().some((l) => p.specs.some((s) => s.id === l.specId))
    );
  });
  /** Whole-order pricing converts the order once: no line or product has a price of its own. */
  private readonly wholeOrder = computed(
    () => this.shop.groupBuy()?.settings?.pricingMode === PricingMode.WHOLE_ORDER,
  );
  /** 這項商品已選 1 件 · NT$320 (已訂 once closed) */
  protected readonly productLine = computed(() => {
    const p = this.product();
    if (!p) return '';
    const amount = summaryLines([p], this.picked(), this.cart.vip(), this.cart.order()).reduce(
      (s, l) => s + l.amount,
      0n,
    );
    const verb = this.closed() ? '已訂' : '已選';
    const note = this.wholeOrder() ? '（估計）' : '';
    return `這項商品${verb} ${productCount(p, this.picked())} 件 · ${formatTwd(amount)}${note}`;
  });
  /** 共 4 件 NT$1,240 */
  protected readonly totalLine = computed(() => {
    const goods = this.closed()
      ? estimatedGoods(
          this.picked(),
          this.shop.products(),
          this.cart.vip(),
          this.cart.order(),
          this.shop.proposedProducts(),
        )
      : this.cart.estimate();
    // As the shop page's bar: the saved proxy fee, or a word that it is left out.
    const fee = this.cart.savedProxyFee();
    // An unchanged order's total is the server's, not an estimate.
    const estimated = this.wholeOrder() && !this.closed() && this.cart.changed();
    const notes = [
      estimated ? '估計' : '',
      fee > 0n ? '含代購費' : '',
      this.cart.proxyFeeApart() ? '代購費另計' : '',
    ].filter(Boolean);
    const note = notes.length > 0 ? `（${notes.join('，')}）` : '';
    const apart = [...this.cart.bundleLines(), ...this.cart.proposedLines()];
    const count = apart.reduce((n, l) => n + l.quantity, totalCount(this.picked()));
    return `共 ${count} 件 ${formatTwd(goods + fee)}${note}`;
  });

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

  protected go(path: string): void {
    void this.router.navigateByUrl(path);
  }
}
