import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  type OnInit,
  signal,
} from '@angular/core';
import { ActivatedRoute, Router } from '@angular/router';
import { Code, ConnectError } from '@connectrpc/connect';

import { AuthService } from '../../core/auth/auth.service';
import { GroupBuyService } from '../../core/groupbuy/groupbuy.service';
import { UiPage, UiPageHeader } from '../../shared/ui/page/page';
import { UiSkeleton } from '../../shared/ui/skeleton/skeleton';
import { UiLoadError, UiNotFound } from '../../shared/ui/state-card/state-card';
import { loadErrorReason } from '../../shared/utils/rpc-error';

export const PICKUP_NOT_FOUND_TEXT = '找不到這筆訂單，或你不是這個團購的主辦人或管理員';

/**
 * /pickup/:code: what a manager opens by scanning a member's 取貨 QR. It finds
 * the order and takes its place with that order's deliver page. The route's
 * authGuard sends a guest to log in and back.
 */
@Component({
  selector: 'app-pickup-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiLoadError, UiNotFound, UiPage, UiPageHeader, UiSkeleton],
  template: `
    <ui-page>
      <ui-page-header
        [backLabel]="manages() ? '我經營的' : '首頁'"
        [backLink]="manages() ? '/manage' : '/'"
        heading=""
      />
      @if (notFound()) {
        <ui-not-found [message]="notFoundText" />
      } @else if (loadFailed(); as failed) {
        <ui-load-error [reason]="failed.reason" (retry)="load()" />
      } @else {
        <ui-skeleton shape="sheet" [rows]="4" />
      }
    </ui-page>
  `,
})
export class PickupPageComponent implements OnInit {
  private readonly groupBuys = inject(GroupBuyService);
  private readonly router = inject(Router);
  private readonly auth = inject(AuthService);
  /** 我經營的 opens only for someone who manages something. */
  protected readonly manages = computed(() => !!this.auth.user()?.managesAnything);
  private readonly code = inject(ActivatedRoute).snapshot.paramMap.get('code') ?? '';

  protected readonly notFoundText = PICKUP_NOT_FOUND_TEXT;
  protected readonly notFound = signal(false);
  protected readonly loadFailed = signal<{ reason: string } | null>(null);

  ngOnInit(): void {
    void this.load();
  }

  protected async load(): Promise<void> {
    this.loadFailed.set(null);
    try {
      const { groupBuyId, orderId } = await this.groupBuys.orderByPickupCode(this.code);
      // In place of this page, so that going back does not come here again.
      await this.router.navigate(['/manage/g', groupBuyId, 'orders', orderId, 'deliver'], {
        replaceUrl: true,
      });
    } catch (err) {
      if (err instanceof ConnectError && err.code === Code.NotFound) this.notFound.set(true);
      else this.loadFailed.set({ reason: loadErrorReason(err) });
    }
  }
}
