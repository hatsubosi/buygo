import { DOCUMENT } from '@angular/common';
import { Injectable, inject, signal } from '@angular/core';

/** 跟隨系統, 淺色 or 深色 (frontend.md「設計變數」). */
export type ThemeChoice = 'system' | 'light' | 'dark';

/** Where the choice is kept on this device; public/theme-init.js reads the same key. */
export const THEME_KEY = 'buygo.theme';

const DARK_QUERY = '(prefers-color-scheme: dark)';

/**
 * Which colour set the page uses: `data-theme` on <html> is 'light' or 'dark'.
 * 'system' follows the device and changes with it; a fixed choice is kept on
 * this device only (not on the account). public/theme-init.js has already set
 * the attribute before the app starts; this keeps it right afterwards.
 */
@Injectable({ providedIn: 'root' })
export class Theme {
  private readonly document = inject(DOCUMENT);
  private readonly system = this.document.defaultView?.matchMedia?.(DARK_QUERY);
  private readonly chosen = signal<ThemeChoice>(this.read());

  readonly choice = this.chosen.asReadonly();

  /** Called once at startup: applies the choice and follows the device from then on. */
  start(): void {
    this.system?.addEventListener('change', () => this.apply());
    this.apply();
  }

  choose(choice: ThemeChoice): void {
    this.chosen.set(choice);
    try {
      const storage = this.document.defaultView?.localStorage;
      if (choice === 'system') storage?.removeItem(THEME_KEY);
      else storage?.setItem(THEME_KEY, choice);
    } catch {
      // Storage full or blocked: the choice lasts until the page is reloaded.
    }
    this.apply();
  }

  private read(): ThemeChoice {
    try {
      const kept = this.document.defaultView?.localStorage.getItem(THEME_KEY);
      return kept === 'light' || kept === 'dark' ? kept : 'system';
    } catch {
      return 'system';
    }
  }

  private apply(): void {
    const choice = this.chosen();
    const dark = choice === 'dark' || (choice === 'system' && !!this.system?.matches);
    this.document.documentElement.dataset['theme'] = dark ? 'dark' : 'light';
  }
}
