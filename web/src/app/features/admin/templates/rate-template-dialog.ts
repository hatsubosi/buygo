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
import type {
  RateRoundingTemplate,
  RoundingMethod,
} from '../../../core/api/gen/buygo/v1/groupbuy_pb';
import type { RateTemplateWrite } from '../../../core/groupbuy/groupbuy.service';
import { UiButton } from '../../../shared/ui/button/button';
import { UiDialogCancel, UiDialogFrame } from '../../../shared/ui/dialog/dialog-frame';
import { UiDialogRef } from '../../../shared/ui/dialog/dialog.service';
import { UiField, UiInput } from '../../../shared/ui/field/field';
import {
  CURRENCIES,
  digitLabel,
  ROUNDING_DIGITS,
  ROUNDING_METHODS,
} from '../../manage/group-buy/settings/settings-form';
import {
  blankRateValue,
  type RateField,
  RATE_FIELD_ORDER,
  rateErrors,
  ratePayload,
  type RateValue,
  rateValueOf,
} from './template-view';

export interface RateTemplateDialogData {
  /** Unset adds a template; set edits it. */
  template: RateRoundingTemplate | null;
  /** Rejects with an Error whose message is the sentence to show by the buttons. */
  run: (payload: RateTemplateWrite, editing: RateRoundingTemplate | null) => Promise<void>;
  /** 刪除 was pressed: the dialog closes right after, and the page asks to confirm. */
  remove: (template: RateRoundingTemplate) => void;
}

/**
 * 新增匯率進位模板 / 編輯匯率進位模板: the one form for both (a dialog on
 * desktop, a bottom sheet on phones). The same fields as the settings page's
 * 價格換算: 來源幣別, 匯率, 進位方式 and 進位位數. Closes with `true` once saved.
 */
@Component({
  selector: 'app-rate-template-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ReactiveFormsModule, UiButton, UiDialogCancel, UiDialogFrame, UiField, UiInput],
  template: `
    <ui-dialog-frame [title]="editing ? '編輯匯率進位模板' : '新增匯率進位模板'" [error]="error()">
      <form class="form" novalidate [formGroup]="form" (ngSubmit)="submit()">
        <ui-field label="名稱" [error]="errorOf('name')">
          <input
            uiInput
            data-field="name"
            formControlName="name"
            autocomplete="off"
            (blur)="touch('name')"
          />
        </ui-field>
        <ui-field
          label="來源幣別"
          hint="三個大寫英文字母，例如 JPY"
          [error]="errorOf('sourceCurrency')"
        >
          <input
            uiInput
            data-field="sourceCurrency"
            formControlName="sourceCurrency"
            list="rate-template-currencies"
            autocomplete="off"
            autocapitalize="characters"
            spellcheck="false"
            (blur)="touch('sourceCurrency')"
          />
        </ui-field>
        <datalist id="rate-template-currencies">
          @for (c of currencies; track c.code) {
            <option [value]="c.code">{{ c.label }}</option>
          }
        </datalist>
        <ui-field
          label="匯率"
          hint="最多 6 位整數、6 位小數，要大於 0"
          [error]="errorOf('exchangeRate')"
        >
          <input
            uiInput
            data-field="exchangeRate"
            formControlName="exchangeRate"
            inputmode="decimal"
            autocomplete="off"
            (blur)="touch('exchangeRate')"
          />
        </ui-field>
        <div class="pair">
          <ui-field label="進位方式" [error]="errorOf('method')">
            <select uiInput data-field="method" formControlName="method" (blur)="touch('method')">
              @for (m of methods; track m.value) {
                <option [ngValue]="m.value">{{ m.label }}</option>
              }
            </select>
          </ui-field>
          <ui-field label="進位位數" [error]="errorOf('digit')">
            <select uiInput data-field="digit" formControlName="digit" (blur)="touch('digit')">
              @for (d of digits(); track d.value) {
                <option [ngValue]="d.value">{{ d.label }}</option>
              }
            </select>
          </ui-field>
        </div>
        <button type="submit" hidden></button>
      </form>
      @if (data.template; as t) {
        <div class="remove">
          <button
            uiButton="text-danger"
            type="button"
            [disabled]="ref.submitting()"
            (click)="remove(t)"
          >
            刪除
          </button>
        </div>
      }
      <ng-container uiDialogFooter>
        <button uiButton="secondary" type="button" uiDialogCancel>取消</button>
        <button uiButton="primary" type="button" [submitting]="ref.submitting()" (click)="submit()">
          {{ editing ? '儲存' : '新增' }}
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

    .remove {
      margin-top: 4px;
      padding-top: 8px;
      border-top: 1px solid var(--line);
    }

    .pair {
      display: grid;
      grid-template-columns: repeat(auto-fit, minmax(160px, 1fr));
      gap: 12px;
    }
  `,
})
export class RateTemplateDialogComponent {
  protected readonly ref = inject<UiDialogRef<boolean>>(UiDialogRef);
  protected readonly data = inject<RateTemplateDialogData>(DIALOG_DATA);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);

  protected readonly editing = this.data.template !== null;
  protected readonly currencies = CURRENCIES;
  protected readonly methods = ROUNDING_METHODS;
  private readonly initial: RateValue = this.data.template
    ? rateValueOf(this.data.template)
    : blankRateValue();
  /** The settings page's digits, plus the stored one when it is none of them. */
  protected readonly digits = computed<readonly { value: number; label: string }[]>(() => {
    const stored = this.initial.digit;
    if (ROUNDING_DIGITS.some((d) => d.value === stored)) return ROUNDING_DIGITS;
    return [...ROUNDING_DIGITS, { value: stored, label: digitLabel(stored) }];
  });

  protected readonly form = new FormGroup({
    name: new FormControl(this.initial.name, { nonNullable: true }),
    sourceCurrency: new FormControl(this.initial.sourceCurrency, { nonNullable: true }),
    exchangeRate: new FormControl(this.initial.exchangeRate, { nonNullable: true }),
    method: new FormControl<RoundingMethod>(this.initial.method, { nonNullable: true }),
    digit: new FormControl(this.initial.digit, { nonNullable: true }),
  });
  private readonly value = toSignal(this.form.valueChanges, {
    initialValue: this.form.getRawValue(),
  });
  private readonly errors = computed(() => {
    this.value();
    return rateErrors(this.form.getRawValue());
  });
  private readonly submitted = signal(false);
  private readonly touched = signal<Partial<Record<RateField, true>>>({});
  protected readonly error = signal('');

  protected errorOf(field: RateField): string {
    return this.submitted() || this.touched()[field] ? (this.errors()[field] ?? '') : '';
  }

  protected touch(field: RateField): void {
    this.touched.update((t) => ({ ...t, [field]: true }));
  }

  protected remove(t: RateRoundingTemplate): void {
    if (this.ref.submitting()) return;
    this.data.remove(t);
    this.ref.close();
  }

  protected async submit(): Promise<void> {
    if (this.ref.submitting()) return;
    this.submitted.set(true);
    const errors = this.errors();
    const first = RATE_FIELD_ORDER.find((f) => errors[f]);
    if (first) {
      this.host.nativeElement.querySelector<HTMLElement>(`[data-field="${first}"]`)?.focus();
      return;
    }
    this.error.set('');
    this.ref.submitting.set(true);
    try {
      await this.data.run(ratePayload(this.form.getRawValue()), this.data.template);
    } catch (err) {
      this.ref.submitting.set(false);
      this.error.set(err instanceof Error ? err.message : '操作失敗，請再試一次');
      return;
    }
    this.ref.submitting.set(false);
    this.ref.close(true);
  }
}
