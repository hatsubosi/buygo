import { ChangeDetectionStrategy, Component, inject, input, output, signal } from '@angular/core';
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
    <form class="find" (submit)="find($event, field.value)">
      <ui-field [label]="label()" [error]="error()">
        <input uiInput #field autocomplete="off" data-testid="user-id" />
      </ui-field>
      <button uiButton="secondary" type="submit" [submitting]="finding()">查詢</button>
    </form>
    <p class="muted">請對方在個人頁複製使用者 ID 給你，貼在這裡。</p>
  `,
  styleUrl: './dialog.css',
})
export class FindUserComponent {
  private readonly ref = inject(UiDialogRef);
  readonly label = input.required<string>();
  readonly lookup = input.required<(id: string) => Promise<UserRef | undefined>>();
  readonly picked = output<PickedUser>();

  protected readonly error = signal('');
  protected readonly finding = signal(false);

  protected async find(event: Event, typed: string): Promise<void> {
    event.preventDefault();
    const id = typed.trim().toLowerCase();
    if (!id) {
      this.error.set('請貼上使用者 ID');
      return;
    }
    this.error.set('');
    this.finding.set(true);
    try {
      const user = await this.lookup()(id);
      if (user) {
        this.ref.dirty.set(true);
        this.picked.emit({ id: user.id, name: user.displayName });
      } else this.error.set(NOT_FOUND);
    } catch (err) {
      this.error.set(
        rpcErrorText(err, { [Code.NotFound]: NOT_FOUND, [Code.InvalidArgument]: NOT_FOUND }),
      );
    } finally {
      this.finding.set(false);
    }
  }
}
