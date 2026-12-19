import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';

/**
 * The steps of one job, as a line across the page: each step is numbered,
 * the ones done have a dark line over them, the current one the pen's.
 * Up to three steps share the width evenly; with more, each takes room by
 * the length of its name, so the longest still fits on a phone.
 * `<ui-steps label="下單步驟" [steps]="['選商品', '取貨與聯絡', '確認送出']" [current]="1" />`
 */
@Component({
  selector: 'ui-steps',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ol [attr.aria-label]="label()" [style.grid-template-columns]="columns()">
      @for (step of steps(); track step; let i = $index) {
        <li [class.done]="i < current()" [attr.aria-current]="i === current() ? 'step' : null">
          {{ i + 1 }} {{ step }}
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
      gap: 4px;
      margin: 0;
      padding: 0;
      list-style: none;
    }
    li {
      min-width: 0;
      padding-top: 6px;
      border-top: 3px solid var(--line);
      color: var(--text-muted);
      font-size: 13px;
      line-height: 1.4;
      overflow-wrap: anywhere;
    }
    li.done {
      border-top-color: var(--edge);
    }
    li[aria-current] {
      border-top-color: var(--accent);
      color: var(--text);
      font-weight: 700;
    }
  `,
})
export class UiSteps {
  /** What the steps are of, for a screen reader (下單步驟). */
  readonly label = input.required<string>();
  readonly steps = input.required<readonly string[]>();
  /** The index of the step the page is. */
  readonly current = input.required<number>();

  protected readonly columns = computed(() => {
    const steps = this.steps();
    if (steps.length <= 3) return `repeat(${steps.length}, minmax(0, 1fr))`;
    // The number and the space before the name count as two characters.
    return steps.map((s) => `minmax(0, ${s.length + 2}fr)`).join(' ');
  });
}
