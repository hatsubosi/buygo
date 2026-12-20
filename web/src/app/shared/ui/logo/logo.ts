import { ChangeDetectionStrategy, Component } from '@angular/core';

/**
 * The mark (a flag on the accent colour) and the name beside it. It draws no
 * link and sets no size for the name: the place that shows it does both.
 * `<a routerLink="/" class="brand"><ui-logo /></a>`
 */
@Component({
  selector: 'ui-logo',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <svg viewBox="0 0 48 48" aria-hidden="true">
      <rect width="48" height="48" rx="11" />
      <path d="M15 9.5V40" stroke-width="4" stroke-linecap="round" />
      <path d="M15 11h19l-5 6.5 5 6.5H15z" stroke-width="2.4" stroke-linejoin="round" />
    </svg>
    BuyGo
  `,
  styles: `
    :host {
      display: inline-flex;
      align-items: center;
      gap: 8px;
      font-weight: 700;
    }
    /* The ground takes the accent and the flag its text colour, in both colour sets. */
    svg {
      flex: none;
      width: 1.3em;
      height: 1.3em;
      fill: var(--accent);
      stroke: var(--on-accent);
    }
    path:last-child {
      fill: var(--on-accent);
    }
  `,
})
export class UiLogo {}
