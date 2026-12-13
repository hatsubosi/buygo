import { ChangeDetectionStrategy, Component, input, ViewEncapsulation } from '@angular/core';

/**
 * Checkbox or radio row: a native input plus its text, the whole row
 * clickable and at least 44px high.
 * `<ui-choice><input type="checkbox" [formControl]="agree" />我已閱讀注意事項</ui-choice>`
 * `[boxed]="true"` frames the row and lights it up when ticked, for a choice a step waits on.
 */
@Component({
  selector: 'ui-choice',
  changeDetection: ChangeDetectionStrategy.OnPush,
  encapsulation: ViewEncapsulation.None,
  host: { '[class.ui-choice-box]': 'boxed()' },
  template: `
    <label class="ui-choice">
      <ng-content select="input" />
      <span><ng-content /></span>
    </label>
  `,
  styles: `
    /* The label is at least 44px wide even around a bare checkbox. */
    .ui-choice::before {
      content: '';
      position: absolute;
      top: 0;
      right: 0;
      bottom: 0;
      z-index: -1;
      width: max(100%, 44px);
    }
    .ui-choice {
      position: relative;
      isolation: isolate;
      display: flex;
      align-items: center;
      gap: 10px;
      min-height: 44px;
      margin: 0;
      color: var(--text);
      font-size: 15px;
      cursor: pointer;
    }
    .ui-choice input {
      flex: none;
      width: 20px;
      height: 20px;
      margin: 0;
      accent-color: var(--accent);
    }
    .ui-choice-box .ui-choice {
      padding: 13px;
      border: 1px solid var(--line);
      border-radius: var(--radius-card);
      background: var(--surface);
    }
    .ui-choice-box .ui-choice:has(input:checked) {
      border-color: var(--accent);
      background: var(--selected);
      font-weight: 700;
    }
    .ui-choice input:disabled + span {
      color: var(--text-disabled);
    }
  `,
})
export class UiChoice {
  readonly boxed = input(false);
}
