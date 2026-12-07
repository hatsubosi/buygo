import { Injectable, signal } from '@angular/core';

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
 * keyboard focus is on the toast.
 *
 * Use it only when nothing else on screen shows the outcome (已儲存、已複製、
 * 已登出) or for a failure that belongs to no field or button.
 */
@Injectable({ providedIn: 'root' })
export class UiToastService {
  private readonly _current = signal<UiToast | null>(null);
  readonly current = this._current.asReadonly();

  private nextId = 1;
  private timer: ReturnType<typeof setTimeout> | null = null;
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
    this._current.set(null);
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
