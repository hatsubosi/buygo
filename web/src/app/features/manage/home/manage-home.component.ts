import {
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  inject,
  OnInit,
  signal,
} from '@angular/core';
import { RouterLink } from '@angular/router';
import { ConnectError } from '@connectrpc/connect';
import { timestampDate } from '@bufbuild/protobuf/wkt';
import { EventStatus } from '../../../core/api/gen/buygo/v1/event_pb';
import { UserRole } from '../../../core/api/gen/buygo/v1/user_pb';
import { AuthService } from '../../../core/auth/auth.service';
import { EventService } from '../../../core/event/event.service';
import { GroupBuyService } from '../../../core/groupbuy/groupbuy.service';
import { UiButton } from '../../../shared/ui/button/button';
import { UiChoice } from '../../../shared/ui/choice/choice';
import { UiSkeleton } from '../../../shared/ui/skeleton/skeleton';
import { UiEmpty, UiLoadError } from '../../../shared/ui/state-card/state-card';
import { STATUS_TONES, UiTag } from '../../../shared/ui/tag/tag';
import { rpcErrorText } from '../../../shared/utils/rpc-error';
import { formatTaipeiDeadline } from '../../../shared/utils/taipei-time';
import { toGroupBuyRow } from './group-buy-row';

const EVENT_STATUS: Partial<Record<EventStatus, keyof typeof STATUS_TONES.groupBuy>> = {
  [EventStatus.DRAFT]: '草稿',
  [EventStatus.ACTIVE]: '開放中',
  [EventStatus.ENDED]: '已截止',
  [EventStatus.ARCHIVED]: '已封存',
};

/**
 * /manage (board `ManagerHome`): the group buys I manage, with what is waiting
 * on each. Only the fields ManagerGroupBuy has; the board's 到貨進度 column is
 * not built (the contract has no per-status counts). The 活動 section is the
 * old events list until stage 5 rebuilds it.
 */
@Component({
  selector: 'app-manage-home',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, UiButton, UiChoice, UiSkeleton, UiEmpty, UiLoadError, UiTag],
  templateUrl: './manage-home.component.html',
  styleUrl: './manage-home.component.css',
})
export class ManageHomeComponent implements OnInit {
  private readonly auth = inject(AuthService);
  private readonly groupBuys = inject(GroupBuyService);
  private readonly events = inject(EventService);

  /** GB-01: organizers and sysadmins open new group buys. */
  protected readonly canCreate = computed(() => {
    const role = this.auth.user()?.role;
    return role === UserRole.ORGANIZER || role === UserRole.SYSADMIN;
  });

  protected readonly includeArchived = signal(false);
  protected readonly loading = signal(true);
  protected readonly loadingMore = signal(false);
  protected readonly loadFailed = signal<{ reason: string } | null>(null);
  protected readonly moreError = signal('');

  protected readonly rows = computed(() => {
    const now = new Date();
    return this.groupBuys.managerGroupBuys().map((item) => toGroupBuyRow(item, now));
  });
  protected readonly hasMore = computed(
    () => this.groupBuys.managerGroupBuys().length < this.groupBuys.managerTotal(),
  );

  // The old events list (legacy EventService) until stage 5.
  protected readonly eventsLoading = this.events.isLoading;
  protected readonly eventsError = this.events.error;
  protected readonly eventRows = computed(() => {
    const now = new Date();
    return this.events.managerEvents().map((e) => {
      const label = EVENT_STATUS[e.status] ?? '草稿';
      return {
        id: e.id,
        title: e.title,
        statusLabel: label,
        statusTone: STATUS_TONES.groupBuy[label],
        start: e.startTime ? formatTaipeiDeadline(timestampDate(e.startTime), now) : '',
      };
    });
  });

  constructor() {
    // Do not leave this user's list for the next one who signs in.
    inject(DestroyRef).onDestroy(() => this.groupBuys.clearManagerGroupBuys());
  }

  ngOnInit(): void {
    void this.load();
    void this.events.loadManagerEvents();
  }

  protected async load(): Promise<void> {
    this.loadFailed.set(null);
    this.moreError.set('');
    try {
      await this.groupBuys.loadManagerGroupBuys(this.includeArchived());
    } catch (err) {
      this.loadFailed.set({ reason: err instanceof ConnectError ? err.rawMessage : '' });
    } finally {
      this.loading.set(false);
    }
  }

  protected async loadMore(): Promise<void> {
    this.moreError.set('');
    this.loadingMore.set(true);
    try {
      await this.groupBuys.loadMoreManagerGroupBuys(this.includeArchived());
    } catch (err) {
      this.moreError.set(rpcErrorText(err));
    } finally {
      this.loadingMore.set(false);
    }
  }

  protected toggleArchived(checked: boolean): void {
    this.includeArchived.set(checked);
    void this.load();
  }

  protected reloadEvents(): void {
    void this.events.loadManagerEvents();
  }
}
