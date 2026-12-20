import { booleanAttribute, ChangeDetectionStrategy, Component, input } from '@angular/core';

/** One number of the block with what it is: 「待確認・轉帳」 NT$924. */
export interface UiDueFigure {
  label: string;
  value: string;
  /** Digits that are read one by one (後五碼) stand a little apart. */
  spaced?: boolean;
}

/**
 * An amount somebody has to deal with now: an amber block whose numbers are
 * the largest thing in it, because they get compared with a bank statement or
 * with cash in hand. Two numbers stand apart with a line between them, so that
 * an amount and five digits are never read as one. `note` is a quiet line
 * under them (when it was reported); `[uiDueActions]` holds what to do about
 * it, under the numbers on a phone and at their right from 768px.
 * `quiet` takes the amber away once it is dealt with, without moving anything.
 * `stacked` keeps what to do under the numbers at any width, for a narrow column.
 * `<ui-due [figures]="[{ label: '應補', value: 'NT$1,126' }]" />`
 */
@Component({
  selector: 'ui-due',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '[class.quiet]': 'quiet()', '[class.stacked]': 'stacked()' },
  template: `
    <div class="what">
      <dl>
        @for (f of figures(); track f.label) {
          <div>
            <dt>{{ f.label }}</dt>
            <dd [class.spaced]="f.spaced">{{ f.value }}</dd>
          </div>
        }
      </dl>
      @if (note()) {
        <p>{{ note() }}</p>
      }
    </div>
    <ng-content select="[uiDueActions]" />
  `,
  styles: `
    :host {
      display: grid;
      grid-template-columns: minmax(0, 1fr);
      gap: 10px;
      padding: 12px 14px;
      background: var(--warn-bg);
      color: var(--text);
    }
    :host(.quiet) {
      background: none;
    }
    dl {
      display: flex;
      flex-wrap: wrap;
      align-items: flex-end;
      gap: 6px 0;
      margin: 0;
    }
    dl > div + div {
      margin-left: 18px;
      padding-left: 18px;
      border-left-width: 1px;
      border-left-style: solid;
      border-left-color: color-mix(in srgb, var(--warn) 40%, transparent);
    }
    dt {
      color: var(--warn);
      font-size: 13px;
      font-weight: 700;
      line-height: 1.5;
    }
    :host(.quiet) dt {
      color: var(--text-muted);
    }
    dd {
      margin: 0;
      font-size: 26px;
      font-weight: 700;
      font-variant-numeric: tabular-nums;
      line-height: 1.15;
    }
    dd.spaced {
      letter-spacing: 0.06em;
    }
    p {
      margin: 4px 0 0;
      color: var(--text-muted);
      font-size: 13px;
    }
    @media (min-width: 768px) {
      :host(:not(.stacked)) {
        grid-template-columns: minmax(0, 1fr) auto;
        align-items: center;
      }
    }
  `,
})
export class UiDue {
  readonly figures = input.required<readonly UiDueFigure[]>();
  readonly note = input('');
  readonly quiet = input(false, { transform: booleanAttribute });
  /** What to do stays under the numbers at any width (a 360px side column). */
  readonly stacked = input(false, { transform: booleanAttribute });
}
