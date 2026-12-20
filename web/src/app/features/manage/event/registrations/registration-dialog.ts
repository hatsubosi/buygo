import { DIALOG_DATA } from '@angular/cdk/dialog';
import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { FormControl, FormGroup, ReactiveFormsModule } from '@angular/forms';
import { ContactPlatform, type UserRef } from '../../../../core/api/gen/buygo/v1/common_pb';
import type { EventItem, Registration } from '../../../../core/api/gen/buygo/v1/event_pb';
import type { ContactDraft } from '../../../../core/groupbuy/order-draft';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiDialogCancel, UiDialogFrame } from '../../../../shared/ui/dialog/dialog-frame';
import { UiDialogRef } from '../../../../shared/ui/dialog/dialog.service';
import { UiField, UiInput } from '../../../../shared/ui/field/field';
import { itemLine, savedSeats } from '../../../event/event-page';
import { ItemsPickerComponent } from '../../../event/items-picker';
import { CONTACT_PLATFORMS, contactErrors, type ContactField } from '../../../groupbuy/checkout';

export interface RegistrationDialogData {
  items: readonly EventItem[];
  /** 修改報名: the registration to change. Without it the dialog starts at 替別人報名. */
  registration?: Registration;
  /** Resolves to the user, or rejects with an Error whose message says why not. */
  lookup: (userId: string) => Promise<UserRef>;
  /** This user's registration on the event, if they have one. */
  find: (userId: string) => Promise<Registration | undefined>;
  /** AdjustRegistration; rejects with an Error whose message is the sentence to show. */
  run: (
    userId: string,
    seats: ReadonlyMap<string, number>,
    contact: ContactDraft,
  ) => Promise<Registration>;
}

/**
 * 修改報名 and 替別人報名: the items with their seats (the same
 * picker as the member's page) and the contact, sent with AdjustRegistration. 替別人報名 first
 * asks for the user ID (LookupUser); someone already registered gets
 * 修改報名 with 「他已經報名了」. Closes with the saved registration.
 */
@Component({
  selector: 'app-registration-dialog',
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
    <ui-dialog-frame [title]="title()" [error]="error()">
      @if (!user()) {
        <form class="form" (ngSubmit)="lookup()">
          <ui-field
            label="使用者 ID"
            hint="對方在「個人」頁看得到自己的使用者 ID。"
            [error]="lookupError()"
          >
            <input uiInput [formControl]="userId" autocomplete="off" data-testid="lookup-id" />
          </ui-field>
        </form>
      } @else {
        @if (user(); as u) {
          <div class="who">
            @if (u.avatarUrl) {
              <img class="avatar" [src]="u.avatarUrl" alt="" width="40" height="40" />
            }
            <strong>{{ u.displayName }}</strong>
          </div>
        }
        @if (notice()) {
          <p class="notice" role="status">{{ notice() }}</p>
        }
        <app-items-picker
          [lines]="lines()"
          [seats]="seats()"
          [editing]="true"
          framed
          (seatsChange)="setSeats($event.id, $event.quantity)"
        />
        @if (seatsError()) {
          <p class="field-error" role="alert">{{ seatsError() }}</p>
        }
        <form class="form" [formGroup]="contact" novalidate (ngSubmit)="save()">
          <div class="row">
            <ui-field label="聯絡方式" [error]="contactError('platform')">
              <select uiInput formControlName="platform">
                <option [ngValue]="0">請選擇</option>
                @for (p of platforms; track p.value) {
                  <option [ngValue]="p.value">{{ p.label }}</option>
                }
              </select>
            </ui-field>
            <ui-field label="ID" [error]="contactError('handle')">
              <input uiInput type="text" formControlName="handle" autocomplete="off" />
            </ui-field>
          </div>
          <ui-field label="備註" optional [error]="contactError('note')">
            <textarea uiInput rows="2" formControlName="note"></textarea>
          </ui-field>
        </form>
      }
      <ng-container uiDialogFooter>
        <button uiButton="secondary" type="button" uiDialogCancel>取消</button>
        @if (!user()) {
          <button uiButton="primary" type="button" [submitting]="looking()" (click)="lookup()">
            查詢名字
          </button>
        } @else {
          <button uiButton="primary" type="button" [submitting]="ref.submitting()" (click)="save()">
            {{ registration() ? '儲存修改' : '建立報名' }}
          </button>
        }
      </ng-container>
    </ui-dialog-frame>
  `,
  styles: `
    .form {
      display: flex;
      flex-direction: column;
      gap: 12px;
    }
    .row {
      display: grid;
      grid-template-columns: minmax(0, 1fr) minmax(0, 1fr);
      gap: 10px;
    }
    .who {
      display: flex;
      align-items: center;
      gap: 10px;
    }
    .avatar {
      border-radius: 50%;
      object-fit: cover;
    }
    .notice {
      margin: 0;
      padding: 8px 12px;
      border-radius: 10px;
      background: var(--surface-sunken);
    }
    .field-error {
      margin: 0;
      color: var(--danger);
      font-size: 13px;
    }
    app-items-picker {
      margin-bottom: 4px;
    }
  `,
})
export class RegistrationDialogComponent {
  protected readonly ref = inject<UiDialogRef<Registration>>(UiDialogRef);
  private readonly data = inject<RegistrationDialogData>(DIALOG_DATA);
  protected readonly platforms = CONTACT_PLATFORMS;

  protected readonly registration = signal(this.data.registration);
  protected readonly user = signal<UserRef | undefined>(this.data.registration?.user);
  protected readonly notice = signal('');
  protected readonly seats = signal<ReadonlyMap<string, number>>(
    savedSeats(this.data.registration),
  );
  protected readonly lines = computed(() =>
    this.data.items.map((i) => itemLine(i, this.registration())),
  );
  protected readonly title = computed(() =>
    this.registration() ? `修改報名：${this.user()?.displayName ?? ''}` : '替別人報名',
  );

  protected readonly userId = new FormControl('', { nonNullable: true });
  protected readonly looking = signal(false);
  protected readonly lookupError = signal('');
  protected readonly error = signal('');

  protected readonly contact = new FormGroup({
    platform: new FormControl<ContactPlatform>(ContactPlatform.UNSPECIFIED, { nonNullable: true }),
    handle: new FormControl('', { nonNullable: true }),
    note: new FormControl('', { nonNullable: true }),
  });
  private readonly contactValue = toSignal(this.contact.valueChanges, {
    initialValue: this.contact.getRawValue(),
  });
  private readonly submitted = signal(false);
  private readonly contactErrs = computed(() => {
    this.contactValue();
    return contactErrors(this.contact.getRawValue());
  });
  protected readonly seatsError = computed(() =>
    this.submitted() && ![...this.seats().values()].some((q) => q > 0) ? '至少選一個項目' : '',
  );

  constructor() {
    this.fillContact(this.data.registration);
  }

  protected contactError(field: ContactField): string {
    return this.submitted() ? (this.contactErrs()[field] ?? '') : '';
  }

  protected setSeats(id: string, quantity: number): void {
    this.seats.update((m) => new Map(m).set(id, quantity));
  }

  protected async lookup(): Promise<void> {
    const id = this.userId.value.trim().toLowerCase();
    this.lookupError.set('');
    if (!id) {
      this.lookupError.set('請貼上使用者 ID');
      return;
    }
    if (this.looking()) return;
    this.looking.set(true);
    try {
      const user = await this.data.lookup(id);
      const existing = await this.data.find(user.id);
      if (existing) {
        this.registration.set(existing);
        this.seats.set(savedSeats(existing));
        this.fillContact(existing);
        this.notice.set('他已經報名了，可以在這裡修改他的報名。');
      }
      this.user.set(user);
    } catch (err) {
      this.lookupError.set(err instanceof Error ? err.message : '查詢失敗，請再試一次');
    } finally {
      this.looking.set(false);
    }
  }

  protected async save(): Promise<void> {
    const user = this.user();
    if (!user || this.ref.submitting()) return;
    this.submitted.set(true);
    if (this.seatsError() || Object.keys(this.contactErrs()).length > 0) return;
    this.error.set('');
    this.ref.submitting.set(true);
    try {
      const saved = await this.data.run(user.id, this.seats(), this.contact.getRawValue());
      this.ref.submitting.set(false);
      this.ref.close(saved);
    } catch (err) {
      this.ref.submitting.set(false);
      this.error.set(err instanceof Error ? err.message : '操作失敗，請再試一次');
    }
  }

  private fillContact(r: Registration | undefined): void {
    const c = r?.contact;
    this.contact.setValue({
      platform: c?.platform ?? ContactPlatform.UNSPECIFIED,
      handle: c?.handle ?? '',
      note: c?.note ?? '',
    });
  }
}
