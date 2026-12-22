import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { Code, ConnectError } from '@connectrpc/connect';
import { AccountService } from '../../core/user/account.service';
import { UiButton } from '../../shared/ui/button/button';
import { UiPage, UiPageHeader } from '../../shared/ui/page/page';
import { UiSheet } from '../../shared/ui/sheet/sheet';
import { rpcErrorText } from '../../shared/utils/rpc-error';

export const CONFIRM_DEAD_TEXT = '這個連結已經失效，或不是你這位使用者要求的';

/**
 * /email/confirm/:token. Nothing happens until the button is pressed: a mail
 * scanner that opens the link confirms nothing. The route's authGuard sends a
 * guest to the login page and back here; only the person who asked can use it.
 */
@Component({
  selector: 'app-confirm-email',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, UiButton, UiPage, UiPageHeader, UiSheet],
  templateUrl: './confirm-email.component.html',
  styleUrl: './link-page.css',
})
export class ConfirmEmailComponent {
  private readonly account = inject(AccountService);
  private readonly token = inject(ActivatedRoute).snapshot.paramMap.get('token') ?? '';

  protected readonly deadText = CONFIRM_DEAD_TEXT;
  protected readonly sending = signal(false);
  protected readonly done = signal(false);
  protected readonly dead = signal(false);
  protected readonly error = signal('');

  protected async confirm(): Promise<void> {
    if (this.sending()) return;
    this.sending.set(true);
    this.error.set('');
    try {
      await this.account.confirmEmail(this.token);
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
