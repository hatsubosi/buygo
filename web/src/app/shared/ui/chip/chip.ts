import { ChangeDetectionStrategy, Component } from '@angular/core';

/**
 * A small label that is not a status (置頂, 改過, a spec's value): a thin
 * outline and no ground, so it is never read as one of the status looks of
 * `ui-tag`. Same size as a tag; not clickable.
 */
@Component({
  selector: 'ui-chip',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `<ng-content />`,
  styles: `
    :host {
      display: inline-flex;
      align-items: center;
      box-sizing: border-box;
      height: 24px;
      padding: 0 8px;
      border: 1px solid var(--text-muted);
      border-radius: var(--radius-tag);
      color: var(--text-muted);
      font-size: 13px;
      font-weight: 700;
      line-height: 1;
      white-space: nowrap;
      vertical-align: middle;
    }
  `,
})
export class UiChip {}
