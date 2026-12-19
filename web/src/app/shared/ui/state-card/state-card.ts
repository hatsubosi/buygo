import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { RouterLink } from '@angular/router';
import { UiButton } from '../button/button';

const CARD_STYLES = `
  :host {
    display: flex;
    flex-direction: column;
    align-items: center;
    gap: 16px;
    padding: 32px 24px;
    border: 1px solid var(--line);
    border-radius: var(--radius-card);
    background: var(--surface);
    font-size: 15px;
    text-align: center;
  }
  p {
    margin: 0;
  }
  .reason {
    color: var(--text-muted);
  }
  a.home {
    display: flex;
    align-items: center;
    min-height: 44px;
    color: var(--accent);
    text-decoration: none;
  }
  a.home:hover {
    color: var(--accent-hover);
  }
`;

/**
 * Nothing to show, in place of the list. Different sentences for 「本來就沒有」
 * and 「篩選後沒有」; put the next-step button (if any) inside.
 */
@Component({
  selector: 'ui-empty',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `<p>{{ message() }}</p>
    <ng-content />`,
  styles: CARD_STYLES,
})
export class UiEmpty {
  readonly message = input.required<string>();
}

/** 「讀取失敗」, the backend's reason when there is one, and 再試一次. */
@Component({
  selector: 'ui-load-error',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiButton],
  host: { role: 'alert' },
  template: `
    <p>讀取失敗</p>
    @if (reason()) {
      <p class="reason">{{ reason() }}</p>
    }
    <button uiButton="secondary" (click)="retry.emit()">再試一次</button>
  `,
  styles: CARD_STYLES,
})
export class UiLoadError {
  readonly reason = input('');
  readonly retry = output<void>();
}

/** NotFound (also what the backend says for drafts you may not see). */
@Component({
  selector: 'ui-not-found',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink],
  template: `
    <p>{{ message() }}</p>
    <a class="home" routerLink="/">回首頁</a>
  `,
  styles: CARD_STYLES,
})
export class UiNotFound {
  /** 「找不到這個團購」「找不到這張訂單」 */
  readonly message = input.required<string>();
}
