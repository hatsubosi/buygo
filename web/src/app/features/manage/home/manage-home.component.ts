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
import { UserRole } from '../../../core/api/gen/buygo/v1/user_pb';
import { AuthService } from '../../../core/auth/auth.service';
import { EventService } from '../../../core/event/event.service';
import { GroupBuyService } from '../../../core/groupbuy/groupbuy.service';
import { UiButton } from '../../../shared/ui/button/button';
import { UiChoice } from '../../../shared/ui/choice/choice';
import { UiMore } from '../../../shared/ui/more/more';
import { UiPage, UiPageHeader } from '../../../shared/ui/page/page';
import { UiRow } from '../../../shared/ui/row/row';
import { UiSkeleton } from '../../../shared/ui/skeleton/skeleton';
import { UiEmpty, UiLoadError } from '../../../shared/ui/state-card/state-card';
import { UiTag } from '../../../shared/ui/tag/tag';
import { loadErrorReason, rpcErrorText } from '../../../shared/utils/rpc-error';
import { toEventRow } from './event-row';
import { toGroupBuyRow } from './group-buy-row';

/**
 * /manage: the group buys I manage, with what is waiting
 * on each. Only the fields ManagerGroupBuy has; there is no 到貨進度 column
 * (the contract has no per-status counts). Then the events
 * (ManagerEvent); there is no 名額 column either.
 */
@Component({
  selector: 'app-manage-home',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    RouterLink,
    UiButton,
    UiChoice,
    UiEmpty,
    UiLoadError,
    UiMore,
    UiPage,
    UiPageHeader,
    UiRow,
    UiSkeleton,
    UiTag,
  ],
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

  protected readonly eventsLoading = signal(true);
  protected readonly eventsFailed = signal<{ reason: string } | null>(null);
  protected readonly loadingMoreEvents = signal(false);
  protected readonly moreEventsError = signal('');
  protected readonly eventRows = computed(() => {
    const now = new Date();
    return this.events.managerEvents().map((item) => toEventRow(item, now));
  });
  protected readonly hasMoreEvents = computed(
    () => this.events.managerEvents().length < this.events.managerTotal(),
  );

  constructor() {
    // Do not leave this user's list for the next one who signs in.
    inject(DestroyRef).onDestroy(() => {
      this.groupBuys.clearManagerGroupBuys();
      this.events.clearManagerEvents();
    });
  }

  ngOnInit(): void {
    void this.load();
    void this.loadEvents();
  }

  protected async loadEvents(): Promise<void> {
    this.eventsFailed.set(null);
    this.moreEventsError.set('');
    try {
      await this.events.loadManagerEvents(this.includeArchived());
    } catch (err) {
      this.eventsFailed.set({ reason: loadErrorReason(err) });
    } finally {
      this.eventsLoading.set(false);
    }
  }

  protected async loadMoreEvents(): Promise<void> {
    this.moreEventsError.set('');
    this.loadingMoreEvents.set(true);
    try {
      await this.events.loadMoreManagerEvents(this.includeArchived());
    } catch (err) {
      this.moreEventsError.set(rpcErrorText(err));
    } finally {
      this.loadingMoreEvents.set(false);
    }
  }

  protected async load(): Promise<void> {
    this.loadFailed.set(null);
    this.moreError.set('');
    try {
      await this.groupBuys.loadManagerGroupBuys(this.includeArchived());
    } catch (err) {
      this.loadFailed.set({ reason: loadErrorReason(err) });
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
    void this.loadEvents();
  }
}
