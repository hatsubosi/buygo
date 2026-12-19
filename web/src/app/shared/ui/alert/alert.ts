import { ChangeDetectionStrategy, Component, input } from '@angular/core';

export type UiAlertTone = 'danger' | 'info' | 'warn' | 'quiet';

/**
 * A message band that stays on the page (frontend.md「訊息條」), for something
 * the user needs to read where a toast would be gone after a few seconds.
 * Four tones: `danger` (something failed; the default, announced as an alert),
 * `info` (how things stand), `warn` (someone has to act), `quiet` (nothing to do).
 * `<strong>` on its own line is the headline; an element marked `uiAlertAction`
 * sits at the right:
 * `<ui-alert tone="warn"><strong>還有 3 筆付款待確認</strong>
 *    <a uiAlertAction uiButton="secondary" size="small" routerLink="payments">去確認</a></ui-alert>`
 */
@Component({
  selector: 'ui-alert',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: {
    '[class]': '"tone-" + tone()',
    '[attr.role]': 'tone() === "danger" ? "alert" : null',
  },
  template: `
    <div class="body"><ng-content /></div>
    <ng-content select="[uiAlertAction]" />
  `,
  styles: `
    :host {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      justify-content: space-between;
      gap: 8px 12px;
      padding: 12px 14px;
      border-radius: var(--radius-card);
      font-size: 15px;
    }
    .body {
      flex: 1 1 12em;
      min-width: 0;
    }
    :host ::ng-deep strong {
      display: block;
      color: var(--text);
      font-size: 17px;
    }
    :host(.tone-danger) {
      background: var(--danger-bg);
      color: var(--danger);
    }
    :host(.tone-info) {
      background: var(--selected);
      color: var(--accent-hover);
    }
    :host(.tone-warn) {
      background: var(--warn-bg);
      color: var(--warn);
    }
    :host(.tone-quiet) {
      background: var(--surface-sunken);
      color: var(--text-muted);
    }
  `,
})
export class UiAlert {
  readonly tone = input<UiAlertTone>('danger');
}
