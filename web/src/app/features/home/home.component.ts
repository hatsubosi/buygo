import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  computed,
  inject,
  signal,
} from '@angular/core';
import { NgTemplateOutlet } from '@angular/common';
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
import { UiIcon } from '../../shared/ui/icon/icon';
import { UiSkeleton } from '../../shared/ui/skeleton/skeleton';
import { UiSegmented, type UiSegment } from '../../shared/ui/segmented/segmented';
import { UiLoadError } from '../../shared/ui/state-card/state-card';
import { UiTag } from '../../shared/ui/tag/tag';
import { isOpen as isEventOpen } from '../event/event-page';
import { ProductImageComponent } from '../groupbuy/product-image';
import { AnnouncementCardComponent } from './announcement-card';
import { AnnouncementsDialogComponent } from './announcements-dialog';
import { card, emptyText, eventCard, greeting, hero, homeCase, isOpenNow, todoRows } from './home';
import { loadErrorReason } from '../../shared/utils/rpc-error';

/** How many announcements show expanded; the rest wait behind 「全部公告」. */
export const ANNOUNCEMENTS_SHOWN = 3;

/** How often the countdowns move on. */
export const HOME_TICK_MS = 60_000;

/**
 * / (canvases Home, HomeDesktop, HomeEmpty; ticket 19): the greeting, the
 * signed-in member's todos, the featured group buy (or event) with its
 * countdown, then the other group buys. Without anything open: an
 * explanation and the closed group buys, faded; on a fresh site only the
 * explanation. Countdowns move every minute and turn amber in the last 24
 * hours. Then the events, the same way (5-9). The site's announcements come
 * right after the greeting, before the todos, the first three expanded and the
 * rest in a dialog (6-2); the order is the server's.
 */
@Component({
  selector: 'app-home',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    NgTemplateOutlet,
    RouterLink,
    UiButton,
    UiIcon,
    UiSegmented,
    UiSkeleton,
    UiLoadError,
    UiTag,
    AnnouncementCardComponent,
    ProductImageComponent,
    SiteLinks,
  ],
  templateUrl: './home.component.html',
  styleUrls: ['./home.component.css', './home-list.css'],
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
    return parts.length > 0 ? `現在有 ${parts.join('、')}開放中` : '目前沒有開放中的團購';
  });
  protected readonly hero = computed(() => {
    const f = this.featured();
    return f && this.case() === 'featured' ? hero(f, this.now()) : null;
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
  /**
   * Phone only: which list the 團購 / 活動 switch shows. Desktop stacks both.
   * Not a model(): that is an input, and the router sets unmatched inputs to undefined.
   */
  protected readonly pane = signal<'groupbuy' | 'event'>('groupbuy');
  /** The switch needs two lists to choose between. */
  protected readonly showSwitch = computed(
    () => this.cards().length > 0 && this.eventCards().length > 0,
  );
  protected readonly paneOptions = computed<UiSegment<'groupbuy' | 'event'>[]>(() => [
    { value: 'groupbuy', label: `團購 ${this.cards().length}` },
    { value: 'event', label: `活動 ${this.eventCards().length}` },
  ]);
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
