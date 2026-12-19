import { ChangeDetectionStrategy, Component, booleanAttribute, input } from '@angular/core';

/**
 * One row of a list of things to open (a group buy, an event, an order):
 * `[uiRowCover]` at the left, the name and its lines in the middle, and at
 * the right `[uiRowEnd]`, which is always the status and nothing else (a
 * countdown goes under the name). `arrow` adds the arrow of a row that opens
 * a page and has no status to show. Put the rows in a `.ui-rows` list
 * (styles/lit.css draws the frame and the lines between them).
 *
 * The row is the link: no button goes inside it. What can be pressed about
 * the same thing sits beside or under the row.
 */
@Component({
  selector: 'a[uiRow], div[uiRow]',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '[class.arrow]': 'arrow()' },
  template: `<ng-content select="[uiRowCover]" /><span class="body"><ng-content /></span
    ><span class="end"><ng-content select="[uiRowEnd]" /></span>`,
  styles: `
    :host {
      display: flex;
      align-items: center;
      gap: 12px;
      min-height: 56px;
      box-sizing: border-box;
      padding: 12px 14px;
      color: var(--text);
      line-height: 1.4;
      text-decoration: none;
    }
    .body {
      display: grid;
      flex: 1;
      min-width: 0;
      overflow-wrap: anywhere;
    }
    .end {
      display: flex;
      flex: none;
      align-items: center;
    }
    .end:empty {
      display: none;
    }
    :host(.arrow)::after {
      content: '';
      flex: none;
      width: 8px;
      height: 8px;
      margin-right: 4px;
      border-top: 2px solid var(--text-muted);
      border-right: 2px solid var(--text-muted);
      transform: rotate(45deg);
    }
  `,
})
export class UiRow {
  readonly arrow = input(false, { transform: booleanAttribute });
}
