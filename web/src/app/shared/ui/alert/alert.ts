import { ChangeDetectionStrategy, Component } from '@angular/core';

/**
 * A --danger-bg block that stays on the page (frontend.md「登入狀態」被停權 and
 * the A-13 `?error=` explanations): for a reason the user needs to read,
 * which a toast would take away after a few seconds.
 */
@Component({
  selector: 'ui-alert',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { role: 'alert' },
  template: `<ng-content />`,
  styles: `
    :host {
      display: block;
      padding: 12px 16px;
      border-radius: 12px;
      background: var(--danger-bg);
      color: var(--text);
      font-size: 15px;
    }
  `,
})
export class UiAlert {}
