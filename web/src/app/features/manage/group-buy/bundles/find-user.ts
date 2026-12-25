import {
  booleanAttribute,
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  inject,
  input,
  output,
  signal,
  viewChild,
} from '@angular/core';
import { Code } from '@connectrpc/connect';

import type { UserRef } from '../../../../core/api/gen/buygo/v1/common_pb';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiDialogRef } from '../../../../shared/ui/dialog/dialog.service';
import { UiField, UiInput } from '../../../../shared/ui/field/field';
import { rpcErrorText } from '../../../../shared/utils/rpc-error';

const NOT_FOUND = '找不到這位使用者，請確認 ID 是否完整';

export interface PickedUser {
  id: string;
  name: string;
}

/** Looks a member up by the user ID they copied from their profile page. */
@Component({
  selector: 'app-find-user',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiButton, UiField, UiInput],
  template: `
    <form class="find" (submit)="find($event, field)">
      <ui-field [label]="label()" [error]="error()">
        <input
          uiInput
          #field
          autocomplete="off"
          data-testid="user-id"
          [disabled]="locked()"
          (input)="edited.emit(field.value.trim())"
        />
      </ui-field>
      <button uiButton="secondary" type="submit" [disabled]="locked()" [submitting]="finding()">
        查詢
      </button>
    </form>
    <p class="muted">請對方在個人頁複製使用者 ID 給你，貼在這裡。</p>
  `,
  styleUrl: './dialog.css',
})
export class FindUserComponent {
  private readonly ref = inject(UiDialogRef);
  readonly label = input.required<string>();
  readonly lookup = input.required<(id: string) => Promise<UserRef | undefined>>();
  /** An empty field is an answer of its own, so 查詢 on it says nothing. */
  readonly emptyAllowed = input(false, { transform: booleanAttribute });
  /** Disables the field and 查詢. */
  readonly locked = input(false);
  readonly picked = output<PickedUser>();
  /** The field changed, so the last lookup no longer speaks for it; its new text. */
  readonly edited = output<string>();

  protected readonly error = signal('');
  protected readonly finding = signal(false);
  private readonly field = viewChild.required<ElementRef<HTMLInputElement>>('field');

  focus(): void {
    this.field().nativeElement.focus();
  }

  /** Empties the field and its error; an answer still on its way is for another text. */
  clear(): void {
    this.field().nativeElement.value = '';
    this.error.set('');
  }

  protected async find(event: Event, field: HTMLInputElement): Promise<void> {
    event.preventDefault();
    const typed = () => field.value.trim().toLowerCase();
    const id = typed();
    if (!id) {
      this.error.set(this.emptyAllowed() ? '' : '請貼上使用者 ID');
      return;
    }
    this.error.set('');
    this.finding.set(true);
    try {
      const user = await this.lookup()(id);
      // An answer or a refusal for an ID the field no longer holds is dropped.
      if (typed() !== id) return;
      if (user) {
        this.ref.dirty.set(true);
        this.picked.emit({ id: user.id, name: user.displayName });
      } else this.error.set(NOT_FOUND);
    } catch (err) {
      if (typed() !== id) return;
      this.error.set(
        rpcErrorText(err, { [Code.NotFound]: NOT_FOUND, [Code.InvalidArgument]: NOT_FOUND }),
      );
    } finally {
      this.finding.set(false);
    }
  }
}
