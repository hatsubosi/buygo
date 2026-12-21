import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { Busy } from './busy';

/**
 * The line that runs along the top of the window while the site waits with
 * something already on screen (`Busy.line`; frontend.md「載入中」). One for
 * the whole site, beside the root outlet.
 */
@Component({
  selector: 'app-busy-line',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    @if (busy.line()) {
      <div class="line" role="progressbar" aria-label="載入中"></div>
    }
  `,
  styles: `
    .line {
      position: fixed;
      inset: 0 0 auto;
      z-index: 1200;
      height: 3px;
      overflow: hidden;
      background: var(--selected);
    }
    .line::before {
      content: '';
      position: absolute;
      inset: 0 auto 0 0;
      width: 40%;
      background: var(--accent);
      animation: busy-line-run 1.1s var(--ease) infinite;
    }
    @keyframes busy-line-run {
      from {
        transform: translateX(-100%);
      }
      to {
        transform: translateX(250%);
      }
    }
    @media (prefers-reduced-motion: reduce) {
      .line::before {
        width: 100%;
        animation: none;
      }
    }
  `,
})
export class BusyLineComponent {
  protected readonly busy = inject(Busy);
}
