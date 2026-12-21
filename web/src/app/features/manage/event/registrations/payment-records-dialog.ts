import { DIALOG_DATA } from '@angular/cdk/dialog';
import { NgComponentOutlet } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  Injector,
  signal,
  type WritableSignal,
} from '@angular/core';
import { PaymentMethod } from '../../../../core/api/gen/buygo/v1/common_pb';
import type { Event, Registration } from '../../../../core/api/gen/buygo/v1/event_pb';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiDialogFrame } from '../../../../shared/ui/dialog/dialog-frame';
import { UiDialogRef } from '../../../../shared/ui/dialog/dialog.service';
import { UiTag } from '../../../../shared/ui/tag/tag';
import { paymentRows } from '../../group-buy/orders/order-view';
import {
  RecordPaymentDialogComponent,
  type RecordPaymentData,
  type RecordedPayment,
} from '../../group-buy/orders/record-payment-dialog';
import { paymentCard } from '../../group-buy/payments/payments-view';

/**
 * The handle the 記一筆收款 step gets: the same title id and busy state as
 * the dialog around it, but closing it goes back to the list.
 */
class StepRef extends UiDialogRef<boolean> {
  override readonly titleId: string;
  override readonly submitting: WritableSignal<boolean>;
  override readonly dirty: WritableSignal<boolean>;

  constructor(
    outer: Pick<UiDialogRef, 'titleId' | 'submitting' | 'dirty' | 'sheet' | 'full'>,
    private readonly back: () => void,
  ) {
    super(outer.sheet, outer.full);
    this.titleId = outer.titleId;
    this.submitting = outer.submitting;
    this.dirty = outer.dirty;
  }

  override close(): void {
    this.back();
  }

  override requestClose(): void {
    if (!this.submitting()) this.back();
  }
}

export interface PaymentRecordsData {
  event: Event;
  registration: Registration;
  archived: boolean;
  now: () => Date;
  /** AddRegistrationPayment; rejects with an Error whose message is the sentence to show. */
  add: (payment: RecordedPayment) => Promise<Registration>;
  /** Told about every registration the server answers with. */
  changed: (r: Registration) => void;
}

/**
 * 付款紀錄 of one registration (shared with the check-in page): the records, newest
 * first, and 記一筆收款 — the group buy's proxy record (AddRegistrationPayment),
 * counted as confirmed at once. Pending records are decided on the 付款 tab.
 */
@Component({
  selector: 'app-payment-records-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [NgComponentOutlet, UiButton, UiDialogFrame, UiTag],
  template: `
    @if (step(); as s) {
      <ng-container *ngComponentOutlet="recordForm; injector: s" />
    } @else {
      <ui-dialog-frame [title]="'付款紀錄：' + name()">
        <p class="sum">
          <span>{{ card().statusText }}</span>
          <span class="muted">{{ card().summary }}</span>
        </p>
        @for (p of rows(); track p.payment.id) {
          <div class="pay" [attr.data-payment]="p.payment.id">
            <div class="pay__main">
              <span class="strong">{{ p.title }}</span>
              <span class="muted small">{{ p.detail }}</span>
              @if (p.payment.rejectReason) {
                <span class="muted small">退回原因：{{ p.payment.rejectReason }}</span>
              }
            </div>
            <ui-tag [tone]="p.status.tone">{{ p.status.label }}</ui-tag>
          </div>
        } @empty {
          <p class="muted">還沒有付款紀錄。</p>
        }
        <p class="note">
          當面收現金時用「記一筆收款」，會直接算已確認；成員回報的付款到「付款」分頁確認。
        </p>
        <ng-container uiDialogFooter>
          <button uiButton="primary" type="button" [disabled]="data.archived" (click)="record()">
            記一筆收款
          </button>
        </ng-container>
      </ui-dialog-frame>
    }
  `,
  styles: `
    .sum {
      display: flex;
      flex-wrap: wrap;
      gap: 4px 12px;
      margin: 0 0 4px;
    }
    .pay {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 8px 10px;
      padding: 10px 0;
      border-top: 1px solid var(--line);
    }
    .pay__main {
      display: flex;
      flex: 1 1 200px;
      flex-direction: column;
      min-width: 0;
    }
    .muted {
      color: var(--text-muted);
    }
    .small {
      font-size: 13px;
    }
    .strong {
      font-weight: 700;
    }
    .note {
      margin: 8px 0 0;
      color: var(--text-muted);
      font-size: 13px;
    }
  `,
})
export class PaymentRecordsDialogComponent {
  protected readonly ref = inject<UiDialogRef<void>>(UiDialogRef);
  protected readonly data = inject<PaymentRecordsData>(DIALOG_DATA);
  private readonly injector = inject(Injector);
  protected readonly recordForm = RecordPaymentDialogComponent;
  /** The 記一筆收款 step's injector while it shows (one dialog at a time: a second step replaces the content). */
  protected readonly step = signal<Injector | null>(null);

  private readonly registration = signal(this.data.registration);
  protected readonly name = computed(() => this.registration().user?.displayName ?? '');
  protected readonly rows = computed(() => paymentRows(this.registration()));
  protected readonly card = computed(() => paymentCard(this.registration()));

  protected record(): void {
    if (this.data.archived) return;
    const data: RecordPaymentData = {
      groupBuy: this.data.event,
      order: this.registration(),
      now: this.data.now,
      // Recorded by a manager, it is money taken in person: cash, whatever members pay by.
      method: PaymentMethod.CASH,
      run: async (payment) => {
        const r = await this.data.add(payment);
        this.registration.set(r);
        this.data.changed(r);
      },
    };
    const ref = new StepRef(this.ref, () => {
      this.ref.dirty.set(false);
      this.step.set(null);
    });
    this.step.set(
      Injector.create({
        parent: this.injector,
        providers: [
          { provide: DIALOG_DATA, useValue: data },
          { provide: UiDialogRef, useValue: ref },
        ],
      }),
    );
  }
}
