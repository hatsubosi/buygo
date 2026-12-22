import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  ElementRef,
  inject,
  input,
  output,
  signal,
  untracked,
} from '@angular/core';
import { NgTemplateOutlet } from '@angular/common';
import { toSignal } from '@angular/core/rxjs-interop';
import { FormControl, FormGroup, ReactiveFormsModule } from '@angular/forms';
import type { Announcement } from '../../../core/api/gen/buygo/v1/user_pb';
import { UiAdd, UiAdds } from '../../../shared/ui/add/add';
import { UiButton } from '../../../shared/ui/button/button';
import { UiChoice } from '../../../shared/ui/choice/choice';
import { UiDialogRef } from '../../../shared/ui/dialog/dialog.service';
import { UiField, UiInput } from '../../../shared/ui/field/field';
import { UiSheet } from '../../../shared/ui/sheet/sheet';
import { withZoneHint } from '../../../shared/utils/local-time';
import {
  type AnnouncementField,
  announcementErrors,
  announcementPayload,
  type AnnouncementPayload,
  type AnnouncementValue,
  blankValue,
  FIELD_ORDER,
  valueOf,
} from './announcement-view';

/**
 * The one form for 新增公告 and 編輯公告: in the
 * side panel on desktop, inside the bottom sheet on phones. `run` does the
 * RPC and rejects with an Error whose message is the sentence to show next to
 * the button; the typed input stays then.
 */
@Component({
  selector: 'app-announcement-form',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    NgTemplateOutlet,
    ReactiveFormsModule,
    UiAdd,
    UiAdds,
    UiButton,
    UiChoice,
    UiField,
    UiInput,
    UiSheet,
  ],
  host: { '[class.in-sheet]': '!heading()' },
  template: `
    @if (heading()) {
      <ui-sheet [heading]="editing() ? '編輯公告' : '新增公告'" padded>
        <ng-container [ngTemplateOutlet]="body" />
      </ui-sheet>
    } @else {
      <ng-container [ngTemplateOutlet]="body" />
    }
    <ng-template #body>
      <form class="form" novalidate [formGroup]="form" (ngSubmit)="submit()">
        <ui-field label="標題" [error]="errorOf('title')">
          <input
            uiInput
            data-field="title"
            formControlName="title"
            autocomplete="off"
            placeholder="一行說完重點"
            (blur)="touch('title')"
          />
        </ui-field>
        <ui-field label="內文" optional hint="純文字，可換行" [error]="errorOf('body')">
          <textarea
            uiInput
            data-field="body"
            formControlName="body"
            rows="4"
            (blur)="touch('body')"
          ></textarea>
        </ui-field>
        <ui-field label="開始顯示時間" [hint]="startsHint()" [error]="errorOf('startsAt')">
          <input
            uiInput
            data-field="startsAt"
            type="datetime-local"
            formControlName="startsAt"
            (blur)="touch('startsAt')"
          />
        </ui-field>
        @if (showEnds()) {
          <ui-field label="結束顯示時間" optional [hint]="endsHint()" [error]="errorOf('endsAt')">
            <input
              uiInput
              data-field="endsAt"
              type="datetime-local"
              formControlName="endsAt"
              (blur)="touch('endsAt')"
            />
          </ui-field>
        } @else {
          <div uiAdds>
            <button uiAdd (click)="addEnds()">結束顯示時間 <small>不加就一直顯示</small></button>
          </div>
        }
        <ui-choice><input type="checkbox" formControlName="pinned" />置頂</ui-choice>
        <div class="actions">
          @if (error()) {
            <p class="error" role="alert">{{ error() }}</p>
          }
          <div class="buttons">
            @if (editing()) {
              <button
                uiButton="secondary"
                type="button"
                [disabled]="submitting()"
                (click)="cancel()"
              >
                取消
              </button>
            }
            <button uiButton="primary" type="submit" size="page" [submitting]="submitting()">
              {{ editing() ? '儲存' : '發佈' }}
            </button>
          </div>
          @if (editing()) {
            <div class="remove">
              <button
                uiButton="text-danger"
                type="button"
                [disabled]="submitting()"
                (click)="remove()"
              >
                刪除
              </button>
            </div>
          }
        </div>
      </form>
    </ng-template>
  `,
  styles: `
    :host {
      display: block;
    }

    .form {
      display: flex;
      flex-direction: column;
      gap: 12px;
    }

    .actions {
      display: flex;
      flex-direction: column;
      gap: 8px;
    }

    .error {
      margin: 0;
      padding: 10px 14px;
      border-radius: 10px;
      background: var(--danger-bg);
      color: var(--danger);
      font-size: 13px;
    }

    .buttons {
      display: flex;
      flex-wrap: wrap;
      gap: 12px;
    }

    .buttons > * {
      flex: 1 1 0;
    }

    @media (min-width: 768px) {
      .buttons {
        justify-content: flex-start;
      }

      .buttons > * {
        flex: 0 0 auto;
      }
    }

    /* In the bottom sheet the buttons stay at the foot while the fields scroll. */
    :host(.in-sheet) .actions {
      position: sticky;
      bottom: 0;
      padding: 8px 0 env(safe-area-inset-bottom);
      background: var(--surface);
    }
  `,
})
export class AnnouncementFormComponent {
  protected readonly startsHint = () => withZoneHint('到這個時間才會出現');
  protected readonly endsHint = () => withZoneHint('不填就一直顯示');
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  /** Set when the form sits in a bottom sheet: closing is refused while saving. */
  private readonly dialogRef = inject(UiDialogRef, { optional: true });

  /** The announcement to edit; null creates one. */
  readonly announcement = input<Announcement | null>(null);
  /** Does the save. Rejects with an Error whose message is the sentence to show. */
  readonly run =
    input.required<(payload: AnnouncementPayload, editing: Announcement | null) => Promise<void>>();
  /** The panel has its own heading; the sheet's frame already has a title. */
  readonly heading = input(true);

  /** The save went through. */
  readonly saved = output<void>();
  /** 取消 was pressed. */
  readonly cancelled = output<void>();
  /** 刪除 was pressed (only offered while editing). */
  readonly removed = output<void>();
  /** The optional end time is on the form: it has a value, or 加上 was pressed. */
  protected readonly showEnds = signal(false);

  protected readonly editing = computed(() => this.announcement() !== null);
  protected readonly form = new FormGroup({
    title: new FormControl('', { nonNullable: true }),
    body: new FormControl('', { nonNullable: true }),
    startsAt: new FormControl('', { nonNullable: true }),
    endsAt: new FormControl('', { nonNullable: true }),
    pinned: new FormControl(false, { nonNullable: true }),
  });
  private readonly value = toSignal(this.form.valueChanges, {
    initialValue: this.form.getRawValue(),
  });
  private readonly baseline = signal<AnnouncementValue>(blankValue(new Date()));
  private readonly submitted = signal(false);
  private readonly touched = signal<Partial<Record<AnnouncementField, true>>>({});
  private readonly errors = computed(() => announcementErrors(this.current(), this.announcement()));

  protected readonly submitting = signal(false);
  protected readonly error = signal('');

  /** There is typed input that a reset would lose. */
  readonly dirty = computed(() => {
    const now = this.current();
    const base = this.baseline();
    return (
      now.title !== base.title ||
      now.body !== base.body ||
      now.pinned !== base.pinned ||
      now.startsAt !== base.startsAt ||
      now.endsAt !== base.endsAt
    );
  });
  readonly busy = this.submitting.asReadonly();

  constructor() {
    effect(() => {
      const a = this.announcement();
      untracked(() => this.reset(a));
    });
  }

  /** Puts the cursor in the title (after pressing 編輯 on a row). */
  focusTitle(): void {
    this.focusField('title');
  }

  protected errorOf(field: AnnouncementField): string {
    return this.submitted() || this.touched()[field] ? (this.errors()[field] ?? '') : '';
  }

  protected touch(field: AnnouncementField): void {
    this.touched.update((t) => ({ ...t, [field]: true }));
  }

  protected cancel(): void {
    this.cancelled.emit();
  }

  protected remove(): void {
    if (this.submitting()) return;
    this.removed.emit();
  }

  protected addEnds(): void {
    this.showEnds.set(true);
    setTimeout(() => this.focusField('endsAt'));
  }

  protected async submit(): Promise<void> {
    if (this.submitting()) return;
    this.submitted.set(true);
    const errors = this.errors();
    const first = FIELD_ORDER.find((f) => errors[f]);
    if (first) {
      this.focusField(first);
      return;
    }
    const editing = this.announcement();
    this.error.set('');
    this.setSubmitting(true);
    try {
      await this.run()(announcementPayload(this.current(), editing), editing);
    } catch (err) {
      this.setSubmitting(false);
      this.error.set(err instanceof Error ? err.message : '操作失敗，請再試一次');
      return;
    }
    this.setSubmitting(false);
    if (!editing) this.reset(null);
    this.saved.emit();
  }

  private current(): AnnouncementValue {
    // `value` fires on every change; reading it makes this follow the form.
    this.value();
    return this.form.getRawValue();
  }

  private reset(announcement: Announcement | null): void {
    const base = announcement ? valueOf(announcement) : blankValue(new Date());
    this.form.reset(base);
    this.baseline.set(base);
    this.showEnds.set(base.endsAt !== '');
    this.submitted.set(false);
    this.touched.set({});
    this.error.set('');
  }

  private setSubmitting(value: boolean): void {
    this.submitting.set(value);
    this.dialogRef?.submitting.set(value);
  }

  private focusField(field: AnnouncementField): void {
    this.host.nativeElement.querySelector<HTMLElement>(`[data-field="${field}"]`)?.focus();
  }
}
