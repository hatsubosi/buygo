import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  OnInit,
  signal,
} from '@angular/core';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { Code, ConnectError } from '@connectrpc/connect';
import {
  ManagerInviteKind,
  type GetManagerInviteResponse,
} from '../../core/api/gen/buygo/v1/user_pb';
import { AuthService } from '../../core/auth/auth.service';
import { AccountService } from '../../core/user/account.service';
import { UiButton } from '../../shared/ui/button/button';
import { UiIcon } from '../../shared/ui/icon/icon';
import { UiSkeleton } from '../../shared/ui/skeleton/skeleton';
import { UiLoadError } from '../../shared/ui/state-card/state-card';
import { rpcErrorText } from '../../shared/utils/rpc-error';

export const INVITE_EXPIRED_TEXT = '這個邀請連結已經失效，請向主辦人要一個新的';

/**
 * /invite/:token. Looks the invite up first (GetManagerInvite) so the page can
 * say which group buy or event it is for and who sent it; a dead link is shown
 * as such from the start, with no 接受 button. The route's authGuard sends a
 * guest to the login page and back here.
 */
@Component({
  selector: 'app-accept-invite',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, UiButton, UiIcon, UiSkeleton, UiLoadError],
  templateUrl: './accept-invite.component.html',
  styleUrl: './accept-invite.component.css',
})
export class AcceptInviteComponent implements OnInit {
  private readonly account = inject(AccountService);
  private readonly auth = inject(AuthService);
  private readonly router = inject(Router);
  private readonly token = inject(ActivatedRoute).snapshot.paramMap.get('token') ?? '';

  protected readonly deadText = INVITE_EXPIRED_TEXT;
  protected readonly loading = signal(true);
  protected readonly loadFailed = signal<{ reason: string } | null>(null);
  protected readonly invite = signal<GetManagerInviteResponse | null>(null);
  /** The link turned out to be dead, when looked up or when accepting. */
  protected readonly dead = signal(false);
  protected readonly accepting = signal(false);
  protected readonly error = signal('');

  /** 團購 or 活動. */
  private readonly noun = computed(() =>
    this.invite()?.kind === ManagerInviteKind.EVENT ? '活動' : '團購',
  );
  protected readonly invitation = computed(() => {
    const invite = this.invite();
    if (!invite) return '';
    const who = invite.inviter?.displayName || '有人';
    const what = invite.title ? `「${invite.title}」` : `這個${this.noun()}`;
    return `${who} 邀請你成為${what}的管理員。`;
  });
  protected readonly explanation = computed(
    () =>
      `接受後你會成為這個${this.noun()}的管理員，可以管理商品、訂單與付款，也看得到所有成員的收件資料與付款紀錄。`,
  );

  ngOnInit(): void {
    void this.load();
  }

  protected async load(): Promise<void> {
    this.loading.set(true);
    this.loadFailed.set(null);
    try {
      this.invite.set(await this.account.getManagerInvite(this.token));
    } catch (err) {
      if (err instanceof ConnectError && err.code === Code.NotFound) {
        this.dead.set(true);
      } else {
        this.loadFailed.set({ reason: err instanceof ConnectError ? err.rawMessage : '' });
      }
    } finally {
      this.loading.set(false);
    }
  }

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
      if (
        err instanceof ConnectError &&
        (err.code === Code.FailedPrecondition || err.code === Code.NotFound)
      ) {
        this.dead.set(true);
      } else {
        this.error.set(rpcErrorText(err));
      }
    } finally {
      this.accepting.set(false);
    }
  }
}
