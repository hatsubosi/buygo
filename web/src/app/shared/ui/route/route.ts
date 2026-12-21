import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';

export interface UiRouteStop {
  label: string;
  /** What is at this stop now (3 件); a stop with one is lit. */
  note?: string;
  /** Something has gone past this stop. */
  passed?: boolean;
}

/**
 * The way goods travel, as stops on one line (frontend.md「路線」): each stop
 * is a dot with its name under it. A stop that holds something now is lit
 * and says how much; the line up to the furthest of them is dark.
 * `<ui-route label="到貨進度" [stops]="stops()" />`
 */
@Component({
  selector: 'ui-route',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ol [attr.aria-label]="label()" [style.grid-template-columns]="columns()">
      @for (stop of stops(); track stop.label) {
        <li [class.here]="!!stop.note" [class.passed]="!!stop.passed && !stop.note">
          {{ stop.label }}
          @if (stop.note) {
            <b>{{ stop.note }}</b>
          }
        </li>
      }
    </ol>
  `,
  styles: `
    :host {
      display: block;
    }
    ol {
      display: grid;
      margin: 0;
      padding: 14px 6px 12px;
      list-style: none;
    }
    li {
      position: relative;
      /* Room between two names; one that does not fit breaks in the middle. */
      padding: 0 3px;
      color: var(--text-muted);
      font-size: 13px;
      line-height: 1.35;
      text-align: center;
      text-wrap: balance;
    }
    li::before {
      content: '';
      position: relative;
      z-index: 1;
      display: block;
      box-sizing: border-box;
      width: 14px;
      height: 14px;
      margin: 0 auto 6px;
      border: 2px solid var(--line);
      border-radius: 50%;
      background: var(--surface);
    }
    /* The piece of line that leads to this stop. */
    li::after {
      content: '';
      position: absolute;
      top: 6px;
      left: -50%;
      width: 100%;
      height: 2px;
      background: var(--line);
    }
    li:first-child::after {
      display: none;
    }
    li.passed::before {
      border-color: var(--edge);
      background: var(--edge);
    }
    li.passed::after,
    li.here::after {
      background: var(--edge);
    }
    li.here {
      color: var(--text);
      font-weight: 700;
    }
    li.here::before {
      border-color: var(--accent);
      background: var(--accent);
      box-shadow: 0 0 0 4px var(--selected);
    }
    b {
      display: block;
      color: var(--accent);
      font-size: 15px;
    }
    @media (min-width: 900px) {
      ol {
        padding: 18px 12px 14px;
      }
    }
  `,
})
export class UiRoute {
  /** What the route is of, for a screen reader. */
  readonly label = input.required<string>();
  readonly stops = input.required<readonly UiRouteStop[]>();

  protected readonly columns = computed(() => `repeat(${this.stops().length}, minmax(0, 1fr))`);
}
