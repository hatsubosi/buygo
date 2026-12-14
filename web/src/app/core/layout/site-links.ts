import { ChangeDetectionStrategy, Component } from '@angular/core';
import { RouterLink } from '@angular/router';

/**
 * What the site is, with the privacy and terms links: at the bottom of the
 * home page (where Google's rules for published apps look for them) and of
 * the login page.
 */
@Component({
  selector: 'app-site-links',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink],
  template: `
    <footer>
      <p>BuyGo 讓主辦人開團購與活動，參加的人在這裡下單、報名、查看進度。</p>
      <nav aria-label="網站資訊">
        <a routerLink="/privacy">隱私權政策</a>
        <a routerLink="/terms">服務條款</a>
      </nav>
    </footer>
  `,
  styles: `
    footer {
      display: flex;
      flex-direction: column;
      align-items: center;
      padding: 12px var(--page-gutter) 16px;
      color: var(--text-muted);
      font-size: 13px;
      text-align: center;
    }
    p {
      margin: 0;
    }
    nav {
      display: flex;
      gap: 8px;
    }
    a {
      display: flex;
      align-items: center;
      min-height: 44px;
      padding: 0 8px;
      color: var(--text-muted);
      text-decoration: underline;
      text-underline-offset: 3px;
    }
    a:hover {
      color: var(--accent-hover);
    }
  `,
})
export class SiteLinks {}
