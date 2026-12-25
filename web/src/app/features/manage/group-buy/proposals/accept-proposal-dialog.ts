import { DIALOG_DATA } from '@angular/cdk/dialog';
import {
  ChangeDetectionStrategy,
  Component,
  computed,
  ElementRef,
  inject,
  signal,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { FormControl, FormGroup, ReactiveFormsModule } from '@angular/forms';
import type { Proposal } from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { formatPrice, groupDigits } from '../../../../core/groupbuy/money-format';
import type { UploadedImage } from '../../../../core/upload/image-upload.service';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiDialogCancel, UiDialogFrame } from '../../../../shared/ui/dialog/dialog-frame';
import { UiDialogRef } from '../../../../shared/ui/dialog/dialog.service';
import { UiField, UiInput } from '../../../../shared/ui/field/field';
import { UiImagePick } from '../../../../shared/ui/image-pick/image-pick';
import { parsePrice } from '../../../../shared/utils/amount';
import { parseWholeNumber } from '../../../../shared/utils/whole-number';
import { proposalErrors } from '../../../groupbuy/proposals';

/** What AcceptProposal takes besides the proposal's ID and version. */
export interface AcceptedFields {
  name: string;
  priceOriginal: string;
  quantity: number;
  imageKey: string;
}

export interface AcceptProposalData {
  proposal: Proposal;
  currency: string;
  /** The line that says what accepting costs; empty while it cannot be worked out. */
  preview: (price: string, quantity: number | null) => string;
  upload: (file: File) => Promise<UploadedImage>;
  /**
   * Rejects with an Error whose message is the sentence to show; resolves
   * false when the member changed the proposal meanwhile (CONFLICT).
   */
  run: (accepted: AcceptedFields) => Promise<boolean>;
}

/** 'conflict': nothing was written, the list has to be read again. */
export type AcceptResult = 'accepted' | 'conflict';

/** The price in hundredths, to compare 12800 with 12800.00. */
function cents(price: string): string {
  const [whole, fraction = ''] = price.split('.');
  return `${BigInt(whole || 0)}.${fraction.padEnd(2, '0')}`;
}

/**
 * 接受: the name, price and quantity, starting as the member typed them, and
 * an optional picture (PX-11).
 */
@Component({
  selector: 'app-accept-proposal-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    ReactiveFormsModule,
    UiButton,
    UiDialogCancel,
    UiDialogFrame,
    UiField,
    UiImagePick,
    UiInput,
  ],
  template: `
    <ui-dialog-frame title="接受這筆提出" [error]="error()">
      <form class="form" [formGroup]="form" (ngSubmit)="confirm()" novalidate>
        <ui-field label="名稱" [error]="errorOf('name')">
          <input uiInput formControlName="name" autocomplete="off" />
        </ui-field>
        <ui-field [label]="'原始價格（' + data.currency + '）'" [error]="errorOf('price')">
          <input uiInput inputmode="decimal" formControlName="price" autocomplete="off" />
        </ui-field>
        <ui-field label="數量" [error]="errorOf('quantity')">
          <input uiInput inputmode="numeric" formControlName="quantity" autocomplete="off" />
        </ui-field>
        <div class="picture">
          <span>圖片（選填）</span>
          <ui-image-pick
            what="圖片"
            [url]="image()?.publicUrl ?? ''"
            [busy]="uploading()"
            (picked)="upload($event)"
            (removed)="image.set(null)"
          />
        </div>
        <p class="preview" aria-live="polite" data-testid="accept-preview">
          {{ preview() || '—' }}
        </p>
        @if (repriced()) {
          <p class="typed" data-testid="typed">成員填的：{{ typed }}</p>
        }
        @if (differs()) {
          <p class="differs" role="status">和成員填的不同；接受後直接成立，不用他同意。</p>
        }
      </form>
      <ng-container uiDialogFooter>
        <button uiButton="secondary" type="button" uiDialogCancel>取消</button>
        <button
          uiButton="primary"
          type="button"
          [disabled]="uploading()"
          [submitting]="ref.submitting()"
          (click)="confirm()"
        >
          接受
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
    .picture {
      display: flex;
      flex-direction: column;
      align-items: flex-start;
      gap: 6px;
    }
    .preview {
      margin: 0;
      font-weight: 700;
      overflow-wrap: anywhere;
    }
    .typed {
      margin: 0;
      color: var(--text-muted);
      font-size: 14px;
      overflow-wrap: anywhere;
    }
    .differs {
      margin: 0;
      color: var(--warn);
      font-size: 14px;
    }
  `,
})
export class AcceptProposalDialog {
  protected readonly ref = inject<UiDialogRef<AcceptResult>>(UiDialogRef);
  protected readonly data = inject<AcceptProposalData>(DIALOG_DATA);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);

  protected readonly form = new FormGroup({
    name: new FormControl(this.data.proposal.name, { nonNullable: true }),
    price: new FormControl(this.data.proposal.priceOriginal, { nonNullable: true }),
    quantity: new FormControl(String(this.data.proposal.quantity), { nonNullable: true }),
  });
  private readonly value = toSignal(this.form.valueChanges, {
    initialValue: this.form.getRawValue(),
  });
  private readonly fields = computed(() => ({ ...this.form.getRawValue(), ...this.value() }));
  protected readonly image = signal<UploadedImage | null>(null);
  protected readonly uploading = signal(false);
  protected readonly error = signal('');
  private readonly submitted = signal(false);

  /** The member's limits hold for what is accepted too (PX-03, PX-11). */
  private readonly errors = computed(() => {
    const v = this.fields();
    return proposalErrors({
      url: this.data.proposal.url || 'https://cleared.invalid',
      name: v.name,
      specName: '',
      price: v.price,
      quantity: v.quantity,
      note: '',
    });
  });

  protected readonly preview = computed(() => {
    const v = this.fields();
    return this.data.preview(v.price, parseWholeNumber(v.quantity));
  });

  /** What the member typed, written as the review list writes it. */
  protected readonly typed = `${formatPrice(
    this.data.proposal.sourceCurrency,
    this.data.proposal.priceOriginal,
  )} × ${groupDigits(String(this.data.proposal.quantity))}`;

  /** The price or the quantity entered is not the member's. */
  protected readonly repriced = computed(() => {
    const v = this.fields();
    const p = this.data.proposal;
    const price = parsePrice(v.price);
    return (
      parseWholeNumber(v.quantity) !== p.quantity ||
      (price !== null && cents(price) !== cents(p.priceOriginal))
    );
  });

  protected readonly differs = computed(
    () => this.fields().name.trim() !== this.data.proposal.name || this.repriced(),
  );

  protected errorOf(field: 'name' | 'price' | 'quantity'): string {
    return this.submitted() ? (this.errors()[field] ?? '') : '';
  }

  protected async upload(file: File): Promise<void> {
    this.error.set('');
    this.uploading.set(true);
    try {
      this.image.set(await this.data.upload(file));
    } catch (err) {
      this.error.set(err instanceof Error ? err.message : '圖片上傳失敗，請再試一次');
    } finally {
      this.uploading.set(false);
    }
  }

  protected async confirm(): Promise<void> {
    if (this.ref.submitting() || this.uploading()) return;
    this.submitted.set(true);
    this.error.set('');
    if (Object.keys(this.errors()).length > 0) {
      setTimeout(() =>
        this.host.nativeElement.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus(),
      );
      return;
    }
    const v = this.fields();
    this.ref.submitting.set(true);
    try {
      const done = await this.data.run({
        name: v.name.trim(),
        priceOriginal: parsePrice(v.price) ?? '',
        quantity: parseWholeNumber(v.quantity) ?? 0,
        imageKey: this.image()?.key ?? '',
      });
      this.ref.submitting.set(false);
      this.ref.close(done ? 'accepted' : 'conflict');
    } catch (err) {
      this.ref.submitting.set(false);
      this.error.set(err instanceof Error ? err.message : '操作失敗，請再試一次');
    }
  }
}
