import { DIALOG_DATA } from '@angular/cdk/dialog';
import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { FormControl, FormGroup, ReactiveFormsModule } from '@angular/forms';
import { PaymentMethod } from '../../../../core/api/gen/buygo/v1/common_pb';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiChoice } from '../../../../shared/ui/choice/choice';
import { UiDialogCancel, UiDialogFrame } from '../../../../shared/ui/dialog/dialog-frame';
import { UiDialogRef } from '../../../../shared/ui/dialog/dialog.service';
import { UiField, UiInput } from '../../../../shared/ui/field/field';
import { PAYMENT_METHOD_LABELS } from '../../../groupbuy/my-order';
import {
  newPayment,
  paymentErrors,
  toMyPayment,
  type PaidRecord,
  type PaymentField,
  type PaymentOwner,
} from '../../../groupbuy/payment-form';
import { otherZoneHint } from '../../../../shared/utils/local-time';

/** A manager may record either method, whatever the group buy offers members. */
const METHODS = [PaymentMethod.CASH, PaymentMethod.TRANSFER];

export interface RecordedPayment {
  method: PaymentMethod;
  accountLast5?: string;
  /** Negative for a refund. */
  amount: bigint;
  paidAt: Date;
}

export interface RecordPaymentData {
  /** The group buy or the event. */
  groupBuy: PaymentOwner;
  /** The order or the registration; `walkIn` is a registration without an account. */
  order: PaidRecord & { walkIn?: boolean };
  now: () => Date;
  /** Rejects with an Error whose message is the sentence to show. */
  run: (payment: RecordedPayment) => Promise<void>;
}

/**
 * 記一筆收款 (AddOrderPayment): cash taken in person or a transfer, counted
 * as confirmed at once. Ticking 退款 records the same amount as negative.
 */
@Component({
  selector: 'app-record-payment-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    ReactiveFormsModule,
    UiButton,
    UiChoice,
    UiDialogCancel,
    UiDialogFrame,
    UiField,
    UiInput,
  ],
  template: `
    <ui-dialog-frame [title]="refund() ? '記一筆退款' : '記一筆收款'" [error]="error()">
      <form class="form" [formGroup]="form" (ngSubmit)="confirm()">
        <ui-field label="方式" [error]="errorOf('method')">
          <select uiInput formControlName="method" data-testid="pay-method">
            @for (m of methods; track m) {
              <option [ngValue]="m">{{ label(m) }}</option>
            }
          </select>
        </ui-field>
        @if (transfer()) {
          <ui-field label="帳號後五碼" [error]="errorOf('accountLast5')">
            <input uiInput inputmode="numeric" maxlength="5" formControlName="accountLast5" />
          </ui-field>
        }
        <ui-field
          label="金額"
          [hint]="refund() ? '會記成負的金額，從已付金額扣掉' : ''"
          [error]="errorOf('amount')"
        >
          <input uiInput inputmode="numeric" formControlName="amount" data-testid="pay-amount" />
        </ui-field>
        <ui-field label="收款時間" [hint]="zoneHint()" [error]="errorOf('paidAt')">
          <input uiInput type="datetime-local" formControlName="paidAt" />
        </ui-field>
        <ui-choice>
          <input
            type="checkbox"
            [formControl]="refundControl"
            data-testid="pay-refund"
          />退款（退錢給{{ payee }}）
        </ui-choice>
      </form>
      <ng-container uiDialogFooter>
        <button uiButton="secondary" type="button" uiDialogCancel>取消</button>
        <button
          uiButton="primary"
          type="button"
          [submitting]="ref.submitting()"
          (click)="confirm()"
        >
          {{ refund() ? '記下退款' : '記下收款' }}
        </button>
      </ng-container>
    </ui-dialog-frame>
  `,
  styles: `
    .form {
      display: flex;
      flex-direction: column;
      gap: 14px;
    }
  `,
})
export class RecordPaymentDialogComponent {
  protected readonly ref = inject<UiDialogRef<boolean>>(UiDialogRef);
  protected readonly data = inject<RecordPaymentData>(DIALOG_DATA);
  protected readonly methods = METHODS;
  protected readonly zoneHint = otherZoneHint;
  /** A walk-in has no account, so is not a 成員 (GLOSSARY 現場報名). */
  protected readonly payee = this.data.order.walkIn ? '對方' : '成員';

  private readonly start = newPayment(this.data.groupBuy, this.data.order, this.data.now());
  protected readonly form = new FormGroup({
    // Recorded by a manager, it is nearly always money taken in person: the form
    // starts on cash, whatever members pay by. The rest is as a member's own report.
    method: new FormControl(PaymentMethod.CASH, { nonNullable: true }),
    accountLast5: new FormControl(this.start.accountLast5, { nonNullable: true }),
    amount: new FormControl(this.start.amount, { nonNullable: true }),
    paidAt: new FormControl(this.start.paidAt, { nonNullable: true }),
  });
  protected readonly refundControl = new FormControl(false, { nonNullable: true });
  private readonly value = toSignal(this.form.valueChanges, {
    initialValue: this.form.getRawValue(),
  });
  protected readonly refund = toSignal(this.refundControl.valueChanges, { initialValue: false });
  protected readonly transfer = computed(
    () => (this.value().method ?? this.form.getRawValue().method) === PaymentMethod.TRANSFER,
  );
  private readonly submitted = signal(false);
  private readonly errors = computed(() => {
    this.value();
    return paymentErrors(this.form.getRawValue(), METHODS, this.data.now());
  });
  protected readonly error = signal('');

  protected label(m: PaymentMethod): string {
    return PAYMENT_METHOD_LABELS[m] ?? '';
  }

  protected errorOf(field: PaymentField): string {
    return this.submitted() ? (this.errors()[field] ?? '') : '';
  }

  protected async confirm(): Promise<void> {
    if (this.ref.submitting()) return;
    this.submitted.set(true);
    if (Object.keys(this.errors()).length > 0) return;
    const p = toMyPayment(this.form.getRawValue());
    this.error.set('');
    this.ref.submitting.set(true);
    try {
      await this.data.run({ ...p, amount: this.refund() ? -p.amount : p.amount });
      this.ref.submitting.set(false);
      this.ref.close(true);
    } catch (err) {
      this.ref.submitting.set(false);
      this.error.set(err instanceof Error ? err.message : '操作失敗，請再試一次');
    }
  }
}
