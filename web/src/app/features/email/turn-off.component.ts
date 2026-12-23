import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { Code, ConnectError } from '@connectrpc/connect';
import { NotificationClass } from '../../core/api/gen/buygo/v1/user_pb';
import { AccountService } from '../../core/user/account.service';
import { UiButton } from '../../shared/ui/button/button';
import { UiPage, UiPageHeader } from '../../shared/ui/page/page';
import { UiSheet } from '../../shared/ui/sheet/sheet';
import { rpcErrorText } from '../../shared/utils/rpc-error';

export const OFF_DEAD_TEXT = '這個連結不能用，請到個人頁關閉通知信';

const CLASSES: Readonly<Record<string, { value: NotificationClass; label: string }>> = {
  activity: { value: NotificationClass.ACTIVITY, label: '訂單、報名與經營的通知信' },
  deadline: { value: NotificationClass.DEADLINE, label: '團購快截止的提醒信' },
};

/**
 * /notifications/off/:token/:class, from the foot of a letter. No login; one
 * button, so that a mail scanner opening the link switches nothing off.
 */
@Component({
  selector: 'app-turn-off-notifications',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, UiButton, UiPage, UiPageHeader, UiSheet],
  templateUrl: './turn-off.component.html',
  styleUrl: './link-page.css',
})
export class TurnOffNotificationsComponent {
  private readonly account = inject(AccountService);
  private readonly params = inject(ActivatedRoute).snapshot.paramMap;
  private readonly token = this.params.get('token') ?? '';

  protected readonly kind = CLASSES[this.params.get('class') ?? ''] ?? null;
  protected readonly deadText = OFF_DEAD_TEXT;
  protected readonly sending = signal(false);
  protected readonly done = signal(false);
  protected readonly dead = signal(this.kind === null);
  protected readonly error = signal('');

  protected async turnOff(): Promise<void> {
    if (this.sending() || !this.kind) return;
    this.sending.set(true);
    this.error.set('');
    try {
      await this.account.turnOffNotifications(this.token, this.kind.value);
      this.done.set(true);
    } catch (err) {
      if (err instanceof ConnectError && err.code === Code.NotFound) {
        this.dead.set(true);
      } else {
        this.error.set(rpcErrorText(err));
      }
    } finally {
      this.sending.set(false);
    }
  }
}
