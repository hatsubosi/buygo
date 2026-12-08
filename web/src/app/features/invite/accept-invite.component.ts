import { ChangeDetectionStrategy, Component, inject, signal } from '@angular/core';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { Code, ConnectError } from '@connectrpc/connect';
import { AuthService } from '../../core/auth/auth.service';
import { AccountService } from '../../core/user/account.service';
import { UiButton } from '../../shared/ui/button/button';
import { rpcErrorText } from '../../shared/utils/rpc-error';

export const INVITE_EXPIRED_TEXT = '這個邀請連結已經失效，請向主辦人要一個新的';

/**
 * /invite/:token. Before the user presses 接受 no RPC can say what the invite
 * is for, so the page names neither the group buy nor the event. The route's
 * authGuard sends a guest to the login page and back here.
 */
@Component({
  selector: 'app-accept-invite',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, UiButton],
  templateUrl: './accept-invite.component.html',
  styleUrl: './accept-invite.component.css',
})
export class AcceptInviteComponent {
  private readonly account = inject(AccountService);
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly token = inject(ActivatedRoute).snapshot.paramMap.get('token') ?? '';

  protected readonly accepting = signal(false);
  protected readonly error = signal('');

  protected async accept(): Promise<void> {
    if (this.accepting()) return;
    this.accepting.set(true);
    this.error.set('');
    try {
      const res = await this.account.acceptManagerInvite(this.token);
      // The new role decides whether /manage lets the user in.
      await this.auth.refresh();
      // /manage/e/:id/settings exists from stage 5; until then an event invite lands on the fallback route.
      const target = res.groupBuyId
        ? `/manage/g/${res.groupBuyId}/settings`
        : `/manage/e/${res.eventId}/settings`;
      await this.router.navigateByUrl(target);
    } catch (err) {
      this.error.set(
        err instanceof ConnectError &&
          (err.code === Code.FailedPrecondition || err.code === Code.NotFound)
          ? INVITE_EXPIRED_TEXT
          : rpcErrorText(err),
      );
    } finally {
      this.accepting.set(false);
    }
  }
}
