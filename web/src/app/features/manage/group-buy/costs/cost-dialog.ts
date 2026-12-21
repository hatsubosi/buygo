import { DIALOG_DATA } from '@angular/cdk/dialog';
import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { FormControl, FormGroup, ReactiveFormsModule } from '@angular/forms';
import { CostKind, SplitMethod } from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiDialogCancel, UiDialogFrame } from '../../../../shared/ui/dialog/dialog-frame';
import { UiDialogRef } from '../../../../shared/ui/dialog/dialog.service';
import { UiField, UiInput } from '../../../../shared/ui/field/field';
import { UiSegmented, type UiSegment } from '../../../../shared/ui/segmented/segmented';
import {
  costErrors,
  type CostDraft,
  type CostField,
  HOWS,
  KIND_LABELS,
  KINDS,
  NOT_SHARED,
} from './costs-view';

/** True once saved; 'delete' when 刪除這筆費用 was pressed: the page asks before it deletes. */
export type CostDialogResult = boolean | 'delete';

export interface CostDialogData {
  /** Unset adds a cost; set edits it (the same form, prefilled). */
  draft?: CostDraft;
  /** The group buy's source currency, e.g. JPY. */
  sourceCurrency: string;
  /** Rejects with an Error whose message is the sentence to show. */
  run: (draft: CostDraft) => Promise<void>;
}

const EMPTY: CostDraft = {
  kind: CostKind.UNSPECIFIED,
  name: '',
  amount: '',
  currency: 'TWD',
  shared: false,
  split: SplitMethod.BY_AMOUNT,
};

/**
 * 新增費用 and 編輯 (AddCost / UpdateCost): kind, name, amount, currency, and how it is
 * shared, with the same four-way switch as the list.
 * Editing also offers 刪除這筆費用, which closes with 'delete'.
 */
@Component({
  selector: 'app-cost-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    ReactiveFormsModule,
    UiButton,
    UiDialogCancel,
    UiDialogFrame,
    UiField,
    UiInput,
    UiSegmented,
  ],
  template: `
    <ui-dialog-frame [title]="data.draft ? '編輯費用' : '新增費用'" [error]="error()">
      <form class="form" [formGroup]="form" (ngSubmit)="confirm()">
        <ui-field label="種類" [error]="errorOf('kind')">
          <select uiInput formControlName="kind" data-testid="cost-kind">
            <option [ngValue]="0" disabled>請選擇</option>
            @for (k of kinds; track k) {
              <option [ngValue]="k">{{ kindLabels[k] }}</option>
            }
          </select>
        </ui-field>
        <ui-field label="名稱" [error]="errorOf('name')">
          <input uiInput formControlName="name" data-testid="cost-name" />
        </ui-field>
        <div class="row">
          <ui-field label="金額" [error]="errorOf('amount')">
            <input uiInput inputmode="decimal" formControlName="amount" data-testid="cost-amount" />
          </ui-field>
          <ui-field label="幣別">
            <select uiInput formControlName="currency" data-testid="cost-currency">
              <option value="TWD">新台幣</option>
              @if (data.sourceCurrency !== 'TWD') {
                <option [value]="data.sourceCurrency">{{ data.sourceCurrency }}（來源幣別）</option>
              }
            </select>
          </ui-field>
        </div>
        <div class="how">
          <span class="lab">向成員分攤，怎麼分</span>
          <ui-segmented
            wrap
            label="分攤方式"
            [options]="hows"
            [value]="how()"
            (valueChange)="onHow($event)"
          />
        </div>
        <p class="note">
          分攤要再按「確定分攤」才會算進每個人的應付金額；之前只是預估。外幣換成台幣用實際結匯匯率，沒填就用報價匯率。
        </p>
        @if (data.draft) {
          <button
            uiButton="text-danger"
            size="small"
            type="button"
            class="delete"
            [disabled]="ref.submitting()"
            (click)="ref.close('delete')"
          >
            刪除這筆費用
          </button>
        }
      </form>
      <ng-container uiDialogFooter>
        <button uiButton="secondary" type="button" uiDialogCancel>取消</button>
        <button
          uiButton="primary"
          type="button"
          [submitting]="ref.submitting()"
          (click)="confirm()"
        >
          {{ data.draft ? '儲存' : '新增' }}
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
    .row {
      display: grid;
      grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
      gap: 10px;
    }
    .how {
      display: flex;
      flex-direction: column;
      gap: 6px;
    }
    .lab {
      color: var(--text);
      font-size: 14px;
      font-weight: 700;
    }
    .note {
      margin: 0;
      color: var(--text-muted);
      font-size: 13px;
    }
    .delete {
      align-self: flex-start;
    }
  `,
})
export class CostDialogComponent {
  protected readonly ref = inject<UiDialogRef<CostDialogResult>>(UiDialogRef);
  protected readonly data = inject<CostDialogData>(DIALOG_DATA);
  protected readonly kinds = KINDS;
  protected readonly kindLabels = KIND_LABELS;
  protected readonly hows: UiSegment<string>[] = HOWS;

  private readonly start = this.data.draft ?? EMPTY;
  protected readonly form = new FormGroup({
    kind: new FormControl(this.start.kind, { nonNullable: true }),
    name: new FormControl(this.start.name, { nonNullable: true }),
    amount: new FormControl(this.start.amount, { nonNullable: true }),
    currency: new FormControl(this.start.currency, { nonNullable: true }),
    shared: new FormControl(this.start.shared, { nonNullable: true }),
    split: new FormControl(this.start.split, { nonNullable: true }),
  });
  private readonly value = toSignal(this.form.valueChanges, {
    initialValue: this.form.getRawValue(),
  });
  private readonly submitted = signal(false);
  private readonly errors = computed(() => {
    this.value();
    return costErrors(this.form.getRawValue());
  });
  protected readonly error = signal('');
  /** The switch's choice: 不分攤, or the way a shared cost is split. */
  protected readonly how = computed(() => {
    this.value();
    const v = this.form.getRawValue();
    return v.shared ? String(v.split) : NOT_SHARED;
  });

  /** 不分攤 turns sharing off and keeps the way it had; a way turns it on. */
  protected onHow(how: string | undefined): void {
    if (how === undefined) return;
    if (how === NOT_SHARED) this.form.controls.shared.setValue(false);
    else this.form.patchValue({ shared: true, split: Number(how) as SplitMethod });
  }

  protected errorOf(field: CostField): string {
    return this.submitted() ? (this.errors()[field] ?? '') : '';
  }

  protected async confirm(): Promise<void> {
    if (this.ref.submitting()) return;
    this.submitted.set(true);
    if (Object.keys(this.errors()).length > 0) return;
    this.error.set('');
    this.ref.submitting.set(true);
    try {
      await this.data.run(this.form.getRawValue());
      this.ref.submitting.set(false);
      this.ref.close(true);
    } catch (err) {
      this.ref.submitting.set(false);
      this.error.set(err instanceof Error ? err.message : '操作失敗，請再試一次');
    }
  }
}
