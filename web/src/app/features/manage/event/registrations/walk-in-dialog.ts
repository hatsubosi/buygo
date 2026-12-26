import { DIALOG_DATA } from '@angular/cdk/dialog';
import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { FormControl, ReactiveFormsModule } from '@angular/forms';
import type { EventItem, Registration } from '../../../../core/api/gen/buygo/v1/event_pb';
import { registrantName } from '../../../../core/event/registrant-name';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiDialogCancel, UiDialogFrame } from '../../../../shared/ui/dialog/dialog-frame';
import { UiDialogRef } from '../../../../shared/ui/dialog/dialog.service';
import { UiField, UiInput } from '../../../../shared/ui/field/field';
import { itemLine, savedSeats } from '../../../event/event-page';
import { ItemsPickerComponent } from '../../../event/items-picker';
import { hasArrived } from './registrations-view';

/** RG-21, as the server counts characters. */
const MAX_NAME = 50;
const MAX_NOTE = 500;

export interface WalkInDialogData {
  items: readonly EventItem[];
  /** 修改報名: the walk-in to change. Without it the dialog adds one. */
  registration?: Registration;
  /**
   * AddWalkInRegistration or UpdateWalkInRegistration; rejects with an Error
   * whose message is the sentence to show.
   */
  run: (name: string, seats: ReadonlyMap<string, number>, note: string) => Promise<Registration>;
  /** 移除報名 was pressed; the dialog closes right after, and the page asks to confirm. */
  remove: (registration: Registration) => void;
}

/**
 * 現場報名 (RG-21, RG-22): someone at the door with no account. A name, the
 * items and a note; no user to look up and no contact. One press sends one
 * request: a second add would be a second person. Closes with the saved
 * registration.
 */
@Component({
  selector: 'app-walk-in-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    ItemsPickerComponent,
    ReactiveFormsModule,
    UiButton,
    UiDialogCancel,
    UiDialogFrame,
    UiField,
    UiInput,
  ],
  template: `
    <ui-dialog-frame [title]="title" [error]="error()">
      <form class="form" novalidate (submit)="submit($event)">
        <ui-field label="名字" [error]="nameError()">
          <input uiInput [formControl]="name" autocomplete="off" data-testid="walk-in-name" />
        </ui-field>
      </form>
      <app-items-picker
        [lines]="lines"
        [seats]="seats()"
        [editing]="true"
        framed
        (seatsChange)="setSeats($event.id, $event.quantity)"
      />
      @if (seatsError()) {
        <p class="field-error" role="alert">{{ seatsError() }}</p>
      }
      <ui-field
        label="備註"
        optional
        hint="不要在這裡寫電話、帳號等聯絡方式。"
        [error]="noteError()"
      >
        <textarea uiInput rows="2" [formControl]="note" data-testid="walk-in-note"></textarea>
      </ui-field>
      @if (data.registration; as r) {
        <div class="remove">
          <button
            uiButton="text-danger"
            type="button"
            [disabled]="arrived || ref.submitting()"
            [attr.aria-describedby]="arrived ? 'remove-why' : null"
            (click)="remove(r)"
          >
            移除報名
          </button>
          @if (arrived) {
            <span class="why" id="remove-why">有已到名額，不能移除</span>
          }
        </div>
      }
      <ng-container uiDialogFooter>
        <button uiButton="secondary" type="button" uiDialogCancel>取消</button>
        <button uiButton="primary" type="button" [submitting]="ref.submitting()" (click)="save()">
          {{ data.registration ? '儲存修改' : '建立報名' }}
        </button>
      </ng-container>
    </ui-dialog-frame>
  `,
  styles: `
    .form {
      display: flex;
      flex-direction: column;
    }
    .field-error {
      margin: 0;
      color: var(--danger);
      font-size: 13px;
    }
    app-items-picker {
      margin-bottom: 4px;
    }
    /* Away from the fields, at the end: it takes the whole registration away. */
    .remove {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 4px 10px;
      margin-top: 4px;
      padding-top: 8px;
      border-top: 1px solid var(--line);
    }
    .why {
      color: var(--text-muted);
      font-size: 13px;
    }
  `,
})
export class WalkInDialogComponent {
  protected readonly ref = inject<UiDialogRef<Registration>>(UiDialogRef);
  protected readonly data = inject<WalkInDialogData>(DIALOG_DATA);

  protected readonly title = this.data.registration
    ? `修改報名：${registrantName(this.data.registration)}`
    : '現場報名';
  protected readonly lines = this.data.items.map((i) => itemLine(i, this.data.registration));
  /** Seats have arrived: 移除報名 is refused (RG-10). */
  protected readonly arrived = !!this.data.registration && hasArrived(this.data.registration);

  protected readonly name = new FormControl(this.data.registration?.walkInName ?? '', {
    nonNullable: true,
  });
  protected readonly note = new FormControl(this.data.registration?.contact?.note ?? '', {
    nonNullable: true,
  });
  protected readonly seats = signal<ReadonlyMap<string, number>>(
    savedSeats(this.data.registration),
  );
  protected readonly error = signal('');
  private readonly submitted = signal(false);
  /** What the last press checked: the fields are read when 建立報名 is pressed. */
  private readonly checked = signal({ name: '', note: '' });

  protected readonly nameError = computed(() => {
    if (!this.submitted()) return '';
    const name = this.checked().name.trim();
    if (!name) return '請填寫名字';
    return [...name].length > MAX_NAME ? `名字最多 ${MAX_NAME} 個字` : '';
  });
  protected readonly noteError = computed(() =>
    this.submitted() && [...this.checked().note.trim()].length > MAX_NOTE
      ? `備註最多 ${MAX_NOTE} 個字`
      : '',
  );
  protected readonly seatsError = computed(() =>
    this.submitted() && ![...this.seats().values()].some((q) => q > 0) ? '至少選一個項目' : '',
  );

  protected setSeats(id: string, quantity: number): void {
    this.seats.update((m) => new Map(m).set(id, quantity));
  }

  protected remove(r: Registration): void {
    if (this.arrived || this.ref.submitting()) return;
    this.data.remove(r);
    this.ref.close();
  }

  /** Enter in the name field. */
  protected submit(event: globalThis.Event): void {
    event.preventDefault();
    void this.save();
  }

  protected async save(): Promise<void> {
    if (this.ref.submitting()) return;
    this.submitted.set(true);
    this.checked.set({ name: this.name.value, note: this.note.value });
    if (this.nameError() || this.noteError() || this.seatsError()) return;
    this.error.set('');
    this.ref.submitting.set(true);
    try {
      const saved = await this.data.run(
        this.name.value.trim(),
        this.seats(),
        this.note.value.trim(),
      );
      this.ref.submitting.set(false);
      this.ref.close(saved);
    } catch (err) {
      this.ref.submitting.set(false);
      this.error.set(err instanceof Error ? err.message : '操作失敗，請再試一次');
    }
  }
}
