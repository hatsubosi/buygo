import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  inject,
  signal,
} from '@angular/core';
import { RouterLink } from '@angular/router';

import type { Event, Registration } from '../../core/api/gen/buygo/v1/event_pb';
import type { GroupBuy, Order } from '../../core/api/gen/buygo/v1/groupbuy_pb';
import {
  UserRole,
  type Announcement,
  type GetHomeFeaturedResponse,
  type Todo,
} from '../../core/api/gen/buygo/v1/user_pb';
import { AuthService } from '../../core/auth/auth.service';
import { SiteLinks } from '../../core/layout/site-links';
import { EventService } from '../../core/event/event.service';
import { GroupBuyService } from '../../core/groupbuy/groupbuy.service';
import { HomeService } from '../../core/home/home.service';
import { UiButton } from '../../shared/ui/button/button';
import { UiDialog } from '../../shared/ui/dialog/dialog.service';
import { UiColumns } from '../../shared/ui/columns/columns';
import { UiFact, UiFacts } from '../../shared/ui/facts/facts';
import { UiIcon } from '../../shared/ui/icon/icon';
import { UiPage, UiPageHeader } from '../../shared/ui/page/page';
import { UiRow } from '../../shared/ui/row/row';
import { UiSkeleton } from '../../shared/ui/skeleton/skeleton';
import { UiLoadError } from '../../shared/ui/state-card/state-card';
import { UiTag } from '../../shared/ui/tag/tag';
import { isOpen as isEventOpen } from '../event/event-page';
import { ProductImageComponent } from '../groupbuy/product-image';
import { coverColour } from '../../shared/utils/cover-colour';
import { AnnouncementCardComponent } from './announcement-card';
import { AnnouncementLineComponent } from './announcement-line';
import { AnnouncementsDialogComponent } from './announcements-dialog';
import { card, emptyText, eventCard, greeting, hero, homeCase, isOpenNow, todoRows } from './home';
import { loadErrorReason } from '../../shared/utils/rpc-error';

/** How many announcements show expanded; the rest wait behind 「全部公告」. */
export const ANNOUNCEMENTS_SHOWN = 3;

/** How often the countdowns move on. */
export const HOME_TICK_MS = 60_000;

/**
 * /: the greeting and how much is open; what the signed-in member has to do,
 * across the page; then the featured group buy (or event) with its countdown
 * and the other group buys and events as rows. Without anything open: an
 * explanation and the closed ones; on a fresh site only the explanation.
 * Countdowns move every minute and turn amber in the last 24 hours.
 *
 * The site's announcements are the server's, in its order: on a phone one
 * line with the first of them, which opens them all in a bottom sheet; from
 * 768px the first three in a sheet of their own (the right column from
 * 900px), the rest behind 全部公告.
 */
@Component({
  selector: 'app-home',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    RouterLink,
    UiButton,
    UiColumns,
    UiFact,
    UiFacts,
    UiIcon,
    UiPage,
    UiPageHeader,
    UiRow,
    UiSkeleton,
    UiLoadError,
    UiTag,
    AnnouncementCardComponent,
    AnnouncementLineComponent,
    ProductImageComponent,
    SiteLinks,
  ],
  templateUrl: './home.component.html',
  styleUrl: './home.component.css',
})
export class HomeComponent {
  private readonly home = inject(HomeService);
  private readonly groupBuyService = inject(GroupBuyService);
  private readonly eventService = inject(EventService);
  private readonly auth = inject(AuthService);
  private readonly dialog = inject(UiDialog);

  protected readonly now = signal(new Date());
  protected readonly loading = signal(true);
  protected readonly failed = signal<{ reason: string } | null>(null);
  private readonly featured = signal<GetHomeFeaturedResponse | undefined>(undefined);
  private readonly list = signal<GroupBuy[]>([]);
  private readonly todos = signal<Todo[]>([]);
  private readonly orders = signal<Order[]>([]);
  private readonly events = signal<Event[]>([]);
  private readonly registrations = signal<Registration[]>([]);
  private readonly announcements = signal<Announcement[]>([]);
  private readonly announcementTotal = signal(0);

  protected readonly shownAnnouncements = computed(() =>
    this.announcements().slice(0, ANNOUNCEMENTS_SHOWN),
  );
  /** How many there are in all: the 共 N 則 of the phone's one line. */
  protected readonly announcementCount = computed(() =>
    Math.max(this.announcementTotal(), this.announcements().length),
  );
  /** The phone shows one: the first the server sent. */
  protected readonly firstAnnouncement = computed(() => this.announcements()[0] ?? null);
  /** N of 「全部公告（N）」; 0 hides the button (three or fewer need none). */
  protected readonly moreAnnouncements = computed(() => {
    const n = Math.max(this.announcementTotal(), this.announcements().length);
    return n > ANNOUNCEMENTS_SHOWN ? n : 0;
  });

  protected readonly signedIn = computed(() => !!this.auth.user());
  protected readonly greeting = computed(() =>
    greeting(this.auth.user()?.displayName ?? '', this.now()),
  );
  protected readonly case = computed(() =>
    homeCase(this.featured(), [...this.list(), ...this.events()]),
  );
  protected readonly openCount = computed(
    () => this.list().filter((gb) => isOpenNow(gb, this.now())).length,
  );
  protected readonly openEvents = computed(
    () => this.events().filter((ev) => isEventOpen(ev, this.now())).length,
  );
  protected readonly headline = computed(() => {
    const parts = [
      this.openCount() > 0 ? `${this.openCount()} 個團購` : '',
      this.openEvents() > 0 ? `${this.openEvents()} 個活動` : '',
    ].filter(Boolean);
    return parts.length > 0 ? `現在開放 ${parts.join('、')}` : '目前沒有開放中的團購';
  });
  /** Without a picture the featured card is a sheet of the item's own colour. */
  protected readonly coverColour = coverColour;
  protected readonly hero = computed(() => {
    const f = this.featured();
    if (!f || this.case() !== 'featured') return null;
    // The featured answer has no settings: the open ones head the list.
    return hero(
      f,
      this.now(),
      this.list().find((gb) => gb.id === f.groupBuyId),
    );
  });
  protected readonly cards = computed(() => {
    const featuredId = this.featured()?.groupBuyId ?? '';
    const byGroupBuy = new Map(this.orders().map((o) => [o.groupBuyId, o]));
    return this.list()
      .filter((gb) => gb.id !== featuredId)
      .map((gb) => card(gb, byGroupBuy.get(gb.id), this.now()));
  });
  protected readonly eventCards = computed(() => {
    const featuredId = this.featured()?.eventId ?? '';
    const byEvent = new Map(this.registrations().map((r) => [r.eventId, r]));
    return this.events()
      .filter((ev) => ev.id !== featuredId)
      .map((ev) => eventCard(ev, byEvent.get(ev.id), this.now()));
  });
  protected readonly todoRows = computed(() =>
    todoRows(this.todos(), this.orders(), this.registrations()),
  );
  protected readonly emptyText = computed(() => emptyText(this.todos()));
  protected readonly hasOrders = computed(() => this.orders().length > 0);
  protected readonly canCreate = computed(() => {
    const role = this.auth.user()?.role;
    return role === UserRole.ORGANIZER || role === UserRole.SYSADMIN;
  });

  constructor() {
    const timer = setInterval(() => this.now.set(new Date()), HOME_TICK_MS);
    inject(DestroyRef).onDestroy(() => clearInterval(timer));
    void this.load();
  }

  protected openAnnouncements(): void {
    this.dialog.open(AnnouncementsDialogComponent, {
      size: 'form',
      sheetOnPhone: true,
      data: { announcements: this.announcements() },
    });
  }

  protected async load(): Promise<void> {
    this.failed.set(null);
    await this.auth.whenReady();
    try {
      const signedIn = this.auth.isAuthenticated();
      const [featured, list, announcements, todos, orders, events, registrations] =
        await Promise.all([
          this.home.featured(),
          this.home.groupBuys(),
          this.home.announcements().catch(() => ({ rows: [] as Announcement[], total: 0 })),
          signedIn ? this.home.todos().catch(() => []) : [],
          signedIn
            ? this.groupBuyService.getMyOrders().then(
                (r) => r.orders,
                () => [],
              )
            : [],
          this.eventService.listEvents().then(
            (p) => p.rows,
            () => [],
          ),
          signedIn
            ? this.eventService.getMyRegistrations().then(
                (p) => p.rows,
                () => [],
              )
            : [],
        ]);
      this.events.set(events);
      this.registrations.set(registrations);
      this.featured.set(featured);
      this.list.set(list);
      this.announcements.set(announcements.rows);
      this.announcementTotal.set(announcements.total);
      this.todos.set(todos);
      this.orders.set(orders);
      this.now.set(new Date());
    } catch (err) {
      this.failed.set({ reason: loadErrorReason(err) });
    } finally {
      this.loading.set(false);
    }
  }
}
