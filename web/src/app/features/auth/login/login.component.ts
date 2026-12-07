import { ChangeDetectionStrategy, Component } from '@angular/core';

/**
 * Placeholder while login is rebuilt in stage 1 (work items 1-0 to 1-4 have
 * no way to log in; 1-11 builds the real page).
 */
@Component({
  selector: 'app-login',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `<p class="notice">登入重做中</p>`,
  styles: [
    `
      :host {
        display: block;
        padding: 48px 24px;
      }
      .notice {
        margin: 0;
        text-align: center;
        font-size: 15px;
        color: var(--text-muted);
      }
    `,
  ],
})
export class LoginComponent {}
