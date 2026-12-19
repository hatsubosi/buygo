import { ChangeDetectionStrategy, Component, input, ViewEncapsulation } from '@angular/core';

/**
 * Checkbox or radio row: a native input plus its text, the whole row clickable
 * and at least 48px high. The mark is drawn (24px, round for a radio, square
 * for a checkbox) over the native input, which stays in place for the keyboard,
 * screen readers and forms. A chosen row lights up (styles/lit.css).
 * `<ui-choice><input type="checkbox" [formControl]="agree" />我已閱讀注意事項</ui-choice>`
 * `[boxed]="true"` frames the row before it is ticked too, for a choice a step waits on.
 * Rows that touch go in `<div class="ui-rows">`.
 */
@Component({
  selector: 'ui-choice',
  changeDetection: ChangeDetectionStrategy.OnPush,
  encapsulation: ViewEncapsulation.None,
  host: { '[class.ui-choice-box]': 'boxed()' },
  template: `
    <label class="ui-choice">
      <ng-content select="input" />
      <span class="ui-choice__mark" aria-hidden="true"></span>
      <span class="ui-choice__text"><ng-content /></span>
    </label>
  `,
  styles: `
    ui-choice {
      display: block;
      border-radius: var(--radius-input);
      transition:
        background-color var(--t-fast) var(--ease),
        box-shadow var(--t-fast) var(--ease);
    }
    .ui-choice {
      display: grid;
      grid-template-columns: var(--mark) minmax(0, 1fr);
      align-items: center;
      gap: 12px;
      box-sizing: border-box;
      min-height: 48px;
      margin: 0;
      padding: 8px 12px;
      border-radius: inherit;
      color: var(--text);
      font-size: 15px;
      line-height: 1.4;
      cursor: pointer;
    }
    /* The native input sits on the drawn mark, invisible but still the thing that is clicked and focused. */
    .ui-choice input,
    .ui-choice__mark {
      grid-area: 1 / 1;
      box-sizing: border-box;
      width: var(--mark);
      height: var(--mark);
      margin: 0;
    }
    .ui-choice input {
      z-index: 1;
      opacity: 0;
      cursor: inherit;
    }
    .ui-choice__mark {
      position: relative;
      border: 2px solid var(--text-muted);
      border-radius: 5px;
      background: var(--surface);
      transition:
        background-color var(--t-fast) var(--ease),
        border-color var(--t-fast) var(--ease);
    }
    .ui-choice input[type='radio'] + .ui-choice__mark {
      border-radius: 50%;
    }
    .ui-choice input:checked + .ui-choice__mark {
      border-color: var(--accent);
    }
    .ui-choice input[type='radio']:checked + .ui-choice__mark::after {
      content: '';
      position: absolute;
      inset: 4px;
      border-radius: 50%;
      background: var(--accent);
    }
    .ui-choice input[type='checkbox']:checked + .ui-choice__mark {
      background: var(--accent);
    }
    .ui-choice input[type='checkbox']:checked + .ui-choice__mark::after {
      content: '';
      position: absolute;
      top: 1px;
      left: 6px;
      width: 6px;
      height: 12px;
      border-right: 2.5px solid var(--on-accent);
      border-bottom: 2.5px solid var(--on-accent);
      transform: rotate(45deg);
    }
    .ui-choice:has(input:focus-visible) {
      outline: 2px solid var(--accent);
      outline-offset: -2px;
    }
    .ui-choice-box:not(:has(input:checked)) {
      background: var(--surface);
      box-shadow: inset 0 0 0 1.5px var(--edge);
    }
    .ui-choice:has(input:disabled) {
      color: var(--text-muted);
      cursor: not-allowed;
    }
    .ui-choice input:disabled + .ui-choice__mark {
      border-color: var(--line);
      background: var(--surface-sunken);
    }
    .ui-choice input:disabled:checked + .ui-choice__mark {
      border-color: var(--text-muted);
    }
    .ui-choice input[type='checkbox']:disabled:checked + .ui-choice__mark,
    .ui-choice input[type='radio']:disabled:checked + .ui-choice__mark::after {
      background: var(--text-muted);
    }
    .ui-choice input[type='checkbox']:disabled:checked + .ui-choice__mark::after {
      border-color: var(--surface);
    }
    /* Windows high contrast drops backgrounds: show the native control instead of the drawn one. */
    @media (forced-colors: active) {
      .ui-choice input {
        opacity: 1;
      }
      .ui-choice__mark {
        visibility: hidden;
      }
    }
  `,
})
export class UiChoice {
  readonly boxed = input(false);
}
