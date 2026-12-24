import { DIALOG_DATA } from '@angular/cdk/dialog';
import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { FormControl, ReactiveFormsModule } from '@angular/forms';
import type { ReopenDeadline } from '../../../../core/groupbuy/groupbuy.service';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiDialogCancel, UiDialogFrame } from '../../../../shared/ui/dialog/dialog-frame';
import { UiDialogRef } from '../../../../shared/ui/dialog/dialog.service';
import { UiField, UiInput } from '../../../../shared/ui/field/field';
import { UiSkeleton } from '../../../../shared/ui/skeleton/skeleton';
import { fromInput, withDeviceZone } from '../../../../shared/utils/local-time';

export interface StatusDialogData {
  title: string;
  body: string;
  action: string;
  /** Archiving is destructive: a danger button. */
  danger: boolean;
  /** Reopening after the deadline passed: ask for a new one or none (GB-04). */
  askDeadline: boolean;
  /** Rejects with an Error whose message is the server's reason. */
  run: (reopen: ReopenDeadline) => Promise<void>;
  /** What the change does to opened bundles; read when the dialog opens. */
  notes?: () => Promise<string[]>;
}

/** Confirms a status change; shows the server's reason when it refuses. */
@Component({
  selector: 'app-status-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    ReactiveFormsModule,
    UiButton,
    UiDialogCancel,
    UiDialogFrame,
    UiField,
    UiInput,
    UiSkeleton,
  ],
  template: `
    <ui-dialog-frame [title]="data.title" [error]="error()">
      <p>{{ data.body }}</p>
      @if (notes() === null) {
        @if (notesFailed()) {
          <p role="alert">
            讀不到套組的現況。
            <button uiButton="text" size="small" type="button" (click)="readNotes()">重試</button>
          </p>
        } @else {
          <ui-skeleton />
        }
      } @else {
        @for (note of notes(); track note) {
          <p data-testid="status-note">{{ note }}</p>
        }
      }
      @if (data.askDeadline) {
        <ui-field label="新的截止時間" optional [hint]="hint" [error]="deadlineError()">
          <input uiInput type="datetime-local" [formControl]="deadline" />
        </ui-field>
      }
      <ng-container uiDialogFooter>
        <button uiButton="secondary" type="button" uiDialogCancel>取消</button>
        <button
          [uiButton]="data.danger ? 'danger' : 'primary'"
          type="button"
          [submitting]="ref.submitting()"
          [disabled]="notes() === null"
          (click)="confirm()"
        >
          {{ data.action }}
        </button>
      </ng-container>
    </ui-dialog-frame>
  `,
})
export class StatusDialogComponent {
  protected readonly ref = inject<UiDialogRef<boolean>>(UiDialogRef);
  protected readonly data = inject<StatusDialogData>(DIALOG_DATA);
  protected readonly deadline = new FormControl('', { nonNullable: true });
  protected readonly hint = withDeviceZone('原本的截止時間已經過了。留空就是不設截止時間。');
  protected readonly error = signal('');
  protected readonly deadlineError = signal('');
  /** Null while they are being read, and after the read failed. */
  protected readonly notes = signal<string[] | null>(this.data.notes ? null : []);
  protected readonly notesFailed = signal(false);

  constructor() {
    if (this.data.notes) void this.readNotes();
  }

  protected async readNotes(): Promise<void> {
    const read = this.data.notes;
    if (!read) return;
    this.notesFailed.set(false);
    try {
      this.notes.set(await read());
    } catch {
      this.notesFailed.set(true);
    }
  }

  protected async confirm(): Promise<void> {
    this.error.set('');
    this.deadlineError.set('');
    let reopen: ReopenDeadline;
    if (this.data.askDeadline) {
      const value = this.deadline.value;
      const when = value ? fromInput(value) : undefined;
      if (value && !when) {
        this.deadlineError.set('請填完整的日期與時間');
        return;
      }
      reopen = when ? { newDeadline: when } : { clearDeadline: true };
    }
    this.ref.submitting.set(true);
    try {
      await this.data.run(reopen);
      this.ref.submitting.set(false);
      this.ref.close(true);
    } catch (err) {
      this.ref.submitting.set(false);
      this.error.set(err instanceof Error ? err.message : '操作失敗，請再試一次');
    }
  }
}
