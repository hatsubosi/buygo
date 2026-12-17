import {
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  inject,
  input,
  signal,
} from '@angular/core';

/** How long a load may take before the skeleton appears (no flash for fast loads). */
export const SKELETON_DELAY_MS = 300;

/**
 * List-card skeleton (frontend.md「共用元件的規格」): thumbnail plus three bars per
 * row, in --surface-sunken, slowly pulsing unless the user prefers reduced
 * motion. Renders nothing for the first 300 ms.
 */
@Component({
  selector: 'ui-skeleton',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { role: 'status', 'aria-label': '載入中' },
  template: `
    @if (visible()) {
      @for (row of rowList(); track row) {
        <div class="card" aria-hidden="true">
          <div class="thumb"></div>
          <div class="bars">
            <div class="bar bar-1"></div>
            <div class="bar bar-2"></div>
            <div class="bar bar-3"></div>
          </div>
        </div>
      }
    }
  `,
  styles: `
    :host {
      display: flex;
      flex-direction: column;
      gap: 8px;
    }
    .card {
      display: flex;
      gap: 12px;
      padding: 10px;
      border-radius: var(--radius-card);
      background: var(--surface);
    }
    .thumb {
      flex: none;
      width: 84px;
      height: 84px;
      border-radius: 10px;
    }
    .bars {
      display: flex;
      flex: 1;
      flex-direction: column;
      gap: 10px;
      padding-top: 4px;
    }
    .bar {
      border-radius: 6px;
    }
    .bar-1 {
      width: 70%;
      height: 16px;
    }
    .bar-2 {
      width: 45%;
      height: 12px;
    }
    .bar-3 {
      width: 30%;
      height: 20px;
    }
    .thumb,
    .bar {
      background: var(--surface-sunken);
      animation: ui-skeleton-pulse 1.6s ease-in-out infinite;
    }
    @keyframes ui-skeleton-pulse {
      50% {
        opacity: 0.5;
      }
    }
    @media (prefers-reduced-motion: reduce) {
      .thumb,
      .bar {
        animation: none;
      }
    }
  `,
})
export class UiSkeleton {
  readonly rows = input(3);
  protected readonly visible = signal(false);
  protected readonly rowList = computed(() => Array.from({ length: this.rows() }, (_, i) => i));

  constructor() {
    const timer = setTimeout(() => this.visible.set(true), SKELETON_DELAY_MS);
    inject(DestroyRef).onDestroy(() => clearTimeout(timer));
  }
}
