import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';

import { formatTwd, groupDigits } from '../../core/groupbuy/money-format';
import { UiBottomBar } from '../../shared/ui/bottom-bar/bottom-bar';
import { UiButton } from '../../shared/ui/button/button';
import type { SummaryLine } from './shop';

/**
 * What is chosen and the way on (frontend.md 團購頁的規則): a column fixed on
 * the right on a computer (ShopDesktop), a bar fixed at the bottom below
 * 900px wide (G2Violet). The amount comes from price_final, so it says 估計.
 */
@Component({
  selector: 'app-cart-summary',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiBottomBar, UiButton],
  template: `
    <aside class="side" aria-label="已選商品">
      <h2>已選 {{ count() }} 件</h2>
      @for (line of lines(); track line.specId) {
        <div class="line">
          <span>{{ line.name }} ×{{ line.quantity }}</span>
          <span class="num">{{ digits(line.amount) }}</span>
        </div>
      }
      <div class="total">
        <span class="strong">商品小計（估計）</span>
        <span class="big">{{ amount() }}</span>
      </div>
      @if (!closed()) {
        <span class="hint">運費在下一步選取貨方式後加上。</span>
      }
      <button
        uiButton="primary"
        type="button"
        class="go"
        [disabled]="actionDisabled()"
        (click)="action.emit()"
      >
        {{ actionLabel() }}
      </button>
    </aside>
    <div class="bar" uiBottomBar role="region" aria-label="已選商品">
      <span class="sum">
        <span class="hint">{{ count() }} 件 · {{ closed() ? '估計' : '估計，未含運費' }}</span>
        <span class="big">{{ amount() }}</span>
      </span>
      <button
        uiButton="primary"
        type="button"
        [disabled]="actionDisabled()"
        (click)="action.emit()"
      >
        {{ actionLabel() }}
      </button>
    </div>
  `,
  styleUrl: './cart-summary.css',
})
export class CartSummaryComponent {
  readonly lines = input.required<readonly SummaryLine[]>();
  readonly count = input.required<number>();
  readonly estimate = input.required<bigint>();
  readonly actionLabel = input.required<string>();
  readonly actionDisabled = input(false);
  /** The group buy no longer takes changes: no word about the next step. */
  readonly closed = input(false);
  readonly action = output<void>();

  protected readonly amount = computed(() => formatTwd(this.estimate()));

  protected digits(amount: bigint): string {
    return groupDigits(amount.toString());
  }
}
