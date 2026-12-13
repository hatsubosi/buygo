import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  computed,
  inject,
  signal,
} from '@angular/core';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
import { FormControl, FormGroup, ReactiveFormsModule } from '@angular/forms';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { timestampDate } from '@bufbuild/protobuf/wkt';
import { combineLatest } from 'rxjs';

import { PaymentMethod, PaymentRecordStatus } from '../../core/api/gen/buygo/v1/common_pb';
import { EventService } from '../../core/event/event.service';
import { registrationErrorMessage } from '../../core/event/registration-error';
import { UiButton } from '../../shared/ui/button/button';
import { UiField, UiInput } from '../../shared/ui/field/field';
import { UiSegmented, type UiSegment } from '../../shared/ui/segmented/segmented';
import { UiSkeleton } from '../../shared/ui/skeleton/skeleton';
import { UiEmpty, UiLoadError, UiNotFound } from '../../shared/ui/state-card/state-card';
import { UiTag } from '../../shared/ui/tag/tag';
import { UiToastService } from '../../shared/ui/toast/toast.service';
import { otherZoneHint, toInput } from '../../shared/utils/local-time';
import { PAYMENT_METHOD_LABELS, PAYMENT_STATUS, type Tag } from '../groupbuy/my-order';
import { OrderStepComponent } from '../groupbuy/order-step';
import {
  acceptedMethods,
  editPayment,
  newPayment,
  paymentErrors,
  toMyPayment,
  type PaymentDraft,
  type PaymentField,
} from '../groupbuy/payment-form';
import { payFormLine, paymentProgress } from '../groupbuy/payment-progress';
import { statusTag } from './event-page';
import { EventPageStore } from './event.store';
import { pageSubject } from '../../core/layout/page-title';

type MethodKey = 'transfer' | 'cash';

const KEY_OF: Record<number, MethodKey> = {
  [PaymentMethod.TRANSFER]: 'transfer',
  [PaymentMethod.CASH]: 'cash',
};

const FIELD_ORDER: PaymentField[] = ['method', 'accountLast5', 'amount', 'paidAt'];

/**
 * /e/:id/pay (canvas AddPayment, as 3-11 built it for orders): reports a
 * payment on the member's registration, or with `?edit=<paymentId>` changes a
 * pending one (PY-04). Same form and checks as the group buy's; the server
 * checks everything again (PY-05, RG-11).
 */
@Component({
  selector: 'app-event-pay-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    ReactiveFormsModule,
    RouterLink,
    OrderStepComponent,
    UiButton,
    UiField,
    UiInput,
    UiSegmented,
    UiSkeleton,
    UiEmpty,
    UiLoadError,
    UiNotFound,
    UiTag,
  ],
  templateUrl: './event-pay-page.component.html',
  styleUrl: './event-pay-page.component.css',
})
export class EventPayPageComponent {
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly events = inject(EventService);
  private readonly toast = inject(UiToastService);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  protected readonly store = inject(EventPageStore);

  protected readonly id = signal('');
  /** The pending record being changed; empty for a new report. */
  protected readonly editId = signal('');
  protected readonly ready = signal(false);
  /** The record asked for cannot be changed any more. */
  protected readonly gone = signal(false);
  protected readonly sending = signal(false);
  protected readonly failure = signal('');

  protected readonly ev = this.store.event;
  protected readonly reg = this.store.registration;

  protected readonly form = new FormGroup({
    method: new FormControl<PaymentMethod>(PaymentMethod.UNSPECIFIED, { nonNullable: true }),
    accountLast5: new FormControl('', { nonNullable: true }),
    amount: new FormControl('', { nonNullable: true }),
    paidAt: new FormControl('', { nonNullable: true }),
  });
  private readonly value = toSignal(this.form.valueChanges, {
    initialValue: this.form.getRawValue(),
  });
  private readonly draft = computed<PaymentDraft>(() => ({
    ...this.form.getRawValue(),
    ...this.value(),
  }));
  private readonly touched = signal<ReadonlySet<PaymentField>>(new Set());
  private readonly submitted = signal(false);

  /** The event's status and the registration's payment status. */
  protected readonly tags = computed<Tag[]>(() => {
    const ev = this.ev();
    const reg = this.reg();
    if (!ev || !reg) return [];
    const paid = PAYMENT_STATUS[reg.summary?.status ?? 0];
    return paid ? [statusTag(ev, new Date()), paid] : [statusTag(ev, new Date())];
  });
  protected readonly accepted = computed(() => {
    const ev = this.ev();
    return ev ? acceptedMethods(ev) : [];
  });
  protected readonly segments = computed<UiSegment<MethodKey>[]>(() =>
    this.accepted().map((m) => ({ value: KEY_OF[m], label: PAYMENT_METHOD_LABELS[m] ?? '' })),
  );
  protected readonly methodKey = computed<MethodKey>(
    () => KEY_OF[this.draft().method] ?? 'transfer',
  );
  protected readonly transfer = computed(() => this.draft().method === PaymentMethod.TRANSFER);
  protected readonly transferNote = computed(() =>
    (this.ev()?.settings?.payment?.transferInstructions ?? '').trim(),
  );
  /** 目前應補 NT$85 / 還要付 NT$60（已回報…）/ 已回報 NT$85，等主辦人確認. */
  protected readonly due = computed(() => payFormLine(this.reg()?.summary, this.editId() !== ''));
  /** Everything owed is reported already: a new report is for another payment. */
  protected readonly waiting = computed(
    () => !this.editId() && paymentProgress(this.reg()?.summary).waiting,
  );
  /** 「日本時間（Asia/Tokyo）」 when the device is not in the default zone. */
  protected readonly zoneHint = otherZoneHint;
  protected readonly maxTime = signal(toInput(new Date()));
  /** The time of the record being edited, as the server has it. */
  private readonly storedPaidAt = signal<Date | undefined>(undefined);
  private readonly errors = computed(() =>
    paymentErrors(this.draft(), this.accepted(), new Date(), this.storedPaidAt()),
  );

  constructor() {
    pageSubject(() => this.store.event()?.settings?.title);
    combineLatest([this.route.paramMap, this.route.queryParamMap])
      .pipe(takeUntilDestroyed())
      .subscribe(([params, query]) => {
        this.id.set(params.get('id') ?? '');
        this.editId.set(query.get('edit') ?? '');
        void this.load();
      });
  }

  protected async load(): Promise<void> {
    this.ready.set(false);
    this.gone.set(false);
    await this.store.load(this.id());
    const ev = this.ev();
    const reg = this.reg();
    if (!ev || ev.id !== this.id()) return;
    if (reg) {
      const now = new Date();
      this.maxTime.set(toInput(now));
      if (this.editId()) {
        const p = reg.payments.find((x) => x.id === this.editId());
        if (p && p.status === PaymentRecordStatus.PENDING && !p.recordedByManager) {
          this.storedPaidAt.set(p.paidAt ? timestampDate(p.paidAt) : undefined);
          this.form.setValue(editPayment(p));
        } else {
          this.gone.set(true);
        }
      } else {
        this.storedPaidAt.set(undefined);
        this.form.setValue(newPayment(ev, reg, now));
      }
    }
    this.ready.set(true);
  }

  protected setMethod(key: MethodKey | undefined): void {
    this.form.controls.method.setValue(
      key === 'cash' ? PaymentMethod.CASH : PaymentMethod.TRANSFER,
    );
  }

  protected leave(field: PaymentField): void {
    this.touched.update((s) => new Set(s).add(field));
  }

  protected error(field: PaymentField): string {
    const shown = this.submitted() || this.touched().has(field);
    return shown ? (this.errors()[field] ?? '') : '';
  }

  protected async send(): Promise<void> {
    const reg = this.reg();
    if (!reg || this.sending()) return;
    this.submitted.set(true);
    this.failure.set('');
    const first = FIELD_ORDER.find((f) => this.errors()[f]);
    if (first) {
      setTimeout(() => {
        this.host.nativeElement.querySelector<HTMLElement>(`[data-field="${first}"]`)?.focus();
      });
      return;
    }
    this.sending.set(true);
    try {
      const payment = toMyPayment(this.draft(), this.storedPaidAt());
      const saved = this.editId()
        ? await this.events.updateMyPayment(this.editId(), payment)
        : await this.events.addMyPayment(reg.id, payment);
      this.store.setRegistration(saved);
      this.toast.show(this.editId() ? '已儲存付款紀錄' : '已送出付款紀錄');
      await this.router.navigate(['/e', this.id()]);
    } catch (err) {
      this.failure.set(registrationErrorMessage(err));
    } finally {
      this.sending.set(false);
    }
  }
}
