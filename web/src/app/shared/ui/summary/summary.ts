import { ChangeDetectionStrategy, Component, booleanAttribute, input } from '@angular/core';

import { UiKeptTextComponent } from '../kept-text/kept-text';

/**
 * A few amounts and what they add up to, as one sheet: what is chosen, what
 * an order costs. `heading` names it, with a text link at its right if
 * there is one thing to change about it (`[uiSummaryAction]`); the lines are
 * `ui-summary-line`; what there is to press about it goes in `[uiSummaryFoot]`. On a computer it sits
 * in the side column of `ui-columns`; a phone shows the total in the bottom
 * bar instead, which is the page's to draw.
 */
@Component({
  selector: 'ui-summary',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (heading(); as text) {
      <header>
        <h2>{{ text }}</h2>
        <ng-content select="[uiSummaryAction]" />
      </header>
    }
    <ng-content />
    <div class="foot"><ng-content select="[uiSummaryFoot]" /></div>
  `,
  styles: `
    :host {
      display: block;
      border: 1px solid var(--line);
      border-radius: var(--radius-card);
      background: var(--surface);
    }
    header {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 12px;
      min-height: 48px;
      padding: 0 14px;
      border-bottom: 1.5px solid var(--edge);
    }
    h2 {
      margin: 0;
      font-size: 16px;
      font-weight: 700;
    }
    .foot {
      display: flex;
      flex-direction: column;
      gap: 10px;
      padding: 4px 14px 14px;
    }
    .foot:empty {
      display: none;
    }
  `,
})
export class UiSummary {
  readonly heading = input('');
}

/**
 * One line of `ui-summary`: `label` at the left, `value` at the right; a
 * note can go inside, under the label. `sum` is the total (a heavier line
 * over it, a large number); `warn` is a line the member has to see (amber).
 * The host's classes are `is-sum` and `is-warn`: a page's own `.sum` rule
 * reaches a host element in its template.
 */
@Component({
  selector: 'ui-summary-line',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiKeptTextComponent],
  host: { '[class.is-sum]': 'sum()', '[class.is-warn]': 'warn()' },
  template: `<span class="label"
      ><ui-kept-text [text]="label()" /><span class="note"><ng-content /></span></span
    ><span class="value">{{ value() }}</span>`,
  styles: `
    :host {
      display: flex;
      justify-content: space-between;
      gap: 12px;
      padding: 9px 14px;
      border-top: 1px solid var(--line);
      line-height: 1.45;
    }
    :host(:first-child),
    header + :host {
      border-top: 0;
    }
    .label {
      min-width: 0;
      overflow-wrap: anywhere;
    }
    .note {
      display: block;
      color: var(--text-muted);
      font-size: 13px;
    }
    .note:empty {
      display: none;
    }
    .value {
      flex: none;
    }
    :host(.is-sum) {
      align-items: baseline;
      padding-top: 12px;
      border-top: 1.5px solid var(--edge);
      font-weight: 700;
    }
    :host(.is-sum) .value {
      font-size: var(--summary-sum-size, 30px);
      line-height: 1;
    }
    :host(.is-warn) {
      border-top: 0;
      background: var(--warn-bg);
      font-weight: 700;
    }
  `,
})
export class UiSummaryLine {
  readonly label = input.required<string>();
  readonly value = input('');
  readonly sum = input(false, { transform: booleanAttribute });
  readonly warn = input(false, { transform: booleanAttribute });
}
