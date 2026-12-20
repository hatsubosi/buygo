import {
  booleanAttribute,
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
  output,
} from '@angular/core';
import { UiAdd } from '../add/add';
import { UiButton } from '../button/button';
import { coverColour } from '../../utils/cover-colour';

/**
 * One picture of a form (a cover, a product picture): what is there now, a
 * button that opens the device's file picker, and 移除 once there is one.
 * The page uploads the file it is handed (`picked`) and sets `url`; `busy`
 * while that runs. Without a picture the thumb is the flat colour of the item
 * (`itemId`; neutral before it is saved) with `what` written on it.
 * `add` is for a picture most rows do without (a spec's): only a 「加上⋯」
 * button until there is one. `of` says whose it is, for a screen reader, when
 * a form has several (上傳規格圖：黑 M).
 * `<ui-image-pick what="商品圖" [itemId]="id" [url]="url()" [busy]="busy()"
 *    (picked)="upload($event)" (removed)="clear()" />`
 */
@Component({
  selector: 'ui-image-pick',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiAdd, UiButton],
  host: { '[class.add]': 'add()' },
  template: `
    @if (url(); as src) {
      <img class="thumb" [src]="src" alt="" referrerpolicy="no-referrer" />
    } @else if (!add()) {
      <span
        class="thumb empty"
        aria-hidden="true"
        [class.plain]="!itemId()"
        [style.background]="background()"
        >{{ what() }}</span
      >
    }
    @if (add() && !url()) {
      <button uiAdd [disabled]="busy()" [attr.aria-label]="label()" (click)="file.click()">
        {{ what() }}
      </button>
    } @else {
      <button
        uiButton="secondary"
        size="small"
        type="button"
        [submitting]="busy()"
        [attr.aria-label]="label()"
        (click)="file.click()"
      >
        {{ url() ? '更換' : '上傳' }}{{ what() }}
      </button>
    }
    <input
      #file
      class="file"
      type="file"
      accept="image/*"
      tabindex="-1"
      aria-hidden="true"
      (change)="pick(file)"
    />
    @if (url() && !busy()) {
      <button uiButton="text-danger" size="small" type="button" (click)="removed.emit()">
        移除<span class="sr-only">{{ what() }}{{ of() ? '：' + of() : '' }}</span>
      </button>
    }
  `,
  styles: `
    :host {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 10px;
    }
    .thumb {
      flex: none;
      width: 64px;
      height: 64px;
      border-radius: var(--radius-card);
      object-fit: cover;
    }
    :host(.add) .thumb {
      width: 44px;
      height: 44px;
    }
    .empty {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      /* It sits on one of the cover colours, which only --on-cover is checked against. */
      color: var(--on-cover);
      font-size: 13px;
    }
    /* Not saved yet: the neutral ground, with the quiet text that is checked against it. */
    .empty.plain {
      color: var(--text-muted);
    }
    .file {
      position: absolute;
      width: 1px;
      height: 1px;
      overflow: hidden;
      clip-path: inset(50%);
      opacity: 0;
    }
  `,
})
export class UiImagePick {
  /** What the picture is, as the buttons say it: 商品圖, 封面圖, 規格圖. */
  readonly what = input.required<string>();
  /** The ID of what the picture belongs to; '' or undefined before it is saved. */
  readonly itemId = input<string | undefined>('');
  readonly url = input('');
  readonly busy = input(false, { transform: booleanAttribute });
  readonly add = input(false, { transform: booleanAttribute });
  readonly of = input('');

  readonly picked = output<File>();
  readonly removed = output<void>();

  protected readonly background = computed(() => coverColour(this.itemId() || undefined));
  protected readonly label = computed(() =>
    this.of() ? `${this.url() ? '更換' : '上傳'}${this.what()}：${this.of()}` : null,
  );

  /** Hands the chosen file over and empties the field, so the same file can be chosen again. */
  protected pick(field: HTMLInputElement): void {
    const file = field.files?.[0];
    field.value = '';
    if (file) this.picked.emit(file);
  }
}
