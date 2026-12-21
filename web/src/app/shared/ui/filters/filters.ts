import {
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  effect,
  ElementRef,
  inject,
  Injector,
  input,
  model,
  output,
} from '@angular/core';

export interface UiFilterOption<T> {
  value: T;
  label: string;
  /** How many rows it would show; left out while unknown. */
  count?: number | null;
}

/**
 * The filters over a list: round buttons in one row, each with how many rows
 * it would show. One is always chosen (「全部」 comes first); the chosen one is
 * lit, and one that would show nothing is dimmed but can still be pressed.
 * On phones the row scrolls sideways and runs to the edges of the screen; the
 * chosen one is brought into view on entry and whenever it changes.
 * `value` changes only when another one is chosen; `pressed` also tells of a
 * press on the chosen one, for a list that reads its rows again on it.
 * `<ui-filters label="篩選訂單" [options]="filters()" [(value)]="filter" />`
 */
@Component({
  selector: 'ui-filters',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { role: 'group', '[attr.aria-label]': 'label()' },
  template: `
    @for (o of options(); track o.value) {
      <button
        type="button"
        [class.zero]="o.count === 0 && o.value !== value()"
        [attr.aria-pressed]="o.value === value()"
        (click)="press(o.value)"
      >
        {{ o.label }}
        @if (o.count !== null && o.count !== undefined) {
          <b>{{ o.count }}</b>
        }
      </button>
    }
  `,
  styles: `
    :host {
      display: flex;
      gap: 6px;
      margin: 0 calc(-1 * var(--page-gutter));
      padding: 2px var(--page-gutter);
      overflow-x: auto;
      scrollbar-width: none;
    }
    button {
      position: relative;
      display: inline-flex;
      flex: none;
      align-items: center;
      gap: 6px;
      min-height: 40px;
      padding: 0 12px;
      border: 1.5px solid var(--line);
      border-radius: 999px;
      background: var(--surface);
      color: var(--text);
      font: inherit;
      font-weight: 500;
      white-space: nowrap;
      cursor: pointer;
    }
    /* Drawn 40px high, pressed over 44px. */
    button::after {
      content: '';
      position: absolute;
      inset: -3.5px 0;
    }
    b {
      font-weight: 700;
    }
    button[aria-pressed='true'] {
      border-color: var(--accent);
      background: var(--selected);
      color: var(--accent-hover);
      font-weight: 700;
    }
    button.zero {
      background: none;
      color: var(--text-muted);
    }
    button:focus-visible {
      outline: 2px solid var(--accent);
      outline-offset: 2px;
    }
    @media (min-width: 768px) {
      :host {
        margin: 0;
        padding: 2px 0;
      }
    }
  `,
})
export class UiFilters<T> {
  /** What is being filtered, for a screen reader: 「篩選訂單」. */
  readonly label = input.required<string>();
  readonly options = input.required<readonly UiFilterOption<T>[]>();
  readonly value = model.required<T>();
  readonly pressed = output<T>();

  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly injector = inject(Injector);

  constructor() {
    effect(() => {
      this.value();
      this.options();
      afterNextRender(() => this.revealChosen(), { injector: this.injector });
    });
  }

  /** Scrolls the row sideways (never the page) so the chosen filter is in view. */
  private revealChosen(): void {
    const row = this.host.nativeElement;
    const chosen = row.querySelector<HTMLElement>('button[aria-pressed="true"]');
    if (!chosen) return;
    const box = row.getBoundingClientRect();
    const button = chosen.getBoundingClientRect();
    const gutter = parseFloat(getComputedStyle(row).paddingLeft) || 0;
    if (button.left < box.left + gutter) row.scrollLeft -= box.left + gutter - button.left;
    else if (button.right > box.right - gutter)
      row.scrollLeft += button.right - (box.right - gutter);
  }

  protected press(value: T): void {
    this.value.set(value);
    this.pressed.emit(value);
  }
}
