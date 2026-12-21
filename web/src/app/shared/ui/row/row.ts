import {
  ChangeDetectionStrategy,
  Component,
  booleanAttribute,
  effect,
  inject,
  input,
  signal,
  untracked,
} from '@angular/core';
import { Busy } from '../../../core/layout/busy';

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
 *
 * A pressed link tints at once and stays tinted until its page is in
 * (frontend.md「換頁」), so a slow page never looks like nothing happened.
 */
@Component({
  selector: 'a[uiRow], div[uiRow]',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '[class.arrow]': 'arrow()', '[class.pressed]': 'pressed()', '(click)': 'press()' },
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
    :host(a) {
      transition: background-color var(--t-fast) var(--ease);
    }
    :host(a:active),
    :host(a.pressed) {
      background: var(--selected);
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

  protected readonly pressed = signal(false);
  private readonly busy = inject(Busy);

  constructor() {
    // The navigation is over (the page is in, or it was called off): the tint goes.
    effect(() => {
      if (!this.busy.navigating()) untracked(() => this.pressed.set(false));
    });
  }

  protected press(): void {
    this.pressed.set(true);
    // A press that starts no navigation (a new tab, a row that is no link) leaves nothing to wait for.
    setTimeout(() => {
      if (!this.busy.navigating()) this.pressed.set(false);
    });
  }
}
