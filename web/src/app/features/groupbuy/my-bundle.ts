import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';

import type { OrderItem, OwnedBundle, Product } from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { formatTwd } from '../../core/groupbuy/money-format';
import { inSubItemOrder } from '../../core/groupbuy/sub-item-order';
import { UiButton } from '../../shared/ui/button/button';
import { UiKeptTextComponent } from '../../shared/ui/kept-text/kept-text';
import { UiSheet } from '../../shared/ui/sheet/sheet';
import { UiTag } from '../../shared/ui/tag/tag';
import { bundleStateText, cannotCancelText } from './bundle';
import { itemRows } from './my-order';

/**
 * One bundle the member owns, on their order: what they claimed, what fell or
 * will fall to them, and the three amounts as the server has them (nothing is
 * added up here), with 取消這一套 or why it cannot be. Listed with no claim
 * of theirs too.
 */
@Component({
  selector: 'app-my-bundle',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiButton, UiKeptTextComponent, UiSheet, UiTag],
  template: `
    <ui-sheet [heading]="title()" padded>
      @if (state()) {
        <p class="state" data-testid="state">{{ state() }}</p>
      }
      <div class="group" data-testid="claimed">
        <h3>
          <span>你認領的</span><span>{{ claimedAmount() }}</span>
        </h3>
        <ul>
          @for (row of claimedRows(); track row.specId) {
            <li>
              <span class="text">
                <strong><ui-kept-text [text]="row.name + ' ×' + row.quantity" /></strong>
                <span class="muted">{{ row.priceLine }}</span>
              </span>
              <span class="tags">
                @for (t of row.tags; track t.label) {
                  <ui-tag [tone]="t.tone">{{ t.label }}</ui-tag>
                }
              </span>
            </li>
          }
        </ul>
      </div>
      <div class="group" data-testid="fallen">
        <h3>
          <span>沒人認領、歸你的</span><span>{{ fallAmount() }}</span>
        </h3>
        @if (waiting(); as words) {
          <p>{{ words }}</p>
        }
        <ul>
          @for (row of fallenRows(); track row.specId) {
            <li>
              <span class="text">
                <strong><ui-kept-text [text]="row.name + ' ×' + row.quantity" /></strong>
                <span class="muted">{{ row.priceLine }}</span>
              </span>
              <span class="tags">
                @for (t of row.tags; track t.label) {
                  <ui-tag [tone]="t.tone">{{ t.label }}</ui-tag>
                }
              </span>
            </li>
          }
        </ul>
      </div>
      <p class="total" data-testid="total">
        <span>這一套你要付</span><strong>{{ total() }}</strong>
      </p>
      @if (owned().canCancel) {
        <button uiButton="danger" size="small" type="button" (click)="cancelBundle.emit()">
          取消這一套
        </button>
      } @else if (reason()) {
        <p class="muted" data-testid="cannot-cancel">{{ reason() }}</p>
      }
    </ui-sheet>
  `,
  styles: `
    h3,
    .total {
      display: flex;
      justify-content: space-between;
      gap: 12px;
      margin: 8px 0 4px;
      font-size: 15px;
    }
    ul {
      margin: 0;
      padding: 0;
      list-style: none;
    }
    li {
      display: flex;
      justify-content: space-between;
      gap: 8px;
      padding: 6px 0;
      border-top: 1px solid var(--line);
      overflow-wrap: anywhere;
    }
    /* As 貨到哪了: the name wraps beside the tags, which stay at the right. */
    .text {
      display: flex;
      flex: 1;
      flex-direction: column;
      min-width: 0;
    }
    .tags {
      display: flex;
      flex: none;
      flex-direction: column;
      align-items: flex-end;
      gap: 4px;
    }
    .total {
      padding-top: 8px;
      border-top: 1.5px solid var(--edge);
    }
    .state {
      margin: 0;
      font-weight: 700;
    }
    .muted {
      color: var(--text-muted);
      font-size: 13px;
    }
  `,
})
export class MyBundleComponent {
  readonly owned = input.required<OwnedBundle>();
  /** The order's items; those of this bundle are listed here. */
  readonly items = input.required<readonly OrderItem[]>();
  /** The group buy's products: their sub-items give the lines their order. */
  readonly products = input<readonly Product[]>([]);
  /** Whether the group buy takes changes. */
  readonly open = input.required<boolean>();
  readonly cancelBundle = output<void>();

  private readonly mine = computed(() =>
    this.items().filter((i) => i.bundleId === this.owned().bundleId),
  );
  protected readonly title = computed(
    () => `${this.owned().productName}・第 ${this.owned().number} 套`,
  );
  protected readonly claimedRows = computed(() => this.rows(false));
  protected readonly fallenRows = computed(() => this.rows(true));
  protected readonly state = computed(() => {
    const o = this.owned();
    return bundleStateText({ failed: false, settled: o.settled || o.ordered }, this.open());
  });
  /** Before the settlement nothing has fallen yet: say what will. */
  protected readonly waiting = computed(() => {
    const o = this.owned();
    if (o.settled) return '';
    return this.open()
      ? `截止時沒人認領的會歸你：${o.unclaimed} 個，${formatTwd(o.fallAmount)}。`
      : `正在結算，會歸你 ${o.unclaimed} 個，${formatTwd(o.fallAmount)}`;
  });
  protected readonly claimedAmount = computed(() => formatTwd(this.owned().claimedAmount));
  protected readonly fallAmount = computed(() => formatTwd(this.owned().fallAmount));
  protected readonly total = computed(() => formatTwd(this.owned().ownerTotal));
  protected readonly reason = computed(() => cannotCancelText(this.owned(), this.open()));

  /** The claimed or the fallen lines, named by the sub-item: the heading names the rest. */
  private rows(fallback: boolean) {
    const items = this.mine().filter((i) => i.bundleFallback === fallback);
    return inSubItemOrder(itemRows(items), this.products()).map((row) => ({
      ...row,
      name: items.find((i) => i.specId === row.specId)?.specName || row.name,
    }));
  }
}
