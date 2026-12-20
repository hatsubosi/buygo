import { DOCUMENT } from '@angular/common';
import { Injectable, inject, signal, type Signal } from '@angular/core';

/**
 * What the device is like right now, for the few things CSS cannot decide by
 * itself (whether to fold something away, whether to wait before a motion).
 * Each value follows the device as it changes; without `matchMedia` (tests)
 * they are false.
 */
@Injectable({ providedIn: 'root' })
export class Viewport {
  private readonly view = inject(DOCUMENT).defaultView;

  /** 900px and wider: lists are laid out as tables (frontend.md「斷點」). */
  readonly wide = this.follow('(min-width: 900px)');
  /** The device asks for less motion. */
  readonly calm = this.follow('(prefers-reduced-motion: reduce)');

  private follow(query: string): Signal<boolean> {
    const list = typeof this.view?.matchMedia === 'function' ? this.view.matchMedia(query) : null;
    const matches = signal(list?.matches ?? false);
    list?.addEventListener('change', () => matches.set(list.matches));
    return matches.asReadonly();
  }
}
