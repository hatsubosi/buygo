import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { AuthService } from '../../core/auth/auth.service';

/** How to reach whoever runs the site (BUYGO_CONTACT_URL, from GetMe). */
@Component({
  selector: 'app-contact-link',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (url(); as address) {
      <a [href]="address" target="_blank" rel="noopener noreferrer">聯絡本站的經營者（開新分頁）</a>
    } @else {
      目前讀不到聯絡方式，請稍後再試。
    }
  `,
  styles: `
    a {
      display: inline-flex;
      align-items: center;
      min-height: 44px;
      color: var(--accent);
      text-decoration: underline;
      text-underline-offset: 3px;
    }
    a:hover {
      color: var(--accent-hover);
    }
  `,
})
export class ContactLink {
  protected readonly url = inject(AuthService).contactUrl;
}
