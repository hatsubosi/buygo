import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';

/** One stop on the way of the goods and how many pieces are there now. */
export interface UiStation {
  name: string;
  count: number;
  /** The stop where the goods wait for the organizer (國內抵達): drawn in amber. */
  ready?: boolean;
}

/**
 * Where the pieces of one row are, as small cells in a line: one cell per
 * stop, the number of pieces in it, an empty frame where there are none.
 * The names of the stops go once above the rows (`ui-station-names`), so a
 * cell holds only its number; a screen reader gets 「下單完成 2、國內抵達 1」.
 * `<ui-stations [cells]="row.stations" />`
 */
@Component({
  selector: 'ui-stations',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { role: 'img', '[attr.aria-label]': 'label()' },
  template: `
    @for (cell of cells(); track cell.name) {
      <i [class.has]="cell.count > 0" [class.ready]="cell.count > 0 && cell.ready">{{
        cell.count > 0 ? cell.count : ''
      }}</i>
    }
  `,
  styles: `
    :host {
      display: grid;
      grid-auto-columns: minmax(0, 1fr);
      grid-auto-flow: column;
      gap: 3px;
    }
    i {
      display: grid;
      place-items: center;
      height: 26px;
      border-radius: 3px;
      background: var(--surface-sunken);
      box-shadow: inset 0 0 0 1px var(--line);
      font-size: 14px;
      font-style: normal;
      font-weight: 700;
      line-height: 1;
    }
    i.has {
      background: var(--selected);
      box-shadow: none;
      color: var(--accent-hover);
    }
    i.ready {
      background: var(--warn-bg);
      color: var(--warn);
    }
  `,
})
export class UiStations {
  readonly cells = input.required<readonly UiStation[]>();
  /** What a screen reader says when every cell is empty. */
  readonly none = input('沒有');

  protected readonly label = computed(() => {
    const filled = this.cells().filter((c) => c.count > 0);
    return filled.length ? filled.map((c) => `${c.name} ${c.count}`).join('、') : this.none();
  });
}

/**
 * The names of the stops, once above the rows of `ui-stations` and in the
 * same columns. Hidden from screen readers: each row says its own names.
 * `<ui-station-names [names]="names" />`
 */
@Component({
  selector: 'ui-station-names',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { 'aria-hidden': 'true' },
  template: `
    @for (name of names(); track name) {
      <span>{{ name }}</span>
    }
  `,
  styles: `
    :host {
      display: grid;
      grid-auto-columns: minmax(0, 1fr);
      grid-auto-flow: column;
      gap: 3px;
      color: var(--text-muted);
      font-size: 13px;
      font-weight: 500;
      line-height: 1.3;
      text-align: center;
    }
    /* A name that does not fit its column breaks in the middle (下單 / 完成),
       never into its neighbour and never three characters and one. */
    span {
      padding: 0 2px;
      text-wrap: balance;
    }
  `,
})
export class UiStationNames {
  readonly names = input.required<readonly string[]>();
}
