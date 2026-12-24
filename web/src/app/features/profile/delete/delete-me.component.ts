import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  OnInit,
  signal,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { FormControl, FormGroup, ReactiveFormsModule } from '@angular/forms';
import { RouterLink } from '@angular/router';
import { Code, ConnectError } from '@connectrpc/connect';
import { type DeletionBlocker, DeletionBlockerKind } from '../../../core/api/gen/buygo/v1/user_pb';
import { AuthService } from '../../../core/auth/auth.service';
import { AccountService } from '../../../core/user/account.service';
import { UiButton } from '../../../shared/ui/button/button';
import { UiField, UiInput } from '../../../shared/ui/field/field';
import { UiPage, UiPageHeader } from '../../../shared/ui/page/page';
import { UiSheet } from '../../../shared/ui/sheet/sheet';
import { UiSkeleton } from '../../../shared/ui/skeleton/skeleton';
import { UiLoadError } from '../../../shared/ui/state-card/state-card';
import { loadErrorReason, rpcErrorText } from '../../../shared/utils/rpc-error';
import { ContactLink } from '../../legal/contact-link';

interface BlockerRow {
  title: string;
  reason: string;
  link: string | null;
}

function toRow(b: DeletionBlocker): BlockerRow {
  const row = (reason: string, link: string | null): BlockerRow => ({
    title: b.title,
    reason,
    link,
  });
  switch (b.kind) {
    case DeletionBlockerKind.SYSADMIN:
      return row('你是系統管理員，要先請另一位系統管理員改掉你的角色。', null);
    case DeletionBlockerKind.ORDER_NOT_RECEIVED:
      return row('你的訂單還有商品沒取貨', `/g/${b.groupBuyId}/order`);
    case DeletionBlockerKind.ORDER_NOT_PAID:
      return row('你的訂單還沒付清，或付款還沒確認', `/g/${b.groupBuyId}/order`);
    case DeletionBlockerKind.REGISTRATION_NOT_ENDED:
      return row('你報名的活動還沒結束', `/e/${b.eventId}`);
    case DeletionBlockerKind.GROUP_BUY_NOT_ARCHIVED:
      return row('你開的團購還沒封存', `/manage/g/${b.groupBuyId}`);
    case DeletionBlockerKind.EVENT_NOT_ARCHIVED:
      return row('你開的活動還沒封存', `/manage/e/${b.eventId}`);
    case DeletionBlockerKind.BUNDLE_OWNER:
      return row(
        '你是一套套組的主人。請先取消那一套，或請主辦人換主人。',
        `/g/${b.groupBuyId}/order`,
      );
    default:
      return row('還有事情沒有處理完', null);
  }
}

/**
 * /me/delete: what deleting oneself does, what still stands in the way
 * (AU-16, AU-17), and the confirmation by typing one's own name. There is no
 * way back afterwards, so nothing here is a one-click action.
 */
@Component({
  selector: 'app-delete-me',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    ReactiveFormsModule,
    RouterLink,
    ContactLink,
    UiButton,
    UiField,
    UiInput,
    UiPage,
    UiPageHeader,
    UiSheet,
    UiSkeleton,
    UiLoadError,
  ],
  templateUrl: './delete-me.component.html',
  styleUrl: './delete-me.component.css',
})
export class DeleteMeComponent implements OnInit {
  private readonly auth = inject(AuthService);
  private readonly account = inject(AccountService);

  protected readonly me = this.auth.user;
  /** Null until they have been read. */
  protected readonly blockers = signal<BlockerRow[] | null>(null);
  protected readonly loadFailed = signal<{ reason: string } | null>(null);

  protected readonly form = new FormGroup({ name: new FormControl('', { nonNullable: true }) });
  private readonly typed = toSignal(this.form.controls.name.valueChanges, { initialValue: '' });
  protected readonly matches = computed(() => {
    const name = this.me()?.displayName;
    return !!name && this.typed().trim() === name;
  });
  protected readonly deleting = signal(false);
  protected readonly error = signal('');

  ngOnInit(): void {
    void this.load();
  }

  protected async load(): Promise<void> {
    this.loadFailed.set(null);
    try {
      this.blockers.set((await this.account.getMyDeletionBlockers()).map(toRow));
    } catch (err) {
      this.blockers.set(null);
      this.loadFailed.set({ reason: loadErrorReason(err) });
    }
  }

  protected async submit(): Promise<void> {
    if (!this.matches() || this.deleting()) return;
    this.error.set('');
    this.deleting.set(true);
    try {
      await this.account.deleteMe(this.form.controls.name.value.trim());
    } catch (err) {
      this.deleting.set(false);
      this.error.set(
        rpcErrorText(err, {
          [Code.Aborted]: '你的資料剛好有變動，請再試一次',
          [Code.FailedPrecondition]: '剛剛還有事情沒處理完，請再試一次',
          [Code.InvalidArgument]: '名稱和目前的不同，請重新整理頁面再試一次',
        }),
      );
      // Something came up since the list was read: show it instead of the form.
      if (err instanceof ConnectError && err.code === Code.FailedPrecondition) await this.load();
      return;
    }
    await this.auth.leaveDeleted();
  }
}
