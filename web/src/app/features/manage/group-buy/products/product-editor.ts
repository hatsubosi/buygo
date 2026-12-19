import { DIALOG_DATA } from '@angular/cdk/dialog';
import {
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  computed,
  ElementRef,
  inject,
  Injector,
  signal,
} from '@angular/core';
import { ReactiveFormsModule, type AbstractControl } from '@angular/forms';
import {
  type Product,
  type ProductInput,
  RoundingMethod,
  type SpecTemplate,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { ImagePurpose } from '../../../../core/api/gen/buygo/v1/upload_pb';
import type { UploadedImage } from '../../../../core/upload/image-upload.service';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiChoice } from '../../../../shared/ui/choice/choice';
import { UiDialogCancel, UiDialogFrame } from '../../../../shared/ui/dialog/dialog-frame';
import { UiDialogRef } from '../../../../shared/ui/dialog/dialog.service';
import { UiField, UiInput } from '../../../../shared/ui/field/field';
import { UiSkeleton } from '../../../../shared/ui/skeleton/skeleton';
import { coverColour } from '../../../../shared/utils/cover-colour';
import { ROUNDING_DIGITS, ROUNDING_METHODS } from '../settings/settings-form';
import {
  addSpec,
  applySpecNames,
  clearSpecPrices,
  PRODUCT_LIMITS,
  productFieldError,
  productForm,
  type SpecGroup,
  toProductInput,
} from './product-form';

export interface ProductEditorData {
  /** Unset: a new product. */
  product?: Product;
  currency: string;
  /** Whole-order pricing: products have no rate or rounding of their own (PR-11). */
  wholeOrder: boolean;
  /** Open on the template list (the page's 套用規格模板). */
  startWithTemplate?: boolean;
  /** Open scrolled to this spec, its name selected (the page's 編輯 on a spec line). */
  focusSpecId?: string;
  /** Each rejects with an Error whose message is the sentence to show. */
  save: (input: ProductInput) => Promise<void>;
  remove: () => Promise<void>;
  loadTemplates: () => Promise<SpecTemplate[]>;
  upload: (file: File, purpose: ImagePurpose) => Promise<UploadedImage>;
}

type Step = 'form' | 'templates' | 'delete';

/** What the dialog closed after; undefined when cancelled. */
export type EditorResult = 'saved' | 'deleted';

/**
 * 新增商品 / 編輯商品: a dialog on wide screens, the whole screen on phones.
 * A product without variants shows only 數量上限 and 每人限購 (its default
 * spec); 加規格 turns it into one with named specs (A-1e). Picking a template
 * and confirming a delete change the dialog's content, never open a second.
 */
@Component({
  selector: 'app-product-editor',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    ReactiveFormsModule,
    UiButton,
    UiChoice,
    UiDialogCancel,
    UiDialogFrame,
    UiField,
    UiInput,
    UiSkeleton,
  ],
  templateUrl: './product-editor.html',
  styleUrl: './product-editor.css',
})
export class ProductEditorComponent {
  protected readonly ref = inject<UiDialogRef<EditorResult>>(UiDialogRef);
  protected readonly data = inject<ProductEditorData>(DIALOG_DATA);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly injector = inject(Injector);

  protected readonly form = productForm(this.data.product);
  protected readonly c = this.form.controls;
  protected readonly limits = PRODUCT_LIMITS;
  protected readonly roundingDigits = ROUNDING_DIGITS;
  protected readonly roundingMethods = ROUNDING_METHODS;
  protected readonly RoundingMethod = RoundingMethod;
  protected readonly isNew = !this.data.product;
  /** The flat colour of a product picture that is missing; the neutral one before it is saved. */
  protected readonly thumbBackground = coverColour(this.data.product?.id);

  protected readonly step = signal<Step>('form');
  protected readonly error = signal('');
  protected readonly uploading = signal('');
  protected readonly templates = signal<SpecTemplate[] | null>(null);
  protected readonly chosen = signal<SpecTemplate | null>(null);
  /** Bumped when the spec list changes shape, so the template re-reads it. */
  private readonly specsVersion = signal(0);
  protected readonly specs = computed(() => {
    this.specsVersion();
    return this.c.specs.controls;
  });
  protected readonly title = computed(() => {
    switch (this.step()) {
      case 'templates':
        return '套用規格模板';
      case 'delete':
        return '刪除這項商品？';
      default:
        return this.isNew ? '新增商品' : '編輯商品';
    }
  });

  constructor() {
    if (this.data.startWithTemplate) void this.showTemplates();
    else if (this.data.focusSpecId) this.focusSpec(this.data.focusSpecId);
  }

  private focusSpec(specId: string): void {
    const index = this.c.specs.controls.findIndex((s) => s.controls.id.value === specId);
    if (index < 0) return;
    // The dialog puts focus on its first field once it has rendered; move it
    // after that, on the next task, or the product name would win.
    afterNextRender(
      () =>
        setTimeout(() => {
          const input = this.host.nativeElement.querySelectorAll<HTMLInputElement>(
            '.spec__name input',
          )[index] as HTMLInputElement | undefined;
          if (!input) return;
          input.closest('li')?.scrollIntoView({ block: 'center' });
          input.focus();
          input.select();
        }),
      { injector: this.injector },
    );
  }

  protected err(control: AbstractControl, label: string): string {
    return control.touched || control.dirty ? productFieldError(control, label) : '';
  }

  protected addSpec(): void {
    addSpec(this.form);
    this.specsVersion.update((v) => v + 1);
    afterNextRender(
      () => {
        const names =
          this.host.nativeElement.querySelectorAll<HTMLInputElement>('.spec__name input');
        names[names.length - 1]?.focus();
      },
      { injector: this.injector },
    );
  }

  protected samePrice(): void {
    clearSpecPrices(this.form);
  }

  protected removeSpec(index: number): void {
    this.c.specs.removeAt(index);
    this.c.specs.markAsDirty();
    this.specsVersion.update((v) => v + 1);
  }

  protected async showTemplates(): Promise<void> {
    this.error.set('');
    this.step.set('templates');
    if (this.templates()) return;
    try {
      this.templates.set(await this.data.loadTemplates());
    } catch {
      this.error.set('讀取規格模板失敗');
    }
  }

  protected applyTemplate(): void {
    const t = this.chosen();
    if (t) applySpecNames(this.form, t.specNames);
    this.specsVersion.update((v) => v + 1);
    this.chosen.set(null);
    this.step.set('form');
  }

  protected backToForm(): void {
    this.error.set('');
    this.step.set('form');
  }

  protected async upload(input: HTMLInputElement, spec?: SpecGroup): Promise<void> {
    const file = input.files?.[0];
    input.value = '';
    if (!file) return;
    this.error.set('');
    const target = spec ?? this.form;
    this.uploading.set(spec ? `spec:${this.c.specs.controls.indexOf(spec)}` : 'product');
    try {
      const img = await this.data.upload(file, spec ? ImagePurpose.SPEC : ImagePurpose.PRODUCT);
      target.controls.imageKey.setValue(img.key);
      target.controls.imageUrl.setValue(img.publicUrl);
      target.controls.externalImageUrl.setValue('');
      target.markAsDirty();
      this.ref.dirty.set(true);
    } catch (err) {
      this.error.set(err instanceof Error ? err.message : '圖片上傳失敗，請再試一次');
    } finally {
      this.uploading.set('');
    }
  }

  protected removeImage(spec?: SpecGroup): void {
    const target = spec ?? this.form;
    target.controls.imageKey.setValue('');
    target.controls.imageUrl.setValue('');
    target.controls.externalImageUrl.setValue('');
    target.markAsDirty();
  }

  protected async save(): Promise<void> {
    this.error.set('');
    this.form.markAllAsTouched();
    if (this.form.invalid) {
      this.error.set('有欄位需要修改');
      afterNextRender(
        () => this.host.nativeElement.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus(),
        { injector: this.injector },
      );
      return;
    }
    await this.run(() => this.data.save(toProductInput(this.form)), 'saved');
  }

  protected async remove(): Promise<void> {
    this.error.set('');
    await this.run(() => this.data.remove(), 'deleted');
  }

  private async run(work: () => Promise<void>, result: EditorResult): Promise<void> {
    this.ref.submitting.set(true);
    try {
      await work();
      this.ref.submitting.set(false);
      this.ref.close(result);
    } catch (err) {
      this.ref.submitting.set(false);
      this.error.set(err instanceof Error ? err.message : '操作失敗，請再試一次');
    }
  }
}
