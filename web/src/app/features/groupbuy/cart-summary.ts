import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';

import { PROXY_FEE_APART } from '../../core/groupbuy/cart';
import { formatTwd, groupDigits } from '../../core/groupbuy/money-format';
import { UiBottomBar } from '../../shared/ui/bottom-bar/bottom-bar';
import { UiButton } from '../../shared/ui/button/button';
import { UiSummary, UiSummaryLine } from '../../shared/ui/summary/summary';
import { lineAmount, type SummaryLine } from './shop';

/**
 * What is chosen and the way on (frontend.md 團購頁的規則): a sheet in the
 * right column from 900px, a bar fixed at the bottom below that. The amount
 * comes from price_final, so it says 估計.
 */
@Component({
  selector: 'app-cart-summary',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiBottomBar, UiButton, UiSummary, UiSummaryLine],
  template: `
    <ui-summary class="side" role="region" aria-label="你選的商品" [heading]="heading()">
      @for (line of lines(); track line.specId + (line.bundleId ?? '')) {
        <ui-summary-line [label]="line.name + ' ×' + line.quantity" [value]="amountOf(line)" />
      }
      <ui-summary-line sum label="商品小計（估計）" [value]="subtotal()" />
      @if (proxyFee()) {
        <ui-summary-line label="代購費" [value]="digits(proxyFee())" />
      }
      @if (withProposed()) {
        <span uiSummaryFoot class="hint">含你提出的商品</span>
      }
      @if (proxyFeeApart()) {
        <span uiSummaryFoot class="hint">{{ apart }}</span>
      }
      @if (!closed() && withClaims()) {
        <span uiSummaryFoot class="hint">套組的認領到商品頁改</span>
      }
      @if (!closed()) {
        <span uiSummaryFoot class="hint">運費在下一步選取貨方式後加上。</span>
      }
      <button
        uiSummaryFoot
        uiButton="primary"
        type="button"
        class="go"
        [disabled]="actionDisabled()"
        (click)="action.emit()"
      >
        {{ actionLabel() }}
      </button>
    </ui-summary>
    <div class="bar" uiBottomBar="row" role="region" aria-label="你選的商品">
      <span class="sum">
        <span class="hint">{{ count() }} 件 · {{ barNote() }}</span>
        <span class="big">{{ amount() }}</span>
        @if (!closed() && withClaims()) {
          <span class="hint">套組的認領到商品頁改</span>
        }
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
  /** Some of the lines are products the member proposed. */
  readonly withProposed = input(false);
  /** The saved order's proxy fee, while the choice is as saved (GroupBuyCart.savedProxyFee). */
  readonly proxyFee = input(0n);
  /** The order has a proxy fee the amounts here leave out. */
  readonly proxyFeeApart = input(false);
  /** The group buy no longer takes changes: no word about the next step. */
  readonly closed = input(false);
  /** Whole-order pricing: a bundle claim is written without an amount. */
  readonly wholeOrder = input(false);
  readonly action = output<void>();

  protected readonly withClaims = computed(() => this.lines().some((l) => !!l.bundleId));

  /** 你選了 3 件 while choosing; once nothing can change it is what was ordered. */
  protected readonly heading = computed(() =>
    this.closed() ? `已訂 ${this.count()} 件` : `你選了 ${this.count()} 件`,
  );
  protected readonly apart = PROXY_FEE_APART;
  protected readonly subtotal = computed(() => formatTwd(this.estimate()));
  /** The phone's one figure: the goods and the saved proxy fee, never the shipping. */
  protected readonly amount = computed(() => formatTwd(this.estimate() + this.proxyFee()));
  protected readonly barNote = computed(() => {
    if (this.proxyFee()) return '估計，含代購費，未含運費';
    if (this.proxyFeeApart()) return '估計，未含運費與代購費';
    return this.closed() ? '估計' : '估計，未含運費';
  });

  protected amountOf(line: SummaryLine): string {
    return lineAmount(line, this.wholeOrder());
  }

  protected digits(amount: bigint): string {
    return groupDigits(amount.toString());
  }
}
