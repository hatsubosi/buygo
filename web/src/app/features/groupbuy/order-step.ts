import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';

import { UiPage, UiPageHeader } from '../../shared/ui/page/page';
import { UiBottomBar } from '../../shared/ui/bottom-bar/bottom-bar';

export type OrderStepKey = 'items' | 'notice' | 'checkout' | 'confirm';

const STEP_LABELS: Record<OrderStepKey, string> = {
  items: '選商品',
  notice: '注意事項',
  checkout: '取貨與聯絡',
  confirm: '確認送出',
};

/**
 * The frame of the ordering steps: the
 * link back one step, the title, the numbered steps, the content, and a bar
 * fixed at the bottom (`[stepFooter]`). A single centred column, at most 640
 * wide on a computer (frontend.md 團購頁的規則). The order's own pages
 * (the order page and the payment page) use it without steps, with `[stepTags]` under the
 * title, and without the bar when `footer` is false.
 */
@Component({
  selector: 'app-order-step',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiBottomBar, UiPage, UiPageHeader],
  template: `
    <ui-page>
      <div class="content">
        <ui-page-header
          [backLabel]="backLabel()"
          [backLink]="backLink()"
          [heading]="title()"
          [big]="!step()"
        >
          <ng-content select="[stepTags]" />
          @if (step() && withNotice() !== null) {
            <ol class="steps" aria-label="下單步驟">
              @for (s of steps(); track s.key; let i = $index) {
                <li
                  [class.current]="s.key === step()"
                  [attr.aria-current]="s.key === step() ? 'step' : null"
                >
                  {{ i + 1 }} {{ s.label }}
                </li>
              }
            </ol>
          }
        </ui-page-header>
        <ng-content />
      </div>
    </ui-page>
    @if (footer()) {
      <div class="bar" uiBottomBar>
        <div class="bar__inner"><ng-content select="[stepFooter]" /></div>
      </div>
    }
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
  /** Whether the bar fixed at the bottom shows. */
  readonly footer = input(true);

  protected readonly steps = computed(() =>
    (['items', 'notice', 'checkout', 'confirm'] as const)
      .filter((k) => k !== 'notice' || this.withNotice())
      .map((key) => ({ key, label: STEP_LABELS[key] })),
  );
}
