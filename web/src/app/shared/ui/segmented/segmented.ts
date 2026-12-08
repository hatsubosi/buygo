import { ChangeDetectionStrategy, Component, input, model } from '@angular/core';

export interface UiSegment<T extends string> {
  value: T;
  label: string;
}

/**
 * Two to four mutually exclusive options (現金 / 轉帳). `value` is a model,
 * so it works with `[(value)]` and with signal-form fields.
 */
@Component({
  selector: 'ui-segmented',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { role: 'group', '[attr.aria-label]': 'label()', '[class.stretch]': 'stretch()' },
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
      display: inline-flex;
      gap: 4px;
      padding: 4px;
      border-radius: 12px;
      background: var(--surface-sunken);
    }
    .segment {
      height: 44px;
      min-width: 112px;
      padding: 0 20px;
      border: 0;
      border-radius: 10px;
      background: transparent;
      color: var(--text-muted);
      font: inherit;
      font-size: 15px;
      cursor: pointer;
    }
    :host(.stretch) {
      display: flex;
    }
    :host(.stretch) .segment {
      flex: 1;
      min-width: 0;
      padding: 0 8px;
    }
    .segment--on {
      background: var(--accent);
      color: var(--on-accent);
      font-weight: 700;
    }
    .segment:disabled {
      color: var(--text-disabled);
      cursor: default;
    }
    .segment--on:disabled {
      background: var(--line);
    }
    .segment:focus-visible {
      outline: 2px solid var(--accent);
      outline-offset: 2px;
    }
  `,
})
export class UiSegmented<T extends string = string> {
  readonly options = input.required<readonly UiSegment<T>[]>();
  readonly label = input.required<string>();
  readonly disabled = input(false);
  /** Fill the width, the segments sharing it equally (狀態與截止). */
  readonly stretch = input(false);
  readonly value = model<T>();
}
