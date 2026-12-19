import { ChangeDetectionStrategy, Component, booleanAttribute, input } from '@angular/core';

/**
 * A few facts about one thing as a grid of cells, the name over the value
 * (截止, 主辦, 匯率), instead of one line strung together with dots. Two
 * columns on a phone; `columns` is how many from 768px. A cell left alone on
 * the last row takes the whole row on a phone. `open` leaves out the line
 * under the last row, for a grid that sits on something with its own edge.
 *
 * On a coloured ground the page sets `--facts-edge`, `--facts-line` and
 * `--facts-label`.
 */
@Component({
  selector: 'ui-facts',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '[class]': '"cols-" + columns()', '[class.open]': 'open()' },
  template: `<ng-content />`,
  styles: `
    :host {
      display: grid;
      grid-template-columns: 1fr 1fr;
      border-top: 1.5px solid var(--facts-edge, var(--edge));
    }
    /* The last row's line slides under the edge of the grid and is cut off. */
    :host(.open) {
      overflow: hidden;
      margin-bottom: 0;
      padding-bottom: 0;
    }
    :host(.open) ::ng-deep ui-fact {
      margin-bottom: -1px;
    }
    @media (min-width: 768px) {
      :host(.cols-3) {
        grid-template-columns: repeat(3, 1fr);
      }
      :host(.cols-4) {
        grid-template-columns: repeat(4, 1fr);
      }
    }
  `,
})
export class UiFacts {
  readonly columns = input<2 | 3 | 4>(2);
  readonly open = input(false, { transform: booleanAttribute });
}

/** One cell of `ui-facts`: `label` over whatever it holds. */
@Component({
  selector: 'ui-fact',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `<span class="k">{{ label() }}</span
    ><span class="v"><ng-content /></span>`,
  styles: `
    :host {
      display: block;
      min-width: 0;
      padding: 8px 12px 9px 0;
      border-bottom: 1px solid var(--facts-line, var(--line));
    }
    @media (max-width: 767px) {
      :host(:last-child:nth-child(odd)) {
        grid-column: 1 / -1;
      }
    }
    .k {
      display: block;
      color: var(--facts-label, var(--text-muted));
      font-size: 13px;
      line-height: 1.4;
    }
    .v {
      display: block;
      font-weight: 700;
      line-height: 1.4;
      overflow-wrap: anywhere;
    }
  `,
})
export class UiFact {
  readonly label = input.required<string>();
}
