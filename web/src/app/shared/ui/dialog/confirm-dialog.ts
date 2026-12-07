import { DIALOG_DATA } from '@angular/cdk/dialog';
import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { UiButton } from '../button/button';
import { UiDialogCancel, UiDialogFrame } from './dialog-frame';
import { UiDialogRef } from './dialog.service';

export interface UiConfirmData {
  /** The action itself: 「撤銷這個權杖？」 (frontend.md「對話框」). */
  title: string;
  /** One or two sentences: the consequence and whether it can be undone. */
  body: string;
  /** The danger button's label is the action, never 「確定」. */
  action: string;
  /**
   * Does the work. Resolve to close the dialog with `true`; reject with an
   * Error whose message is the sentence to show above the buttons (the
   * dialog then stays open).
   */
  run: () => Promise<void>;
}

/**
 * The one confirm dialog for destructive actions: 取消 on the left, a danger
 * button on the right, focus on 取消, closes only after `run` succeeded.
 * Open it with `UiDialog.open(UiConfirmDialog, { data })`; it closes with
 * `true` when the action ran.
 */
@Component({
  selector: 'ui-confirm-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiDialogFrame, UiDialogCancel, UiButton],
  template: `
    <ui-dialog-frame [title]="data.title" [error]="error()">
      <p>{{ data.body }}</p>
      <ng-container uiDialogFooter>
        <button uiButton="secondary" uiDialogCancel>取消</button>
        <button uiButton="danger" [submitting]="ref.submitting()" (click)="confirm()">
          {{ data.action }}
        </button>
      </ng-container>
    </ui-dialog-frame>
  `,
})
export class UiConfirmDialog {
  protected readonly ref = inject<UiDialogRef<boolean>>(UiDialogRef);
  protected readonly data = inject<UiConfirmData>(DIALOG_DATA);
  protected readonly error = signal('');

  protected async confirm(): Promise<void> {
    this.error.set('');
    this.ref.submitting.set(true);
    try {
      await this.data.run();
      this.ref.submitting.set(false);
      this.ref.close(true);
    } catch (err) {
      this.ref.submitting.set(false);
      this.error.set(err instanceof Error ? err.message : '操作失敗，請再試一次');
    }
  }
}
