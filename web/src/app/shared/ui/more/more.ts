import { booleanAttribute, ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { UiButton } from '../button/button';

/**
 * What stands under a list that is read a page at a time: the line that says
 * how many are shown (frontend.md 「列表」: 「顯示 3 人，共 5 人。」), 「載入更多」
 * while there are more, and why the next ones did not come. The list keeps the
 * reading; this only asks for it with `loadMore`.
 * `disabled` is for a list that is being read again (a new search): the button
 * stays but cannot be pressed.
 * `<ui-more [count]="shown()" [more]="hasMore()" [loading]="loadingMore()" (loadMore)="loadMore()" />`
 */
@Component({
  selector: 'ui-more',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiButton],
  template: `
    @if (count()) {
      <p class="count">{{ count() }}</p>
    }
    @if (more()) {
      <button
        uiButton="secondary"
        type="button"
        [submitting]="loading()"
        [disabled]="disabled()"
        (click)="loadMore.emit()"
      >
        載入更多
      </button>
    }
    @if (error()) {
      <p class="error" role="alert">{{ error() }}</p>
    }
  `,
  styles: `
    :host {
      display: grid;
      justify-items: center;
      text-align: center;
    }
    p {
      margin: 8px 0 0;
      font-size: 13px;
    }
    .count {
      color: var(--text-muted);
    }
    button {
      margin-top: 12px;
    }
    .error {
      color: var(--danger);
    }
  `,
})
export class UiMore {
  /** The whole count sentence; a list without one leaves it empty. */
  readonly count = input('');
  readonly more = input(false, { transform: booleanAttribute });
  readonly loading = input(false, { transform: booleanAttribute });
  readonly disabled = input(false, { transform: booleanAttribute });
  readonly error = input('');
  readonly loadMore = output<void>();
}
