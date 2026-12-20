import { ChangeDetectionStrategy, Component, input, ViewEncapsulation } from '@angular/core';
import { UiBottomBar } from '../bottom-bar/bottom-bar';

/**
 * The bar that saves a form with several parts (調整訂單, 設定): what there is
 * to say at the left (`message`, e.g. 「有還沒儲存的變更」, with smaller lines
 * marked `uiSaveNote` under it) and the buttons at the right. On a phone it is
 * fixed to the bottom; from 900px it is a framed bar that sticks to the bottom
 * of the column it is in, so it is in reach while the form scrolls and rests
 * under the form's last part at the end. `label` names the group.
 * ```
 * <ui-save-bar label="儲存訂單" [message]="dirty() ? '有還沒儲存的變更' : ''">
 *   <span uiSaveNote>已超過每人限購：蒸氣眼罩</span>
 *   <button uiButton="text" type="button">還原</button>
 *   <button uiButton="primary" type="button">儲存</button>
 * </ui-save-bar>
 * ```
 */
@Component({
  selector: 'ui-save-bar',
  changeDetection: ChangeDetectionStrategy.OnPush,
  encapsulation: ViewEncapsulation.None,
  imports: [UiBottomBar],
  template: `
    <div class="ui-save-bar" uiBottomBar role="group" [attr.aria-label]="label()">
      <div class="ui-save-bar__msg" aria-live="polite">
        @if (message()) {
          <strong>{{ message() }}</strong>
        }
        <ng-content select="[uiSaveNote]" />
      </div>
      <div class="ui-save-bar__acts"><ng-content /></div>
    </div>
  `,
  styles: `
    ui-save-bar {
      display: block;
    }
    .ui-save-bar {
      position: fixed;
      inset: auto 0 0;
      z-index: 10;
      display: flex;
      align-items: center;
      gap: 8px;
      box-sizing: border-box;
      padding: 10px var(--page-gutter) calc(12px + env(safe-area-inset-bottom));
      border-top-width: 1.5px;
      border-top-style: solid;
      border-top-color: var(--edge);
      background: var(--surface);
    }
    .ui-save-bar__msg {
      flex: 1;
      min-width: 0;
      line-height: 1.4;
    }
    .ui-save-bar__msg > strong {
      display: block;
    }
    .ui-save-bar__msg > [uiSaveNote] {
      display: block;
      color: var(--text-muted);
      font-size: 13px;
    }
    .ui-save-bar__msg > [uiSaveNote][role='alert'] {
      color: var(--danger);
    }
    .ui-save-bar__acts {
      display: flex;
      flex: none;
      align-items: center;
      gap: 8px;
    }
    @media (min-width: 900px) {
      ui-save-bar {
        position: sticky;
        bottom: 0;
        z-index: 5;
        /* The page colour under the bar, so what scrolls behind it does not show at its corners. */
        padding-bottom: 12px;
        background: var(--bg);
      }
      .ui-save-bar {
        position: static;
        padding: 10px 14px 10px 20px;
        border: 1.5px solid var(--edge);
        border-radius: var(--radius-card);
      }
    }
  `,
})
export class UiSaveBar {
  /** What the group of buttons is, for a screen reader: 「儲存訂單」. */
  readonly label = input.required<string>();
  /** The bold line at the left; empty when there is nothing to say. */
  readonly message = input('');
}
