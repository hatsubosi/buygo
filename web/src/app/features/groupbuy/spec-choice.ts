import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';

import type { Product, ProductSpec } from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { GroupBuyCart } from '../../core/groupbuy/cart';
import { formatTwd } from '../../core/groupbuy/money-format';
import { UiIcon } from '../../shared/ui/icon/icon';
import { UiStepper } from '../../shared/ui/stepper/stepper';
import { externalLink, maxReasonText, specNote } from './shop';

/**
 * One spec with its quantity stepper: a cell on the product list that lights
 * up once some are chosen, or a row of the list on the product's page
 * (`detailed`: with its price and source link; the list lights the row). A
 * plain product's default spec shows no name. The quantity is the shared
 * GroupBuyCart's.
 */
@Component({
  selector: 'app-spec-choice',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiStepper, UiIcon],
  host: {
    class: 'spec',
    '[class.spec--chosen]': 'qty() > 0 && !detailed()',
    '[class.is-lit]': 'qty() > 0 && detailed()',
    '[class.spec--sold-out]': 'dimmed()',
    '[class.spec--named]': 'named()',
    '[class.spec--detailed]': 'detailed()',
  },
  template: `
    <div class="row">
      @if (named() || detailed()) {
        <div class="body">
          @if (named()) {
            <span class="name">{{ spec().name }}</span>
          }
          <span class="note">{{ note() }}</span>
          @if (detailed() && source(); as link) {
            <a class="source" [href]="link.href" target="_blank" rel="noopener noreferrer">
              來源連結 · {{ link.domain }}
              <ui-icon name="external" />
            </a>
          }
        </div>
      }
      <ui-stepper
        [value]="qty()"
        (valueChange)="choose($event)"
        [min]="bounds().min"
        [max]="max()"
        [maxReason]="reason()"
        [disabled]="closed()"
        [fill]="named() && !detailed()"
        [itemName]="itemName()"
        [label]="itemName() + ' 數量'"
      />
    </div>
  `,
  styleUrl: './spec-choice.css',
})
export class SpecChoiceComponent {
  private readonly cart = inject(GroupBuyCart);

  readonly product = input.required<Product>();
  readonly spec = input.required<ProductSpec>();
  /** No quantity can change: the group buy is not open. */
  readonly closed = input(false);
  /** The product detail: the spec's own price and source link. */
  readonly detailed = input(false);

  protected readonly named = computed(() => !this.spec().isDefault && !!this.spec().name);
  protected readonly itemName = computed(() =>
    this.named() ? this.spec().name : this.product().name,
  );
  protected readonly qty = computed(() => this.cart.quantities().get(this.spec().id) ?? 0);
  protected readonly bounds = computed(() => this.cart.bounds(this.spec().id));
  protected readonly max = computed(() => this.bounds().max ?? null);
  /** Nothing to explain while no quantity can change at all. */
  protected readonly reason = computed(() => (this.closed() ? '' : maxReasonText(this.bounds())));
  protected readonly note = computed(() =>
    this.detailed()
      ? `${formatTwd(this.spec().priceFinal)} · ${specNote(this.spec())}`
      : specNote(this.spec()),
  );
  /** Nobody may add any: 已售完 and none of it is the member's. */
  protected readonly dimmed = computed(() => this.max() === 0);
  protected readonly source = computed(() => externalLink(this.spec().sourceUrl));

  protected choose(qty: number): void {
    this.cart.set(this.spec().id, qty);
  }
}
