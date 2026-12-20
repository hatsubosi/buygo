import { booleanAttribute, ChangeDetectionStrategy, Component, input } from '@angular/core';

/**
 * One sheet of a page: a framed block with its name on a ruled line at the
 * top and, at the right of the name, the one thing to do about it
 * (`[uiSheetAction]`, a text link such as 修改). `note` is a few quiet words
 * after the name (3 件). The content brings its own spacing (rows, lines);
 * plain text and form fields take `padded`.
 * `sub` makes the name an `h3`, for sheets under a page heading that is an `h2`.
 * `<ui-sheet heading="取貨與聯絡"><a uiSheetAction routerLink="…">修改</a>…</ui-sheet>`
 */
@Component({
  selector: 'ui-sheet',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '[class.padded]': 'padded()' },
  template: `
    @if (heading(); as text) {
      <header>
        <div class="name">
          @if (sub()) {
            <h3>{{ text }}</h3>
          } @else {
            <h2>{{ text }}</h2>
          }
          @if (note()) {
            <span class="note">{{ note() }}</span>
          }
        </div>
        <ng-content select="[uiSheetAction]" />
      </header>
    }
    <div class="body"><ng-content /></div>
  `,
  styles: `
    :host {
      display: block;
      border: 1px solid var(--line);
      border-radius: var(--radius-card);
      background: var(--surface);
    }
    header {
      display: flex;
      align-items: baseline;
      justify-content: space-between;
      gap: 12px;
      padding: 12px 14px;
      border-bottom: 1.5px solid var(--edge);
    }
    h2,
    h3 {
      margin: 0;
      font-size: 16px;
      font-weight: 700;
      line-height: 1.4;
    }
    .name {
      display: flex;
      flex-wrap: wrap;
      align-items: baseline;
      gap: 0 6px;
      min-width: 0;
    }
    .note {
      color: var(--text-muted);
      font-size: 13px;
      font-weight: 500;
    }
    :host(.padded) .body {
      padding: 14px;
    }
  `,
})
export class UiSheet {
  readonly heading = input('');
  readonly note = input('');
  /** Under a page heading that is itself an `h2` (a page in a frame): the name is an `h3`. */
  readonly sub = input(false, { transform: booleanAttribute });
  /** Whether the content gets the sheet's own padding (text, fields). */
  readonly padded = input(false, { transform: booleanAttribute });
}

/**
 * One line of a sheet that says what something is set to: its name at the
 * left, quiet, and the value at the right. The lines go in a `<dl>`; a
 * `<small>` in the value is a second, quieter line under it.
 * `<dl><div uiPair label="取貨方式"><strong>自取</strong><small>面交</small></div></dl>`
 */
@Component({
  selector: 'div[uiPair]',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `<dt>{{ label() }}</dt>
    <dd><ng-content /></dd>`,
  styles: `
    :host {
      display: flex;
      justify-content: space-between;
      gap: 16px;
      padding: 9px 14px;
      line-height: 1.45;
    }
    :host(:not(:first-child)) {
      border-top: 1px solid var(--line);
    }
    dt {
      flex: none;
      color: var(--text-muted);
    }
    dd {
      min-width: 0;
      margin: 0;
      overflow-wrap: anywhere;
      text-align: right;
    }
    :host ::ng-deep small {
      display: block;
      color: var(--text-muted);
      font-size: 13px;
    }
  `,
})
export class UiPair {
  readonly label = input.required<string>();
}
