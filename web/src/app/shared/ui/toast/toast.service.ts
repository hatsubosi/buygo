import { Injectable, signal } from '@angular/core';
import { tokenMs } from '../../utils/motion';

export type UiToastKind = 'normal' | 'error';

export interface UiToast {
  id: number;
  kind: UiToastKind;
  message: string;
}

/** How long each kind stays (frontend.md「提示訊息」). */
export const TOAST_DURATION_MS: Record<UiToastKind, number> = { normal: 4000, error: 8000 };

/**
 * One toast at a time; a new one replaces the old. Not cleared on navigation
 * (it lives in the root injector). The countdown pauses while the pointer or
 * keyboard focus is on the toast. When its time is up it first leaves
 * (frontend.md「動作」, the fast one), then it is gone.
 *
 * Use it only when nothing else on screen shows the outcome (已儲存、已複製、
 * 已登出) or for a failure that belongs to no field or button.
 */
@Injectable({ providedIn: 'root' })
export class UiToastService {
  private readonly _current = signal<UiToast | null>(null);
  readonly current = this._current.asReadonly();
  private readonly _leaving = signal(false);
  /** The toast is on its way out: still on screen, fading. */
  readonly leaving = this._leaving.asReadonly();

  private nextId = 1;
  private timer: ReturnType<typeof setTimeout> | null = null;
  private leaveTimer: ReturnType<typeof setTimeout> | null = null;
  private remainingMs = 0;
  private startedAt = 0;
  private paused = false;

  /** A normal toast: a short sentence, no full stop. */
  show(message: string): void {
    this.open('normal', message);
  }

  /** An error toast: stays 8 s and has a close button. */
  error(message: string): void {
    this.open('error', message);
  }

  dismiss(): void {
    this.clearTimer();
    this.paused = false;
    if (!this._current() || this._leaving()) return;
    const ms = typeof document === 'undefined' ? 0 : tokenMs(document.documentElement, '--t-fast');
    if (ms <= 0) {
      this._current.set(null);
      return;
    }
    this._leaving.set(true);
    this.leaveTimer = setTimeout(() => {
      this.leaveTimer = null;
      this._leaving.set(false);
      this._current.set(null);
    }, ms);
  }

  pause(): void {
    if (this.paused || !this._current()) return;
    this.paused = true;
    this.remainingMs = Math.max(0, this.remainingMs - (Date.now() - this.startedAt));
    this.clearTimer();
  }

  resume(): void {
    if (!this.paused || !this._current()) return;
    this.paused = false;
    this.startTimer();
  }

  private open(kind: UiToastKind, message: string): void {
    this.clearTimer();
    if (this.leaveTimer !== null) clearTimeout(this.leaveTimer);
    this.leaveTimer = null;
    this._leaving.set(false);
    this.paused = false;
    this._current.set({ id: this.nextId++, kind, message });
    this.remainingMs = TOAST_DURATION_MS[kind];
    this.startTimer();
  }

  private startTimer(): void {
    this.startedAt = Date.now();
    this.timer = setTimeout(() => this.dismiss(), this.remainingMs);
  }

  private clearTimer(): void {
    if (this.timer !== null) {
      clearTimeout(this.timer);
      this.timer = null;
    }
  }
}
