import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { RouterLink } from '@angular/router';

import type { Product } from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { claimedOfSpecInOrder, GroupBuyCart } from '../../core/groupbuy/cart';
import { UiKeptTextComponent } from '../../shared/ui/kept-text/kept-text';
import { UiTag } from '../../shared/ui/tag/tag';
import { ProductImageComponent } from './product-image';
import { PriceLabelComponent } from './price-label';
import {
  bundlePrice,
  claimablePieces,
  heldNote,
  isPlainProduct,
  openBundleCount,
  priceParts,
  productCount,
  specsInColumns,
} from './shop';
import { SpecChoiceComponent } from './spec-choice';
import { StockNoteComponent } from './stock-note';

/**
 * One product as a row of the group-buy page: picture, name and price, then
 * its specs, each with a stepper. A product without variants has its stepper
 * in the row itself and no spec choice (A-1e); choosing some lights the whole
 * row, while a product with specs lights the chosen spec and says 已選 N
 * (已訂 N once the group buy is not open: then it is what the member ordered).
 * The name and the picture open the product's page; 詳情 is there as well
 * where there is room for it (from 900px). A bundle product has no stepper:
 * its pieces are claimed in a named bundle, so the row says what one costs,
 * how many are open and how many pieces are still to be had.
 */
@Component({
  selector: 'app-product-card',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    UiKeptTextComponent,
    RouterLink,
    PriceLabelComponent,
    ProductImageComponent,
    SpecChoiceComponent,
    StockNoteComponent,
    UiTag,
  ],
  host: {
    '[class.plain]': 'plain()',
    '[class.is-lit]': 'plain() && chosen() > 0',
    '[class.bundle]': 'bundle()',
    '[attr.data-testid]': '"product-" + product().id',
  },
  template: `
    <a class="thumb" [routerLink]="detailLink()" tabindex="-1" aria-hidden="true">
      <app-product-image
        [itemId]="product().id"
        [url]="product().imageUrl"
        [name]="product().name"
      />
    </a>
    <h2 class="title">
      <a class="ui-hit" [routerLink]="detailLink()">{{ product().name }}</a>
    </h2>
    <p class="meta">
      <app-price-label class="price" [price]="price()" />
      @if (bundle()) {
        <ui-tag tone="neutral">套組</ui-tag>
        <span class="stock" data-testid="opened">{{ opened() }}</span>
      }
      @if (plain()) {
        <span class="stock">
          <app-stock-note [spec]="product().specs[0]" [quiet]="closed()" />
        </span>
      }
      <a
        class="more ui-hit"
        [routerLink]="detailLink()"
        [attr.aria-label]="product().name + ' 的詳情'"
        >詳情</a
      >
    </p>
    @if (plain()) {
      @for (note of held(); track note) {
        <p class="held"><ui-kept-text [text]="note" /></p>
      }
    }
    @if (plain()) {
      <app-spec-choice
        class="end"
        [product]="product()"
        [spec]="product().specs[0]"
        [closed]="closed()"
      />
    } @else if (!bundle() && chosen() > 0) {
      <ui-tag class="end picked" tone="selected"
        >{{ closed() ? '已訂' : '已選' }} {{ chosen() }}</ui-tag
      >
    } @else if (bundle() && claimed() > 0) {
      <ui-tag class="end picked" tone="selected">你認領了 {{ claimed() }} 個</ui-tag>
    }
    @if (!plain() && !bundle()) {
      <div class="specs" [class.specs--rows]="!columns()" data-testid="specs">
        @for (spec of product().specs; track spec.id) {
          <app-spec-choice [product]="product()" [spec]="spec" [closed]="closed()" />
        }
      </div>
      @for (note of held(); track note) {
        <p class="held"><ui-kept-text [text]="note" /></p>
      }
    }
  `,
  styleUrl: './product-card.css',
})
export class ProductCardComponent {
  private readonly cart = inject(GroupBuyCart);

  readonly groupBuyId = input.required<string>();
  readonly product = input.required<Product>();
  readonly closed = input(false);
  /** The group buy's currency, for a bundle's original price. */
  readonly sourceCurrency = input('');

  protected readonly detailLink = computed(() => ['/g', this.groupBuyId(), 'p', this.product().id]);
  protected readonly bundle = computed(() => !!this.product().bundle);
  protected readonly plain = computed(() => !this.bundle() && isPlainProduct(this.product()));
  protected readonly columns = computed(() => specsInColumns(this.product()));
  protected readonly price = computed(() =>
    this.bundle()
      ? bundlePrice(this.product(), this.cart.vip(), this.sourceCurrency())
      : priceParts(this.product(), this.cart.vip()),
  );
  protected readonly opened = computed(() => {
    const n = openBundleCount(this.product());
    if (n === 0) return '還沒有人開套';
    const left = this.closed() ? 0 : claimablePieces(this.product());
    return left > 0 ? `已開 ${n} 套，還有 ${left} 個可以認領` : `已開 ${n} 套`;
  });
  /**
   * Held pieces at another price, a line for each spec that has some, with
   * the spec's name when it has one. Said by the card because a spec's cell
   * is too narrow for the sentence.
   */
  protected readonly held = computed(() =>
    this.product()
      .specs.map((spec) => ({ spec, note: heldNote(this.cart.heldAtOtherPrice(spec.id)) }))
      .filter((line) => line.note)
      .map((line) => (line.spec.name ? `${line.spec.name}：${line.note}` : line.note)),
  );
  /** How many of it: chosen while open, ordered once nothing can change. */
  protected readonly chosen = computed(() =>
    productCount(this.product(), this.closed() ? this.cart.ordered() : this.cart.quantities()),
  );
  /**
   * How many pieces of a bundle product the member claimed over its bundles:
   * with what waits in the cart while open, from the order once closed.
   */
  protected readonly claimed = computed(() =>
    this.product().specs.reduce(
      (n, spec) =>
        n +
        (this.closed()
          ? claimedOfSpecInOrder(this.cart.order(), spec.id)
          : this.cart.claimedOfSpec(spec.id)),
      0,
    ),
  );
}
