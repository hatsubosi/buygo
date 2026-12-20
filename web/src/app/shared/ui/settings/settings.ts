import {
  ChangeDetectionStrategy,
  Component,
  input,
  output,
  ViewEncapsulation,
} from '@angular/core';

/** One line of the index: a part of the page, by the `id` of its element. */
export interface UiSettingsItem {
  id: string;
  label: string;
  /** Changed and not saved yet: the line carries a dot. */
  changed?: boolean;
}

/** The parts under one name (「頁面上的內容」); `name` is '' for parts that stand alone at the top. */
export interface UiSettingsGroup {
  name: string;
  items: UiSettingsItem[];
}

/**
 * The frame of a long form in parts (團購設定, 活動設定, and the pages that
 * open a new one; frontend.md「設定頁」): from 900px an index at the left that
 * stays in view, and the parts in one column beside it. The page keeps the
 * parts: sheets holding `ui-fold` rows, with a `uiSettingsGroup` heading
 * above each group. A line of the index says which part was asked for
 * (`go`); the page opens it and moves there.
 * ```
 * <ui-settings label="設定的目錄" [groups]="index()" (go)="goTo($event)">
 *   <ui-sheet sub heading="狀態與截止" id="status"> … </ui-sheet>
 *   <h3 uiSettingsGroup>頁面上的內容</h3>
 *   <ui-sheet><ui-fold id="basic" heading="基本資料" …> … </ui-fold> …</ui-sheet>
 * </ui-settings>
 * ```
 */
@Component({
  selector: 'ui-settings',
  changeDetection: ChangeDetectionStrategy.OnPush,
  encapsulation: ViewEncapsulation.None,
  template: `
    <nav class="ui-settings__index" [attr.aria-label]="label()">
      @for (g of groups(); track g.name) {
        @if (g.name) {
          <p class="ui-settings__name">{{ g.name }}</p>
        }
        <ul [attr.aria-label]="g.name || null">
          @for (i of g.items; track i.id) {
            <li>
              <button type="button" [class.is-changed]="i.changed" (click)="go.emit(i.id)">
                {{ i.label }}
                @if (i.changed) {
                  <span class="sr-only">（改過）</span>
                }
              </button>
            </li>
          }
        </ul>
      }
    </nav>
    <div class="ui-settings__parts"><ng-content /></div>
  `,
  styles: `
    ui-settings {
      display: block;
    }
    .ui-settings__index {
      display: none;
    }
    .ui-settings__parts {
      display: grid;
      grid-template-columns: minmax(0, 1fr);
      min-width: 0;
    }
    /* The name of a group of parts: one sheet per group. */
    [uiSettingsGroup] {
      margin: 20px 0 6px;
      color: var(--text-muted);
      font-size: 13px;
      font-weight: 700;
      line-height: 1.4;
    }
    /* A part scrolled to from the index stops clear of the top of the page. */
    .ui-settings__parts [id] {
      scroll-margin-top: 16px;
    }
    .ui-settings__parts ui-fold + ui-fold {
      border-top: 1px solid var(--line);
    }
    @media (min-width: 900px) {
      ui-settings {
        display: grid;
        grid-template-columns: 200px minmax(0, 760px);
        align-items: start;
        gap: 48px;
      }
      .ui-settings__index {
        position: sticky;
        top: 20px;
        display: block;
      }
      .ui-settings__index ul {
        margin: 0;
        padding: 0;
        list-style: none;
      }
      .ui-settings__name {
        margin: 14px 0 2px;
        color: var(--text-muted);
        font-size: 13px;
        font-weight: 700;
      }
      .ui-settings__index button {
        display: flex;
        align-items: center;
        gap: 8px;
        width: 100%;
        min-height: 44px;
        padding: 0;
        border: 0;
        background: none;
        color: var(--text);
        font: inherit;
        text-align: left;
        cursor: pointer;
      }
      .ui-settings__index button:hover {
        color: var(--accent);
      }
      .ui-settings__index button:focus-visible {
        outline: 2px solid var(--accent);
        outline-offset: 2px;
      }
      .ui-settings__index button.is-changed::after {
        content: '';
        flex: none;
        width: 8px;
        height: 8px;
        border-radius: 50%;
        background: var(--accent);
      }
    }
  `,
})
export class UiSettings {
  /** What the index is, for a screen reader: 「設定的目錄」. */
  readonly label = input.required<string>();
  readonly groups = input.required<UiSettingsGroup[]>();
  /** A line of the index was pressed: the `id` of its part. */
  readonly go = output<string>();
}
