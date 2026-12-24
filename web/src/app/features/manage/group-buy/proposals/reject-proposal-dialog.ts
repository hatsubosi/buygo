import { DIALOG_DATA } from '@angular/cdk/dialog';
import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { FormControl, ReactiveFormsModule } from '@angular/forms';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiDialogCancel, UiDialogFrame } from '../../../../shared/ui/dialog/dialog-frame';
import { UiDialogRef } from '../../../../shared/ui/dialog/dialog.service';
import { UiField, UiInput } from '../../../../shared/ui/field/field';
import { MAX_REASON } from '../orders/payment-decision-dialog';

export interface RejectProposalData {
  name: string;
  /** As AcceptProposalData.run: false on CONFLICT. */
  run: (reason: string) => Promise<boolean>;
}

export type RejectResult = 'rejected' | 'conflict';

/** 拒絕, with an optional reason the proposer sees (PX-15). */
@Component({
  selector: 'app-reject-proposal-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ReactiveFormsModule, UiButton, UiDialogCancel, UiDialogFrame, UiField, UiInput],
  template: `
    <ui-dialog-frame title="拒絕這筆提出？" [error]="error()">
      <p>「{{ data.name }}」不會加進他的訂單。拒絕後不能改回待審核。</p>
      <ui-field label="原因" optional hint="會顯示給提出的人" [error]="reasonError()">
        <textarea uiInput rows="3" [formControl]="reason"></textarea>
      </ui-field>
      <ng-container uiDialogFooter>
        <button uiButton="secondary" type="button" uiDialogCancel>取消</button>
        <button uiButton="danger" type="button" [submitting]="ref.submitting()" (click)="confirm()">
          拒絕
        </button>
      </ng-container>
    </ui-dialog-frame>
  `,
})
export class RejectProposalDialog {
  protected readonly ref = inject<UiDialogRef<RejectResult>>(UiDialogRef);
  protected readonly data = inject<RejectProposalData>(DIALOG_DATA);
  protected readonly reason = new FormControl('', { nonNullable: true });
  protected readonly error = signal('');
  protected readonly reasonError = signal('');

  protected async confirm(): Promise<void> {
    if (this.ref.submitting()) return;
    const reason = this.reason.value.trim();
    if ([...reason].length > MAX_REASON) {
      this.reasonError.set(`原因最多 ${MAX_REASON} 個字`);
      return;
    }
    this.reasonError.set('');
    this.error.set('');
    this.ref.submitting.set(true);
    try {
      const done = await this.data.run(reason);
      this.ref.submitting.set(false);
      this.ref.close(done ? 'rejected' : 'conflict');
    } catch (err) {
      this.ref.submitting.set(false);
      this.error.set(err instanceof Error ? err.message : '操作失敗，請再試一次');
    }
  }
}
