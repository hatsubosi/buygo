import {
  afterNextRender,
  DestroyRef,
  DOCUMENT,
  inject,
  Injectable,
  Injector,
  NgZone,
} from '@angular/core';
import { NavigationEnd, NavigationStart, Router } from '@angular/router';

/** How often a page that is still loading is looked at, and for how long. */
const LOOK_EVERY = 50;
const GIVE_UP_AFTER = 10_000;
const USER_MOVES = ['wheel', 'touchstart', 'pointerdown', 'keydown'] as const;

/**
 * What happens when a page opens (frontend.md「換頁」): the next page starts
 * at the top, going back returns to where the page was left, and the keyboard
 * focus moves to the page's heading so a screen reader says where you are.
 *
 * Pages read their data after they open, so both wait for the content: the
 * heading may not be there yet, and the page may still be too short to
 * scroll. The waiting ends as soon as the user does something themselves.
 */
@Injectable({ providedIn: 'root' })
export class PageArrival {
  private readonly router = inject(Router);
  private readonly zone = inject(NgZone);
  private readonly injector = inject(Injector);
  private readonly document = inject(DOCUMENT);
  private readonly window = this.document.defaultView as Window & typeof globalThis;

  /** Scroll positions by the id of the navigation that opened the page. */
  private readonly positions = new Map<number, number>();
  private current = 0;
  private url = '';
  private restoredId: number | null = null;
  private stopLooking: () => void = () => undefined;

  constructor() {
    // The site never gets here; tests share one document, and a timer left
    // running would take the focus in the next one.
    inject(DestroyRef).onDestroy(() => this.stopLooking());
  }

  /** Called once, when the app starts. */
  start(): void {
    const history = this.window.history;
    history.scrollRestoration = 'manual';
    // A reload is the browser's: it puts the same page back where it was.
    this.window.addEventListener('pagehide', () => (history.scrollRestoration = 'auto'));
    this.window.addEventListener('pageshow', () => (history.scrollRestoration = 'manual'));

    this.router.events.subscribe((e) => {
      if (e instanceof NavigationStart) {
        this.positions.set(this.current, this.window.scrollY);
        this.restoredId =
          e.navigationTrigger === 'popstate' ? (e.restoredState?.navigationId ?? -1) : null;
      } else if (e instanceof NavigationEnd) {
        const from = this.url;
        this.current = e.id;
        this.url = e.urlAfterRedirects;
        if (from === '' || from === this.url) return;
        const replaced = !!this.router.currentNavigation()?.extras.replaceUrl;
        const samePage = path(from) === path(this.url);
        if (this.restoredId !== null) this.arrive(this.positions.get(this.restoredId) ?? 0);
        // A query changed in place (a cleaned-up address) is not another page.
        else if (!samePage || !replaced) this.arrive();
      }
    });
  }

  /**
   * Scrolls to `top` and moves the focus to the heading. Also for a page that
   * turns into something else without a navigation (registered, pickup saved).
   */
  arrive(top = 0): void {
    this.stopLooking();
    const before = this.document.activeElement;
    this.zone.runOutsideAngular(() =>
      afterNextRender(() => this.settle(top, before), { injector: this.injector }),
    );
  }

  private settle(top: number, before: Element | null): void {
    this.stopLooking();
    let scrolling = true;
    let focusing = true;
    const look = () => {
      const page = this.page();
      const loading = !!page?.querySelector('ui-skeleton');
      if (focusing) {
        const active = this.document.activeElement;
        // The user, a dialog or the page itself has already moved the focus.
        if (active && active !== this.document.body && active !== before) focusing = false;
        else if (this.focusHeading(page, loading)) focusing = false;
      }
      if (scrolling) {
        this.window.scrollTo(0, top);
        if (!loading && this.window.scrollY >= Math.floor(top)) scrolling = false;
      }
      if (!focusing && !scrolling) this.stopLooking();
    };

    const timer = setInterval(look, LOOK_EVERY);
    const giveUp = setTimeout(() => this.stopLooking(), GIVE_UP_AFTER);
    const letGo = () => (scrolling = false);
    for (const type of USER_MOVES) {
      this.window.addEventListener(type, letGo, { capture: true, passive: true });
    }
    this.stopLooking = () => {
      clearInterval(timer);
      clearTimeout(giveUp);
      for (const type of USER_MOVES) {
        this.window.removeEventListener(type, letGo, { capture: true });
      }
      this.stopLooking = () => undefined;
    };
    look();
  }

  /** The routed component of the innermost outlet: the tab inside a frame, not the frame. */
  private page(): Element | null {
    const outlets = [...this.document.querySelectorAll('router-outlet')];
    return (
      outlets
        .reverse()
        .map((o) => o.nextElementSibling)
        .find((el) => !!el) ?? null
    );
  }

  private focusHeading(page: Element | null, loading: boolean): boolean {
    if (!page) return false;
    const heading =
      visible(page, '[data-page-heading]') ?? visible(page, 'h1') ?? visible(page, 'h2');
    // No heading once loaded (the thing is not there): the page itself.
    const target = heading ?? (loading ? null : (page as HTMLElement));
    if (!target) return false;
    if (!target.hasAttribute('tabindex')) target.setAttribute('tabindex', '-1');
    target.dataset['arrived'] = '';
    target.focus({ preventScroll: true });
    return true;
  }
}

function path(url: string): string {
  return url.split(/[?#]/)[0];
}

/** The first match with text that is not hidden by CSS. */
function visible(root: Element, selector: string): HTMLElement | null {
  return (
    [...root.querySelectorAll<HTMLElement>(selector)].find(
      (el) => !!el.textContent?.trim() && el.checkVisibility(),
    ) ?? null
  );
}
