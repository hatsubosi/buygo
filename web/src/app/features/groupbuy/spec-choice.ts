import { ChangeDetectionStrategy, Component, computed, inject, input } from '@angular/core';

import type { Product, ProductSpec } from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { GroupBuyCart, memberPrice } from '../../core/groupbuy/cart';
import { formatTwd } from '../../core/groupbuy/money-format';
import { UiKeptTextComponent } from '../../shared/ui/kept-text/kept-text';
import { UiIcon } from '../../shared/ui/icon/icon';
import { UiStepper } from '../../shared/ui/stepper/stepper';
import { externalLink, heldNote, maxReasonText, vipLead } from './shop';
import { StockNoteComponent } from './stock-note';

/**
 * One spec with its quantity stepper: a cell on the product list, or a row of
 * the list on the product's page (`detailed`: with its price and source
 * link). Either lights up once some are chosen (`.is-lit`, styles/lit.css). A
 * plain product's default spec shows no name, and on the list it has no cell
 * to light: its card does. The quantity is the shared
 * GroupBuyCart's. Once the group buy is not open nothing can change, so no
 * stepper is drawn: what the member ordered is written in its place (已訂 2).
 * Held pieces at another price are said in the row of the product's page; on
 * the list the card says it under the cells, which are too narrow for it.
 */
@Component({
  selector: 'app-spec-choice',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiStepper, UiIcon, UiKeptTextComponent, StockNoteComponent],
  host: {
    class: 'spec',
    '[class.is-lit]': 'shown() > 0 && (named() || detailed())',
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
          <span class="note">
            <app-stock-note [spec]="spec()" [lead]="lead()" [quiet]="closed()" />
          </span>
          @if (detailed() && held()) {
            <span class="note"><ui-kept-text [text]="held()" /></span>
          }
          @if (detailed() && source(); as link) {
            <a class="source" [href]="link.href" target="_blank" rel="noopener noreferrer">
              來源連結 · {{ link.domain }}
              <ui-icon name="external" />
            </a>
          }
        </div>
      }
      @if (!closed()) {
        <ui-stepper
          [value]="qty()"
          (valueChange)="choose($event)"
          [min]="bounds().min"
          [max]="max()"
          [maxReason]="reason()"
          [fill]="named() && !detailed()"
          [itemName]="itemName()"
          [label]="itemName() + ' 數量'"
        />
      } @else if (shown() > 0) {
        <span class="ordered">已訂 {{ shown() }}</span>
      }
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
  protected readonly held = computed(() => heldNote(this.cart.heldAtOtherPrice(this.spec().id)));
  protected readonly qty = computed(() => this.cart.quantities().get(this.spec().id) ?? 0);
  protected readonly bounds = computed(() => this.cart.bounds(this.spec().id));
  protected readonly max = computed(() => this.bounds().max ?? null);
  /** What lights the spec: the choice while open, what was ordered once closed. */
  protected readonly shown = computed(() =>
    this.closed() ? (this.cart.ordered().get(this.spec().id) ?? 0) : this.qty(),
  );
  protected readonly reason = computed(() => maxReasonText(this.bounds()));
  /** The spec's own price before what is left, on the product's page. */
  protected readonly lead = computed(() => {
    if (!this.detailed()) return '';
    const [spec, vip] = [this.spec(), this.cart.vip()];
    return `${vipLead(spec, vip)}${formatTwd(memberPrice(spec, vip))} · `;
  });
  /** Nobody may add any: 已售完 and none of it is the member's. */
  protected readonly dimmed = computed(() => this.max() === 0);
  protected readonly source = computed(() => externalLink(this.spec().sourceUrl));

  protected choose(qty: number): void {
    this.cart.set(this.spec().id, qty);
  }
}
