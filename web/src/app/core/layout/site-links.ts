import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { RouterLink } from '@angular/router';

/**
 * Where visitors get the source code of the running site, which section 13 of
 * the AGPL requires. A site that runs changed code must point to its own code.
 */
export const SOURCE_URL = 'https://github.com/hatsubosi/buygo';

/**
 * What the site is, with the privacy, terms and source code links: at the
 * bottom of the home page (where Google's rules for published apps look for
 * the first two) and of the login page.
 */
@Component({
  selector: 'app-site-links',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink],
  host: { '[class.start]': "align() === 'start'" },
  template: `
    <footer>
      <p>BuyGo 讓主辦人開團購與活動，參加的人在這裡下單、報名、查看進度。</p>
      <nav aria-label="網站資訊">
        <a routerLink="/privacy">隱私權政策</a>
        <a routerLink="/terms">服務條款</a>
        <a [href]="sourceUrl" target="_blank" rel="noopener noreferrer">原始碼</a>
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
    /* In a narrow column: from its left edge, under a line. */
    :host(.start) footer {
      align-items: flex-start;
      padding: 16px 0 0;
      border-top: 1px solid var(--line);
      text-align: left;
    }
    :host(.start) nav {
      flex-wrap: wrap;
      gap: 0 16px;
    }
    :host(.start) a {
      padding: 0;
    }
  `,
})
export class SiteLinks {
  /** `start` for a narrow column that reads from its left edge (the login page). */
  readonly align = input<'center' | 'start'>('center');
  protected readonly sourceUrl = SOURCE_URL;
}
