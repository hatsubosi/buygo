import { booleanAttribute, ChangeDetectionStrategy, Component, input, model } from '@angular/core';

export interface UiSegment<T extends string> {
  value: T;
  label: string;
}

/**
 * Two to four mutually exclusive options (現金 / 轉帳). `value` is a model,
 * so it works with `[(value)]` and with signal-form fields. Four options with
 * long names take `wrap`: the whole width, two rows of two below 1100px.
 */
@Component({
  selector: 'ui-segmented',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: {
    role: 'group',
    '[attr.aria-label]': 'label()',
    '[class.stretch]': 'stretch() || wrap()',
    '[class.wrap]': 'wrap()',
  },
  template: `
    @for (option of options(); track option.value) {
      <button
        type="button"
        class="segment"
        [class.segment--on]="option.value === value()"
        [attr.aria-pressed]="option.value === value()"
        [disabled]="disabled()"
        (click)="value.set(option.value)"
      >
        {{ option.label }}
      </button>
    }
  `,
  styles: `
    :host {
      --inner-radius: calc(var(--radius-input) - 1.5px);
      display: inline-flex;
      overflow: hidden;
      border: 1.5px solid var(--edge);
      border-radius: var(--radius-input);
      background: var(--surface);
    }
    .segment {
      height: 44px;
      min-width: 112px;
      padding: 0 20px;
      border: 0;
      border-left: 1px solid var(--line);
      border-radius: 0;
      background: transparent;
      color: var(--text);
      font: inherit;
      font-size: 15px;
      cursor: pointer;
      transition:
        background-color var(--t-fast) var(--ease),
        box-shadow var(--t-fast) var(--ease),
        color var(--t-fast) var(--ease);
    }
    /* The chosen segment's frame follows the outer corners at both ends. */
    .segment:first-child {
      border-left: 0;
      border-radius: var(--inner-radius) 0 0 var(--inner-radius);
    }
    .segment:last-child {
      border-radius: 0 var(--inner-radius) var(--inner-radius) 0;
    }
    :host(.stretch) {
      display: flex;
    }
    :host(.stretch) .segment {
      flex: 1;
      min-width: 0;
      padding: 0 8px;
    }
    /* Four long names: two rows of two until one row has the room. */
    @media (max-width: 1099px) {
      :host(.wrap) {
        display: grid;
        grid-template-columns: 1fr 1fr;
      }
      :host(.wrap) .segment:nth-child(odd) {
        border-left: 0;
      }
      :host(.wrap) .segment:nth-child(n + 3) {
        border-top: 1px solid var(--line);
      }
      :host(.wrap) .segment:nth-child(1) {
        border-radius: var(--inner-radius) 0 0 0;
      }
      :host(.wrap) .segment:nth-child(2) {
        border-radius: 0 var(--inner-radius) 0 0;
      }
      :host(.wrap) .segment:nth-child(3) {
        border-radius: 0 0 0 var(--inner-radius);
      }
      :host(.wrap) .segment:nth-child(4) {
        border-radius: 0 0 var(--inner-radius) 0;
      }
    }
    .segment--on {
      background: var(--selected);
      box-shadow: inset 0 0 0 1.5px var(--accent);
      color: var(--accent-hover);
      font-weight: 700;
    }
    .segment:disabled {
      color: var(--text-muted);
      cursor: not-allowed;
    }
    .segment--on:disabled {
      background: var(--surface-sunken);
      box-shadow: inset 0 0 0 1.5px var(--text-muted);
    }
    .segment:focus-visible {
      outline: 2px solid var(--accent);
      outline-offset: -3px;
    }
  `,
})
export class UiSegmented<T extends string = string> {
  readonly options = input.required<readonly UiSegment<T>[]>();
  readonly label = input.required<string>();
  readonly disabled = input(false);
  /** Fill the width, the segments sharing it equally (狀態與截止). */
  readonly stretch = input(false);
  /** Four long options: the whole width, two rows of two below 1100px. */
  readonly wrap = input(false, { transform: booleanAttribute });
  readonly value = model<T>();
}
