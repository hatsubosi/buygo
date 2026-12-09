import { DIALOG_DATA } from '@angular/cdk/dialog';
import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiDialogCancel, UiDialogFrame } from '../../../../shared/ui/dialog/dialog-frame';
import { UiDialogRef } from '../../../../shared/ui/dialog/dialog.service';

export interface ActionConfirmData {
  title: string;
  body: string;
  /** The primary button's label is the action, never 「確定」 alone. */
  action: string;
  /** Rejects with an Error whose message is the sentence to show. */
  run: () => Promise<void>;
}

/**
 * Asks once more before an action that is not destructive but changes what
 * members owe (確定分攤). Destructive ones use UiConfirmDialog instead.
 */
@Component({
  selector: 'app-action-confirm-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiButton, UiDialogCancel, UiDialogFrame],
  template: `
    <ui-dialog-frame [title]="data.title" [error]="error()">
      <p>{{ data.body }}</p>
      <ng-container uiDialogFooter>
        <button uiButton="secondary" type="button" uiDialogCancel>取消</button>
        <button
          uiButton="primary"
          type="button"
          [submitting]="ref.submitting()"
          (click)="confirm()"
        >
          {{ data.action }}
        </button>
      </ng-container>
    </ui-dialog-frame>
  `,
})
export class ActionConfirmDialogComponent {
  protected readonly ref = inject<UiDialogRef<boolean>>(UiDialogRef);
  protected readonly data = inject<ActionConfirmData>(DIALOG_DATA);
  protected readonly error = signal('');

  protected async confirm(): Promise<void> {
    if (this.ref.submitting()) return;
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
