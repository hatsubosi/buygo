import { CdkMenu, CdkMenuItem, CdkMenuTrigger } from '@angular/cdk/menu';
import type { ConnectedPosition } from '@angular/cdk/overlay';
import { DOCUMENT, NgTemplateOutlet } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  effect,
  inject,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import {
  ActivatedRouteSnapshot,
  NavigationEnd,
  Router,
  RouterLink,
  RouterOutlet,
} from '@angular/router';
import { filter, map, startWith } from 'rxjs';
import { AuthService } from '../../auth/auth.service';
import { UiButton } from '../../../shared/ui/button/button';
import { UiIcon } from '../../../shared/ui/icon/icon';
import { UiLogo } from '../../../shared/ui/logo/logo';
import { UiSkeleton } from '../../../shared/ui/skeleton/skeleton';
import { avatarInitial, type NavItem, navItems } from './nav-items';

/** Route data key: set `{ bottomNav: false }` on sub-pages that have a back link instead. */
export const BOTTOM_NAV_DATA_KEY = 'bottomNav';

const MENU_POSITION: ConnectedPosition[] = [
  { originX: 'end', originY: 'bottom', overlayX: 'end', overlayY: 'top', offsetY: 8 },
];

/**
 * The page frame (frontend.md「導覽列」): top nav
 * on desktop, fixed bottom nav on phones. While the session check is still
 * running the nav keeps its place but shows no items and the content area
 * shows the loading state (no guest flash).
 */
@Component({
  selector: 'app-shell',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    RouterOutlet,
    RouterLink,
    CdkMenuTrigger,
    CdkMenu,
    CdkMenuItem,
    NgTemplateOutlet,
    UiButton,
    UiIcon,
    UiLogo,
    UiSkeleton,
  ],
  templateUrl: './shell.html',
  styleUrl: './shell.css',
})
export class Shell {
  protected readonly auth = inject(AuthService);
  private readonly router = inject(Router);

  protected readonly menuPosition = MENU_POSITION;
  protected readonly loading = this.auth.isLoading;
  protected readonly user = this.auth.user;
  protected readonly desktopItems = computed(() => navItems(this.user(), 'desktop'));
  protected readonly mobileItems = computed(() => navItems(this.user(), 'mobile'));
  protected readonly initial = computed(() => avatarInitial(this.user()?.displayName ?? ''));

  private readonly url = toSignal(
    this.router.events.pipe(
      filter((e) => e instanceof NavigationEnd),
      map(() => this.router.url),
      startWith(this.router.url),
    ),
    { requireSync: true },
  );

  protected readonly showBottomNav = computed(() => {
    this.url();
    let route: ActivatedRouteSnapshot | null = this.router.routerState.snapshot.root;
    while (route) {
      if (route.data[BOTTOM_NAV_DATA_KEY] === false) return false;
      route = route.firstChild;
    }
    return true;
  });

  constructor() {
    // The toast host (outside the shell) sits above the bottom nav while it shows.
    const body = inject(DOCUMENT).body;
    effect(() => body.classList.toggle('has-bottom-nav', this.showBottomNav()));
    inject(DestroyRef).onDestroy(() => body.classList.remove('has-bottom-nav'));
  }

  /**
   * Whether the item is the current one: its own link (exact for 首頁, else the link or
   * anything under it, as routerLinkActive does), or a path it owns besides (the check-in
   * and pickup pages are part of 我經營的).
   */
  protected isCurrent(item: NavItem): boolean {
    const path = this.url().split(/[?#]/)[0];
    const own = this.router.isActive(item.link, {
      paths: item.exact ? 'exact' : 'subset',
      queryParams: 'ignored',
      fragment: 'ignored',
      matrixParams: 'ignored',
    });
    const also = item.alsoUnder ?? [];
    return own || also.some((base) => path === base || path.startsWith(base + '/'));
  }

  protected loginQuery(): { redirect: string } {
    return { redirect: this.url() };
  }

  protected logout(): void {
    void this.auth.logout();
  }
}
