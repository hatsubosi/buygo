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

export type UiSkeletonShape = 'list' | 'sheet' | 'form';

/**
 * What a page shows while it loads (frontend.md「共用元件的規格」), in the shape
 * of what is coming: `list` (cards with a thumbnail and three bars, the
 * default), `sheet` (one order or registration: a heading and `rows` lines
 * with an amount at the right) or `form` (`rows` labelled fields). The blocks
 * are --surface-sunken and pulse slowly unless the user prefers reduced
 * motion. Renders nothing for the first 300 ms.
 */
@Component({
  selector: 'ui-skeleton',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { role: 'status', 'aria-label': '載入中', '[class]': 'shape()' },
  template: `
    @if (visible()) {
      @if (shape() === 'sheet') {
        <div class="bar head" aria-hidden="true"></div>
      }
      @for (row of rowList(); track row) {
        <div class="row" aria-hidden="true">
          <div class="bar a"></div>
          <div class="bars">
            <div class="bar b"></div>
            <div class="bar c"></div>
            <div class="bar d"></div>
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
    .bar {
      border-radius: 4px;
      background: var(--surface-sunken);
      animation: ui-skeleton-pulse 1.6s ease-in-out infinite;
    }
    /* list: a thumbnail and three bars per card */
    .row {
      display: flex;
      gap: 12px;
      padding: 10px;
      border-radius: var(--radius-card);
      background: var(--surface);
    }
    .a {
      flex: none;
      width: 84px;
      height: 84px;
    }
    .bars {
      display: flex;
      flex: 1;
      flex-direction: column;
      gap: 10px;
      padding-top: 4px;
    }
    .b {
      width: 70%;
      height: 16px;
    }
    .c {
      width: 45%;
      height: 12px;
    }
    .d {
      width: 30%;
      height: 20px;
    }
    /* sheet: one card, a heading, then lines with an amount at the right */
    :host(.sheet) {
      gap: 0;
      padding: 14px;
      border: 1px solid var(--line);
      border-radius: var(--radius-card);
      background: var(--surface);
    }
    .head {
      width: 40%;
      height: 22px;
      margin-bottom: 6px;
    }
    :host(.sheet) .row {
      flex-direction: row-reverse;
      align-items: center;
      padding: 12px 0;
      border-top: 1px solid var(--line);
      border-radius: 0;
    }
    :host(.sheet) .a {
      width: 56px;
      height: 16px;
    }
    :host(.sheet) .bars {
      padding: 0;
    }
    :host(.sheet) .d,
    :host(.form) .d {
      display: none;
    }
    /* form: a label and a field per row */
    :host(.form) {
      gap: 14px;
    }
    :host(.form) .row {
      padding: 0;
      background: none;
    }
    :host(.form) .a {
      display: none;
    }
    :host(.form) .bars {
      gap: 6px;
      padding: 0;
    }
    :host(.form) .b {
      width: 30%;
      height: 14px;
    }
    :host(.form) .c {
      width: 100%;
      height: 48px;
      border-radius: var(--radius-input);
    }
    @keyframes ui-skeleton-pulse {
      50% {
        opacity: 0.5;
      }
    }
    @media (prefers-reduced-motion: reduce) {
      .bar {
        animation: none;
      }
    }
  `,
})
export class UiSkeleton {
  readonly rows = input(3);
  readonly shape = input<UiSkeletonShape>('list');
  protected readonly visible = signal(false);
  protected readonly rowList = computed(() => Array.from({ length: this.rows() }, (_, i) => i));

  constructor() {
    const timer = setTimeout(() => this.visible.set(true), SKELETON_DELAY_MS);
    inject(DestroyRef).onDestroy(() => clearTimeout(timer));
  }
}
