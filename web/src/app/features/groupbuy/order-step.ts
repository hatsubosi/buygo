import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';

import { UiBottomBar } from '../../shared/ui/bottom-bar/bottom-bar';
import { UiPage, UiPageHeader } from '../../shared/ui/page/page';
import { UiSteps } from '../../shared/ui/steps/steps';

export type OrderStepKey = 'items' | 'notice' | 'checkout' | 'confirm';

const STEP_LABELS: Record<OrderStepKey, string> = {
  items: '選商品',
  notice: '注意事項',
  checkout: '取貨與聯絡',
  confirm: '確認送出',
};

/**
 * The frame of the ordering steps: the link back one step, the title, what
 * goes under the title (`[stepTags]`), the line of steps, the content, and
 * the bar with what to press (`[stepFooter]`).
 *
 * A page that is one column (the notice, the order's own pages) is at most
 * 640 wide and centred; its bar is fixed at the bottom on a phone and the
 * last thing in the column from 900px. A `wide` page lays itself out in two
 * columns and puts what to press in its side column from 900px, so there the
 * bar is gone. `bar` is how the bar is laid out: a full-width button
 * (`column`) or an amount and a button (`row`).
 *
 * The order's own pages (the order page and the payment page) use it without
 * steps, and without the bar when `footer` is false.
 */
@Component({
  selector: 'app-order-step',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiBottomBar, UiPage, UiPageHeader, UiSteps],
  template: `
    <ui-page>
      <div class="content" [class.content--wide]="wide()">
        <ui-page-header
          [backLabel]="backLabel()"
          [backLink]="backLink()"
          [heading]="title()"
          [big]="big() ?? !step()"
        >
          <ng-content select="[stepTags]" />
        </ui-page-header>
        @if (step() && withNotice() !== null) {
          <ui-steps class="steps" label="下單步驟" [steps]="labels()" [current]="current()" />
        }
        <ng-content />
        @if (footer()) {
          <div class="bar" [class.bar--side]="wide()" [uiBottomBar]="bar()">
            <ng-content select="[stepFooter]" />
          </div>
        }
      </div>
    </ui-page>
  `,
  styleUrl: './order-step.css',
})
export class OrderStepComponent {
  readonly title = input.required<string>();
  /** The step this page is; empty for the order's own pages, which show no steps. */
  readonly step = input<OrderStepKey | ''>('');
  readonly backLabel = input.required<string>();
  readonly backLink = input.required<string>();
  /** Whether this order goes through the notice page; null until known, with no steps shown. */
  readonly withNotice = input<boolean | null>(null);
  /** Whether the bar with what to press shows. */
  readonly footer = input(true);
  /** Two columns of the page's own; from 900px what to press is in its side column. */
  readonly wide = input(false);
  /** The large title of a page about one order; by default every page that is not a step. */
  readonly big = input<boolean | null>(null);
  readonly bar = input<'row' | 'column'>('column');

  private readonly steps = computed(() =>
    (['items', 'notice', 'checkout', 'confirm'] as const).filter(
      (k) => k !== 'notice' || this.withNotice(),
    ),
  );
  protected readonly labels = computed(() => this.steps().map((k) => STEP_LABELS[k]));
  protected readonly current = computed(() => {
    const step = this.step();
    return step ? this.steps().indexOf(step) : -1;
  });
}
