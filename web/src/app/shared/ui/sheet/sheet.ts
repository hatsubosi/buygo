import { booleanAttribute, ChangeDetectionStrategy, Component, input } from '@angular/core';

/**
 * One sheet of a page: a framed block with its name on a ruled line at the
 * top and, at the right of the name, the one thing to do about it
 * (`[uiSheetAction]`, a text link such as 修改). The content brings its own
 * spacing (rows, lines); plain text and form fields take `padded`.
 * `<ui-sheet heading="取貨與聯絡"><a uiSheetAction routerLink="…">修改</a>…</ui-sheet>`
 */
@Component({
  selector: 'ui-sheet',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '[class.padded]': 'padded()' },
  template: `
    @if (heading(); as text) {
      <header>
        <h2>{{ text }}</h2>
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
    h2 {
      margin: 0;
      font-size: 16px;
      font-weight: 700;
      line-height: 1.4;
    }
    :host(.padded) .body {
      padding: 14px;
    }
  `,
})
export class UiSheet {
  readonly heading = input('');
  /** Whether the content gets the sheet's own padding (text, fields). */
  readonly padded = input(false, { transform: booleanAttribute });
}
