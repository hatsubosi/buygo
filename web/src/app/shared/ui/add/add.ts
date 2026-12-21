import { ChangeDetectionStrategy, Component } from '@angular/core';

/**
 * 「加上⋯」: brings out one optional field that is empty, so a form shows only
 * what is filled in. A dashed box with a plus and the name of the field
 * (來源連結); a `<small>` after the name is a quiet word about it. The page
 * shows the field in its place and moves focus into it. Adding one more
 * record (a spec, an item) is an ordinary small button 「新增⋯」, never this.
 * `<div uiAdds><button uiAdd (click)="show('source')">來源連結</button></div>`
 */
@Component({
  selector: 'button[uiAdd]',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { type: 'button' },
  template: `<span class="plus" aria-hidden="true">+</span><span class="sr-only">加上</span
    ><ng-content />`,
  styles: `
    :host {
      display: inline-flex;
      align-items: center;
      gap: 8px;
      box-sizing: border-box;
      min-height: 44px;
      padding: 4px 14px 4px 10px;
      border-width: 1.5px;
      border-style: dashed;
      border-color: var(--text-muted);
      border-radius: var(--radius-input);
      background: none;
      color: var(--text);
      font: inherit;
      font-weight: 700;
      /* The name stays in one piece; on a narrow screen the quiet word wraps. */
      text-align: start;
      white-space: nowrap;
      cursor: pointer;
    }
    :host(:hover) {
      border-color: var(--accent);
    }
    :host(:focus-visible) {
      outline: 3px solid var(--focus-ring);
      outline-offset: 2px;
    }
    :host(:disabled) {
      color: var(--text-muted);
      cursor: not-allowed;
    }
    .plus {
      color: var(--accent);
      font-size: 20px;
      line-height: 1;
    }
    :host ::ng-deep small {
      color: var(--text-muted);
      font-size: 13px;
      font-weight: 500;
      text-wrap: balance;
      white-space: normal;
    }
  `,
})
export class UiAdd {}

/** The row the 「加上⋯」 buttons of one form stand in; it takes no room when empty. */
@Component({
  selector: 'div[uiAdds]',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `<ng-content />`,
  styles: `
    :host {
      display: flex;
      flex-wrap: wrap;
      gap: 8px;
    }
    :host(:empty) {
      display: none;
    }
  `,
})
export class UiAdds {}
