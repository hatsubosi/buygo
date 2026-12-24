import { DIALOG_DATA } from '@angular/cdk/dialog';
import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { RouterLink } from '@angular/router';

import { orderErrorDetail } from '../../core/groupbuy/order-error';
import { UiButton } from '../../shared/ui/button/button';
import { UiDialogCancel, UiDialogFrame } from '../../shared/ui/dialog/dialog-frame';
import { UiDialogRef } from '../../shared/ui/dialog/dialog.service';
import { UiStepper } from '../../shared/ui/stepper/stepper';

export interface ReduceProposedData {
  name: string;
  /** Pieces on the order now. */
  quantity: number;
  /** Pieces past 未下單, which stay (OR-06). */
  locked: number;
  /** Nothing else is on the order: 0 cancels it (OR-13). */
  lastOnOrder: boolean;
  /** The group buy's own page, under which the missing step lives. */
  groupBuyLink: string[];
  /** Rejects with the sentence to show, the RPC's error as its cause; the dialog then stays open. */
  save: (quantity: number) => Promise<void>;
}

/** Where each thing a save can lack is given, named after that page. */
const MISSING_STEPS: Record<string, { path: string; words: string }> = {
  PICKUP_REQUIRED: { path: 'checkout', words: '去「取貨與聯絡」' },
  NOTICE_REQUIRED: { path: 'notice', words: '去看注意事項' },
};

/**
 * Takes pieces of a proposed product off the order. It only goes down, and
 * the member is told so before it is saved (design 9.2).
 */
@Component({
  selector: 'app-reduce-proposed-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, UiButton, UiDialogCancel, UiDialogFrame, UiStepper],
  template: `
    <ui-dialog-frame [title]="'減少「' + data.name + '」的數量'" [error]="missing() ? '' : error()">
      <ui-stepper
        label="數量"
        [itemName]="data.name"
        [value]="quantity()"
        [min]="data.locked"
        [max]="data.quantity"
        (valueChange)="quantity.set($event)"
      />
      <p>提出的商品減少後不能自己加回來，要加請再提一筆。</p>
      @if (quantity() === 0 && data.lastOnOrder) {
        <p>訂單裡沒有其他商品，減到 0 會取消整張訂單。</p>
      }
      @if (missing(); as step) {
        <!-- The frame puts its error last; here the way on has to follow it. -->
        <div class="ui-dialog__error" role="alert">{{ error() }}</div>
        <p>
          <a class="ui-hit fill" [routerLink]="step.link" (click)="ref.close(false)">
            {{ step.words }}
          </a>
        </p>
        <p>送出訂單之後，回到這裡再減少數量。</p>
      }
      <ng-container uiDialogFooter>
        <button uiButton="secondary" uiDialogCancel>取消</button>
        <button
          uiButton="danger"
          [disabled]="quantity() >= data.quantity"
          [submitting]="ref.submitting()"
          (click)="confirm()"
        >
          確定減少
        </button>
      </ng-container>
    </ui-dialog-frame>
  `,
  styles: `
    .fill {
      position: relative;
      color: var(--accent);
      font-weight: 700;
    }
  `,
})
export class ReduceProposedDialog {
  protected readonly ref = inject<UiDialogRef<boolean>>(UiDialogRef);
  protected readonly data = inject<ReduceProposedData>(DIALOG_DATA);
  protected readonly quantity = signal(this.data.quantity);
  protected readonly error = signal('');
  /** The save was refused for something the member fills in elsewhere. */
  protected readonly missing = signal<{ link: string[]; words: string } | null>(null);

  protected async confirm(): Promise<void> {
    if (this.quantity() >= this.data.quantity) return;
    this.error.set('');
    this.missing.set(null);
    this.ref.submitting.set(true);
    try {
      await this.data.save(this.quantity());
      this.ref.submitting.set(false);
      this.ref.close(true);
    } catch (err) {
      this.ref.submitting.set(false);
      this.error.set(err instanceof Error ? err.message : '操作失敗，請再試一次');
      const reason = orderErrorDetail(err instanceof Error ? err.cause : err)?.reason;
      const step = MISSING_STEPS[reason ?? ''];
      this.missing.set(
        step ? { link: [...this.data.groupBuyLink, step.path], words: step.words } : null,
      );
    }
  }
}
