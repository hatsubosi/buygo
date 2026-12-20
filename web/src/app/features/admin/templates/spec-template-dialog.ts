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
import type { SpecTemplate } from '../../../core/api/gen/buygo/v1/groupbuy_pb';
import type { SpecTemplateWrite } from '../../../core/groupbuy/groupbuy.service';
import { UiButton } from '../../../shared/ui/button/button';
import { UiDialogCancel, UiDialogFrame } from '../../../shared/ui/dialog/dialog-frame';
import { UiDialogRef } from '../../../shared/ui/dialog/dialog.service';
import { UiField, UiInput } from '../../../shared/ui/field/field';
import {
  blankSpecValue,
  SPEC_FIELD_ORDER,
  type SpecField,
  specErrors,
  specPayload,
  specValueOf,
} from './template-view';

export interface SpecTemplateDialogData {
  /** Unset adds a template; set edits it. */
  template: SpecTemplate | null;
  /** Rejects with an Error whose message is the sentence to show by the buttons. */
  run: (payload: SpecTemplateWrite, editing: SpecTemplate | null) => Promise<void>;
  /** 刪除 was pressed: the dialog closes right after, and the page asks to confirm. */
  remove: (template: SpecTemplate) => void;
}

/**
 * 新增規格模板 / 編輯規格模板: a name and the spec names, one per line (a
 * dialog on desktop, a bottom sheet on phones). Closes with `true` once saved.
 */
@Component({
  selector: 'app-spec-template-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ReactiveFormsModule, UiButton, UiDialogCancel, UiDialogFrame, UiField, UiInput],
  template: `
    <ui-dialog-frame [title]="editing ? '編輯規格模板' : '新增規格模板'" [error]="error()">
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
          label="規格名稱"
          hint="一行一個規格名稱，依照順序排列"
          [error]="errorOf('specNames')"
        >
          <textarea
            uiInput
            data-field="specNames"
            formControlName="specNames"
            rows="6"
            (blur)="touch('specNames')"
          ></textarea>
        </ui-field>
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
  `,
})
export class SpecTemplateDialogComponent {
  protected readonly ref = inject<UiDialogRef<boolean>>(UiDialogRef);
  protected readonly data = inject<SpecTemplateDialogData>(DIALOG_DATA);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);

  protected readonly editing = this.data.template !== null;
  private readonly initial = this.data.template
    ? specValueOf(this.data.template)
    : blankSpecValue();

  protected readonly form = new FormGroup({
    name: new FormControl(this.initial.name, { nonNullable: true }),
    specNames: new FormControl(this.initial.specNames, { nonNullable: true }),
  });
  private readonly value = toSignal(this.form.valueChanges, {
    initialValue: this.form.getRawValue(),
  });
  private readonly errors = computed(() => {
    this.value();
    return specErrors(this.form.getRawValue());
  });
  private readonly submitted = signal(false);
  private readonly touched = signal<Partial<Record<SpecField, true>>>({});
  protected readonly error = signal('');

  protected errorOf(field: SpecField): string {
    return this.submitted() || this.touched()[field] ? (this.errors()[field] ?? '') : '';
  }

  protected touch(field: SpecField): void {
    this.touched.update((t) => ({ ...t, [field]: true }));
  }

  protected remove(t: SpecTemplate): void {
    if (this.ref.submitting()) return;
    this.data.remove(t);
    this.ref.close();
  }

  protected async submit(): Promise<void> {
    if (this.ref.submitting()) return;
    this.submitted.set(true);
    const errors = this.errors();
    const first = SPEC_FIELD_ORDER.find((f) => errors[f]);
    if (first) {
      this.host.nativeElement.querySelector<HTMLElement>(`[data-field="${first}"]`)?.focus();
      return;
    }
    this.error.set('');
    this.ref.submitting.set(true);
    try {
      await this.data.run(specPayload(this.form.getRawValue()), this.data.template);
    } catch (err) {
      this.ref.submitting.set(false);
      this.error.set(err instanceof Error ? err.message : '操作失敗，請再試一次');
      return;
    }
    this.ref.submitting.set(false);
    this.ref.close(true);
  }
}
