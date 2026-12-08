import { DIALOG_DATA } from '@angular/cdk/dialog';
import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { FormControl, ReactiveFormsModule } from '@angular/forms';
import type { UserRef } from '../../../../core/api/gen/buygo/v1/common_pb';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiDialogCancel, UiDialogFrame } from '../../../../shared/ui/dialog/dialog-frame';
import { UiDialogRef } from '../../../../shared/ui/dialog/dialog.service';
import { UiField, UiInput } from '../../../../shared/ui/field/field';

export interface TransferDialogData {
  /** Resolves to the user, or rejects with an Error whose message says why not. */
  lookup: (userId: string) => Promise<UserRef>;
  run: (userId: string) => Promise<unknown>;
}

/**
 * Transfer: paste the other user's ID, see their name (LookupUser), then
 * send. Changing the ID drops the name, so the send always matches it.
 */
@Component({
  selector: 'app-transfer-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ReactiveFormsModule, UiButton, UiDialogCancel, UiDialogFrame, UiField, UiInput],
  template: `
    <ui-dialog-frame title="轉移給別人" [error]="error()">
      <p>對方會成為創建者，你變成管理員。之後只有新的創建者能再轉移。</p>
      <ui-field
        label="對方的使用者 ID"
        hint="對方在「個人」頁看得到自己的使用者 ID。"
        [error]="lookupError()"
      >
        <input uiInput [formControl]="userId" autocomplete="off" (input)="found.set(null)" />
      </ui-field>
      @if (found(); as user) {
        <p class="found">
          要轉移給 <strong>{{ user.displayName }}</strong>
        </p>
      }
      <ng-container uiDialogFooter>
        <button uiButton="secondary" type="button" uiDialogCancel>取消</button>
        @if (found(); as user) {
          <button
            uiButton="danger"
            type="button"
            [submitting]="ref.submitting()"
            (click)="transfer(user)"
          >
            轉移給 {{ user.displayName }}
          </button>
        } @else {
          <button uiButton="primary" type="button" [submitting]="looking()" (click)="lookup()">
            查詢名字
          </button>
        }
      </ng-container>
    </ui-dialog-frame>
  `,
  styles: `
    .found {
      margin: 0;
      color: var(--text);
    }
  `,
})
export class TransferDialogComponent {
  protected readonly ref = inject<UiDialogRef<boolean>>(UiDialogRef);
  private readonly data = inject<TransferDialogData>(DIALOG_DATA);
  protected readonly userId = new FormControl('', { nonNullable: true });
  protected readonly found = signal<UserRef | null>(null);
  protected readonly looking = signal(false);
  protected readonly lookupError = signal('');
  protected readonly error = signal('');

  protected async lookup(): Promise<void> {
    const id = this.userId.value.trim();
    this.error.set('');
    this.lookupError.set('');
    if (!id) {
      this.lookupError.set('請貼上對方的使用者 ID');
      return;
    }
    this.looking.set(true);
    try {
      this.found.set(await this.data.lookup(id));
    } catch (err) {
      this.lookupError.set(err instanceof Error ? err.message : '查詢失敗，請再試一次');
    } finally {
      this.looking.set(false);
    }
  }

  protected async transfer(user: UserRef): Promise<void> {
    this.error.set('');
    this.ref.submitting.set(true);
    try {
      await this.data.run(user.id);
      this.ref.submitting.set(false);
      this.ref.close(true);
    } catch (err) {
      this.ref.submitting.set(false);
      this.error.set(err instanceof Error ? err.message : '操作失敗，請再試一次');
    }
  }
}
