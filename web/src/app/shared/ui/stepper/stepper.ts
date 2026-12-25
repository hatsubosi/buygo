import {
  ChangeDetectionStrategy,
  Component,
  booleanAttribute,
  computed,
  input,
  model,
} from '@angular/core';
import { parseWholeNumber } from '../../utils/whole-number';
import { UiIcon } from '../icon/icon';

let nextStepperId = 0;

/**
 * Quantity stepper: minus, number, plus, each 44px high; minus and plus are 44px
 * wide, the number 52px (40px under `fill`, where the three also grow). The number
 * can be typed. Above 0 the frame and the number take the pen colour. At the lower limit minus is disabled; at the upper limit plus is
 * disabled and `maxReason` (「每人限購 2」「只剩 3」) shows underneath, tied to
 * the number and to plus. `fill` lets it take the width it is given (a narrow cell where it sits
 * under the name) instead of its own. A cell narrower than that sets
 * `--ui-step-shrink: 1` and `--ui-step-min`, and minus and plus give up the difference.
 */
@Component({
  selector: 'ui-stepper',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '[class.has-quantity]': 'value() > 0', '[class.fill]': 'fill()' },
  imports: [UiIcon],
  template: `
    <div class="box">
      <button
        type="button"
        class="step"
        [attr.aria-label]="minusLabel()"
        [disabled]="disabled() || atMin()"
        (click)="set(value() - 1)"
      >
        <ui-icon name="minus" />
      </button>
      <input
        type="text"
        inputmode="numeric"
        class="num"
        [attr.aria-label]="label()"
        [attr.aria-describedby]="showReason() ? reasonId : null"
        [value]="value()"
        [disabled]="disabled()"
        (change)="onTyped($event)"
      />
      <button
        type="button"
        class="step"
        [attr.aria-label]="plusLabel()"
        [attr.aria-describedby]="showReason() ? reasonId : null"
        [disabled]="disabled() || atMax()"
        (click)="set(value() + 1)"
      >
        <ui-icon name="plus" />
      </button>
    </div>
    @if (showReason()) {
      <span class="reason" [id]="reasonId">{{ maxReason() }}</span>
    }
  `,
  styles: `
    :host {
      display: inline-flex;
      flex-direction: column;
      align-items: flex-start;
      gap: 6px;
    }
    .box {
      display: inline-flex;
      align-items: center;
      overflow: hidden;
      border: 1.5px solid var(--edge);
      border-radius: var(--radius-input);
      background: var(--surface);
      transition: border-color var(--t-fast) var(--ease);
    }
    /* Something is chosen: the frame and the number take the pen colour. */
    :host(.has-quantity) .box {
      border-color: var(--accent);
    }
    :host(.has-quantity) .num:not(:disabled) {
      color: var(--accent);
    }
    .step {
      display: flex;
      align-items: center;
      justify-content: center;
      width: 44px;
      height: 44px;
      padding: 0;
      border: 0;
      background: transparent;
      color: var(--text);
      cursor: pointer;
    }
    .step:disabled {
      color: var(--text-disabled);
      cursor: not-allowed;
    }
    .step:focus-visible,
    .num:focus-visible {
      outline: 2px solid var(--accent);
      outline-offset: -2px;
    }
    .num {
      box-sizing: border-box;
      width: 52px;
      height: 44px;
      margin: 0;
      padding: 0;
      border: 0;
      border-left: 1px solid var(--line);
      border-right: 1px solid var(--line);
      border-radius: 0;
      background: transparent;
      color: var(--text);
      font: inherit;
      font-size: var(--input-font-size);
      font-weight: 700;
      text-align: center;
      outline: none;
    }
    .num:disabled {
      color: var(--text-muted);
    }
    .reason {
      color: var(--text-muted);
      font-size: 13px;
    }
    :host(.fill) {
      align-items: stretch;
    }
    :host(.fill) .box {
      display: flex;
    }
    :host(.fill) .step,
    :host(.fill) .num {
      flex: 1 0 auto;
      min-width: 36px;
    }
    :host(.fill) .step {
      flex-shrink: var(--ui-step-shrink, 0);
      min-width: var(--ui-step-min, 36px);
    }
    :host(.fill) .num {
      width: 40px;
    }
  `,
})
export class UiStepper {
  readonly value = model(0);
  readonly min = input(0);
  /** No upper limit when null. */
  readonly max = input<number | null>(null);
  readonly maxReason = input('');
  readonly label = input('數量');
  /** What is counted, for the buttons' names (「增加 黑 S」) when a page has many steppers. */
  readonly itemName = input('');
  readonly disabled = input(false);
  readonly fill = input(false, { transform: booleanAttribute });

  protected readonly minusLabel = computed(() => `減少 ${this.itemName()}`.trim());
  protected readonly plusLabel = computed(() => `增加 ${this.itemName()}`.trim());
  protected readonly reasonId = `ui-stepper-reason-${nextStepperId++}`;
  protected readonly atMin = computed(() => this.value() <= this.min());
  protected readonly atMax = computed(() => {
    const max = this.max();
    return max !== null && this.value() >= max;
  });
  protected readonly showReason = computed(() => this.atMax() && !!this.maxReason());

  protected set(next: number): void {
    const max = this.max();
    let clamped = Math.max(this.min(), next);
    if (max !== null) clamped = Math.min(max, clamped);
    this.value.set(clamped);
  }

  protected onTyped(event: Event): void {
    const field = event.target as HTMLInputElement;
    const typed = parseWholeNumber(field.value);
    this.set(typed ?? this.value());
    // The model may not change (e.g. typed above max), so write the shown value back.
    field.value = String(this.value());
  }
}
