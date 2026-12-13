import {
  ChangeDetectionStrategy,
  Component,
  Directive,
  inject,
  input,
  ViewEncapsulation,
} from '@angular/core';
import { UiIcon } from '../icon/icon';
import { UiDialogRef } from './dialog.service';

/** Marks the 「取消」 button: focus goes here when there is no field; click closes. */
@Directive({
  selector: '[uiDialogCancel]',
  host: { 'data-dialog-cancel': '', '(click)': 'ref.requestClose()' },
})
export class UiDialogCancel {
  protected readonly ref = inject(UiDialogRef);
}

/**
 * Layout of every dialog and bottom sheet: title, close button, scrolling
 * body, the error line above the buttons, and the button row.
 *
 * ```html
 * <ui-dialog-frame title="刪除這筆付款紀錄？" [error]="error()">
 *   <p>刪除後無法復原。</p>
 *   <ng-container uiDialogFooter>
 *     <button uiButton="secondary" uiDialogCancel>取消</button>
 *     <button uiButton="danger" [submitting]="ref.submitting()">刪除</button>
 *   </ng-container>
 * </ui-dialog-frame>
 * ```
 */
@Component({
  selector: 'ui-dialog-frame',
  changeDetection: ChangeDetectionStrategy.OnPush,
  encapsulation: ViewEncapsulation.None,
  imports: [UiIcon],
  host: {
    class: 'ui-dialog',
    '[class.ui-dialog--sheet]': 'ref.sheet',
    '[class.ui-dialog--full]': 'ref.full',
  },
  template: `
    @if (ref.sheet) {
      <div class="ui-dialog__handle" aria-hidden="true"></div>
    }
    @if (eyebrow()) {
      <p class="ui-dialog__eyebrow">{{ eyebrow() }}</p>
    }
    <h3 class="ui-dialog__title" [id]="ref.titleId">{{ title() }}</h3>
    <div class="ui-dialog__body" (input)="ref.dirty.set(true)" (change)="ref.dirty.set(true)">
      <ng-content />
    </div>
    @if (error()) {
      <div class="ui-dialog__error" role="alert">{{ error() }}</div>
    }
    <div class="ui-dialog__footer">
      <ng-content select="[uiDialogFooter]" />
    </div>
    <button
      type="button"
      class="ui-dialog__close"
      aria-label="關閉"
      data-dialog-close
      [disabled]="ref.submitting()"
      (click)="ref.requestClose()"
    >
      <ui-icon name="close" />
    </button>
  `,
  styleUrl: './dialog-frame.css',
})
export class UiDialogFrame {
  protected readonly ref = inject(UiDialogRef);
  readonly title = input.required<string>();
  /** A small line above the title, e.g. which group buy this is about. */
  readonly eyebrow = input('');
  /** A failed submit: shown above the buttons, the input stays. */
  readonly error = input('');
}
