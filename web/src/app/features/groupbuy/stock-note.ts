import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';

import type { ProductSpec } from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { UiTag } from '../../shared/ui/tag/tag';
import { availabilityText, isLowStock, limitNote } from './shop';

/**
 * What is left of a spec, in one line: 剩 12 · 每人限購 2, with `lead` before
 * it (the spec's price on the product's page). With 5 or fewer left, 剩 N is a
 * yellow tag (frontend.md 團購頁), unless `quiet`: once nobody can order, few
 * left is no news.
 */
@Component({
  selector: 'app-stock-note',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiTag],
  template: `
    <span class="lead">{{ lead() }}</span>
    @if (low()) {
      <ui-tag tone="warn">{{ stock() }}</ui-tag>
    } @else {
      <span>{{ stock() }}</span>
    }
    <span>{{ limit() }}</span>
  `,
  // The price and its 「VIP 價」 stay together.
  styles: '.lead { white-space: nowrap; }',
})
export class StockNoteComponent {
  readonly spec = input.required<ProductSpec>();
  readonly lead = input('');
  readonly quiet = input(false);

  protected readonly stock = computed(() => availabilityText(this.spec()));
  protected readonly limit = computed(() => limitNote(this.spec()));
  protected readonly low = computed(() => !this.quiet() && isLowStock(this.spec()));
}
