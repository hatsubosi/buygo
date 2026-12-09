import { DIALOG_DATA } from '@angular/cdk/dialog';
import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiDialogCancel, UiDialogFrame } from '../../../../shared/ui/dialog/dialog-frame';
import { UiDialogRef } from '../../../../shared/ui/dialog/dialog.service';
import { UiStepper } from '../../../../shared/ui/stepper/stepper';

export interface FailItemData {
  /** 「白色戀人 ×2」 */
  label: string;
  /** The item's quantity: the most that can fail. */
  max: number;
  /** Rejects with an Error whose message is the sentence to show. */
  run: (quantity: number) => Promise<void>;
}

/** 標為失敗 on one order item (FailOrderItem): all of it by default, or fewer. */
@Component({
  selector: 'app-fail-item-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiButton, UiDialogCancel, UiDialogFrame, UiStepper],
  template: `
    <ui-dialog-frame title="標為失敗" [error]="error()">
      <p>「{{ data.label }}」要標為失敗幾件？失敗不能復原，這些數量不再算錢。</p>
      <ui-stepper
        [value]="quantity()"
        (valueChange)="quantity.set($event)"
        [min]="1"
        [max]="data.max"
        label="標為失敗的件數"
        maxReason="這一筆只有這麼多"
      />
      <ng-container uiDialogFooter>
        <button uiButton="secondary" type="button" uiDialogCancel>取消</button>
        <button uiButton="danger" type="button" [submitting]="ref.submitting()" (click)="confirm()">
          {{ action() }}
        </button>
      </ng-container>
    </ui-dialog-frame>
  `,
})
export class FailItemDialogComponent {
  protected readonly ref = inject<UiDialogRef<boolean>>(UiDialogRef);
  protected readonly data = inject<FailItemData>(DIALOG_DATA);
  protected readonly quantity = signal(this.data.max);
  protected readonly error = signal('');
  protected readonly action = computed(() => `標記 ${this.quantity()} 件失敗`);

  protected async confirm(): Promise<void> {
    if (this.ref.submitting()) return;
    const quantity = Math.max(1, Math.min(this.data.max, this.quantity()));
    this.error.set('');
    this.ref.submitting.set(true);
    try {
      await this.data.run(quantity);
      this.ref.submitting.set(false);
      this.ref.close(true);
    } catch (err) {
      this.ref.submitting.set(false);
      this.error.set(err instanceof Error ? err.message : '操作失敗，請再試一次');
    }
  }
}
