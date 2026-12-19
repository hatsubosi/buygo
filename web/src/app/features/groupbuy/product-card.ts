import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';
import { RouterLink } from '@angular/router';

import type { Product } from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { GroupBuyCart } from '../../core/groupbuy/cart';
import { ProductImageComponent } from './product-image';
import { isPlainProduct, priceLabel, productCount, specNote, specsInColumns } from './shop';
import { SpecChoiceComponent } from './spec-choice';

/**
 * One product on the group-buy page (phone and computer): picture, name,
 * price and 詳情, then its specs, each with a stepper. A product without
 * variants has its stepper in the product row and no spec choice (A-1e).
 */
@Component({
  selector: 'app-product-card',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, ProductImageComponent, SpecChoiceComponent],
  host: {
    class: 'card',
    '[class.card--chosen]': 'plain() && chosen() > 0',
    '[attr.data-testid]': '"product-" + product().id',
  },
  template: `
    <a class="thumb" [routerLink]="detailLink()" [attr.aria-label]="product().name + ' 的詳情'">
      <app-product-image [itemId]="product().id" [url]="product().imageUrl" />
    </a>
    <div class="head">
      <div class="title">
        <h2>{{ product().name }}</h2>
        <span class="sub">
          <span class="price">{{ price() }}</span>
          · {{ subNote() }}
          <a class="ui-hit" [routerLink]="detailLink()">詳情</a>
        </span>
      </div>
      @if (plain()) {
        <app-spec-choice [product]="product()" [spec]="product().specs[0]" [closed]="closed()" />
      } @else if (chosen() > 0) {
        <span class="chosen">已選 {{ chosen() }}</span>
      }
    </div>
    @if (!plain()) {
      <div class="specs" [class.specs--rows]="!columns()" data-testid="specs">
        @for (spec of product().specs; track spec.id) {
          <app-spec-choice [product]="product()" [spec]="spec" [closed]="closed()" />
        }
      </div>
    }
  `,
  styleUrl: './product-card.css',
})
export class ProductCardComponent {
  private readonly cart = inject(GroupBuyCart);

  readonly groupBuyId = input.required<string>();
  readonly product = input.required<Product>();
  readonly closed = input(false);

  protected readonly detailLink = computed(() => ['/g', this.groupBuyId(), 'p', this.product().id]);
  protected readonly plain = computed(() => isPlainProduct(this.product()));
  protected readonly columns = computed(() => specsInColumns(this.product()));
  protected readonly price = computed(() => priceLabel(this.product()));
  protected readonly subNote = computed(() =>
    this.plain() ? specNote(this.product().specs[0]) : `${this.product().specs.length} 種規格`,
  );
  protected readonly chosen = computed(() => productCount(this.product(), this.cart.quantities()));
}
