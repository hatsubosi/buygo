import { DIALOG_DATA } from '@angular/cdk/dialog';
import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import type { UserRole } from '../../../core/api/gen/buygo/v1/user_pb';
import { UiButton } from '../../../shared/ui/button/button';
import { UiDialogFrame } from '../../../shared/ui/dialog/dialog-frame';
import { UiDialogRef } from '../../../shared/ui/dialog/dialog.service';
import { UiField, UiInput } from '../../../shared/ui/field/field';
import { UiTag } from '../../../shared/ui/tag/tag';

export interface UserSheetData {
  name: string;
  email: string;
  facts: readonly { label: string; value: string }[];
  role: UserRole;
  roles: readonly { value: UserRole; label: string }[];
  suspended: boolean;
  /** Nobody changes their own role or suspension. */
  self: boolean;
}

export type UserSheetResult = 'suspend' | { role: UserRole };

/**
 * One user on a phone (/admin/users): what the table's hidden columns say, and
 * the two changes. It only says what was picked; the page asks to confirm.
 */
@Component({
  selector: 'app-user-sheet',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiButton, UiDialogFrame, UiField, UiInput, UiTag],
  template: `
    <ui-dialog-frame [title]="data.name">
      <dl class="facts">
        @if (data.email) {
          <div>
            <dt>Email</dt>
            <dd>{{ data.email }}</dd>
          </div>
        }
        @for (f of data.facts; track f.label) {
          <div>
            <dt>{{ f.label }}</dt>
            <dd>{{ f.value }}</dd>
          </div>
        }
        <div>
          <dt>狀態</dt>
          <dd>
            <ui-tag [tone]="data.suspended ? 'danger' : 'selected'">{{
              data.suspended ? '已停權' : '正常'
            }}</ui-tag>
          </dd>
        </div>
      </dl>
      <ui-field label="角色" [hint]="data.self ? '不能變更自己的角色或停權狀態' : ''">
        <select
          uiInput
          [disabled]="data.self"
          (change)="role.set(+$any($event.target).value)"
          data-testid="sheet-role"
        >
          @for (o of data.roles; track o.value) {
            <option [value]="o.value" [selected]="o.value === data.role">{{ o.label }}</option>
          }
        </select>
      </ui-field>
      <ng-container uiDialogFooter>
        <button
          [uiButton]="data.suspended ? 'secondary' : 'danger'"
          type="button"
          [disabled]="data.self"
          (click)="ref.close('suspend')"
        >
          {{ data.suspended ? '解除停權' : '停權' }}
        </button>
        <button
          uiButton="primary"
          type="button"
          [disabled]="data.self || role() === data.role"
          (click)="ref.close({ role: role() })"
        >
          變更角色
        </button>
      </ng-container>
    </ui-dialog-frame>
  `,
  styles: `
    .facts {
      display: flex;
      flex-direction: column;
      gap: 8px;
      margin: 0;
    }
    .facts div {
      display: grid;
      grid-template-columns: 5em minmax(0, 1fr);
      gap: 10px;
    }
    .facts dt {
      color: var(--text-muted);
    }
    .facts dd {
      margin: 0;
      overflow-wrap: anywhere;
    }
  `,
})
export class UserSheetComponent {
  protected readonly data = inject<UserSheetData>(DIALOG_DATA);
  protected readonly ref = inject<UiDialogRef<UserSheetResult>>(UiDialogRef);
  protected readonly role = signal<UserRole>(this.data.role);
}
