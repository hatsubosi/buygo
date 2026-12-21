import {
  computed,
  effect,
  inject,
  Injectable,
  type Signal,
  signal,
  untracked,
} from '@angular/core';
import {
  NavigationCancel,
  NavigationEnd,
  NavigationError,
  NavigationSkipped,
  NavigationStart,
  Router,
} from '@angular/router';

/** How long something may take before the page says it is waiting (the same as the skeleton's). */
export const BUSY_DELAY_MS = 300;

/** True once `on` has been true for `ms` in a row; false again the moment it is not. */
function late(on: () => boolean, ms: number): Signal<boolean> {
  const out = signal(false);
  // A computed, so the clock starts over only when the answer changes.
  const wanted = computed(on);
  let timer: ReturnType<typeof setTimeout> | undefined;
  effect(() => {
    const now = wanted();
    clearTimeout(timer);
    if (now) timer = setTimeout(() => out.set(true), ms);
    else untracked(() => out.set(false));
  });
  return out.asReadonly();
}

/**
 * What the site is waiting for while something is already on screen
 * (frontend.md「載入中」): a navigation whose page is not there yet, or a page
 * reading again what it shows (another filter, a refresh). Neither changes the
 * screen for the first 300 ms. After that the line at the top runs
 * (`BusyLine`), and what is being read again fades (`[uiReread]`).
 * A page with nothing on screen yet shows a skeleton instead and does not
 * come here.
 */
@Injectable({ providedIn: 'root' })
export class Busy {
  private readonly router = inject(Router);
  private readonly _navigating = signal(false);
  private readonly _arrived = signal(false);
  private readonly rereads = signal(0);
  private current = 0;

  /** A navigation is on its way: from the press until the new page is in, or it is called off. */
  readonly navigating = this._navigating.asReadonly();
  /** The first navigation is over: the page the visitor asked for is in. */
  readonly arrived = this._arrived.asReadonly();
  /** Something on screen has been read again for more than 300 ms. */
  readonly stale = late(() => this.rereads() > 0, BUSY_DELAY_MS);
  /**
   * The line at the top is on: `stale`, or a navigation that has taken more
   * than 300 ms. Not the first navigation: the boot screen of index.html is
   * what waits then.
   */
  readonly line = late(
    () => this.rereads() > 0 || (this._arrived() && this._navigating()),
    BUSY_DELAY_MS,
  );

  constructor() {
    this.router.events.subscribe((event) => {
      if (event instanceof NavigationStart) {
        this.current = event.id;
        this._navigating.set(true);
      } else if (
        (event instanceof NavigationEnd ||
          event instanceof NavigationCancel ||
          event instanceof NavigationError ||
          event instanceof NavigationSkipped) &&
        // A navigation that was replaced ends after the next one began: only the newest one counts.
        (event.id === this.current || !this._navigating())
      ) {
        this._navigating.set(false);
        this._arrived.set(true);
      }
    });
  }

  /**
   * Counts `work` as reading again what the page already shows, until it
   * settles either way. A page calls it only when it keeps its old content.
   * `await this.busy.reread(this.read())`
   */
  reread<T>(work: Promise<T>): Promise<T> {
    this.rereads.update((n) => n + 1);
    const done = () => this.rereads.update((n) => n - 1);
    work.then(done, done);
    return work;
  }
}
