import { ChangeDetectionStrategy, Component, ViewEncapsulation } from '@angular/core';

/**
 * Checkbox or radio row: a native input plus its text, the whole row
 * clickable and at least 44px high.
 * `<ui-choice><input type="checkbox" [formControl]="agree" />我已閱讀注意事項</ui-choice>`
 */
@Component({
  selector: 'ui-choice',
  changeDetection: ChangeDetectionStrategy.OnPush,
  encapsulation: ViewEncapsulation.None,
  template: `
    <label class="ui-choice">
      <ng-content select="input" />
      <span><ng-content /></span>
    </label>
  `,
  styles: `
    .ui-choice {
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
    .ui-choice input:disabled + span {
      color: var(--text-disabled);
    }
  `,
})
export class UiChoice {}
