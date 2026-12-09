import { DIALOG_DATA } from '@angular/cdk/dialog';
import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { FormControl, ReactiveFormsModule } from '@angular/forms';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiDialogCancel, UiDialogFrame } from '../../../../shared/ui/dialog/dialog-frame';
import { UiDialogRef } from '../../../../shared/ui/dialog/dialog.service';
import { UiField, UiInput } from '../../../../shared/ui/field/field';

/** The longest reason a manager may give. */
export const MAX_REASON = 200;

export interface PaymentDecisionData {
  /** confirm: ConfirmPayment; reject: RejectPayment with an optional reason. */
  mode: 'confirm' | 'reject';
  /** 「轉帳 NT$980・11/05 21:14」 */
  payment: string;
  /** Rejects with an Error whose message is the sentence to show. */
  run: (reason: string) => Promise<void>;
}

/** Asks once more before a payment record is confirmed or rejected (PY-07). */
@Component({
  selector: 'app-payment-decision-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ReactiveFormsModule, UiButton, UiDialogCancel, UiDialogFrame, UiField, UiInput],
  template: `
    <ui-dialog-frame
      [title]="data.mode === 'confirm' ? '確認這筆付款？' : '退回這筆付款？'"
      [error]="error()"
    >
      @if (data.mode === 'confirm') {
        <p>「{{ data.payment }}」確認後會算進已付金額。之後仍可以退回。</p>
      } @else {
        <p>「{{ data.payment }}」退回後不算進已付金額，成員會看到退回的原因。之後仍可以再確認。</p>
        <ui-field label="退回原因" optional [error]="reasonError()">
          <textarea uiInput rows="3" [formControl]="reason"></textarea>
        </ui-field>
      }
      <ng-container uiDialogFooter>
        <button uiButton="secondary" type="button" uiDialogCancel>取消</button>
        <button
          [uiButton]="data.mode === 'confirm' ? 'primary' : 'danger'"
          type="button"
          [submitting]="ref.submitting()"
          (click)="confirm()"
        >
          {{ data.mode === 'confirm' ? '確認付款' : '退回' }}
        </button>
      </ng-container>
    </ui-dialog-frame>
  `,
})
export class PaymentDecisionDialogComponent {
  protected readonly ref = inject<UiDialogRef<boolean>>(UiDialogRef);
  protected readonly data = inject<PaymentDecisionData>(DIALOG_DATA);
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
      await this.data.run(reason);
      this.ref.submitting.set(false);
      this.ref.close(true);
    } catch (err) {
      this.ref.submitting.set(false);
      this.error.set(err instanceof Error ? err.message : '操作失敗，請再試一次');
    }
  }
}
