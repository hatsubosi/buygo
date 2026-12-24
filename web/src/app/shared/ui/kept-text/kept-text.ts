import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';

/** 「第 1 套」 at the end of a line's name, with its 「 ×2」 when there is one. */
const TAIL = /第 \d+ 套(?: ×\d+)?$/;

/**
 * An order line's name. A bundle claim ends in 「第 N 套 ×N」, which is kept on
 * one line; the text itself is unchanged.
 * `<ui-kept-text [text]="row.name + ' ×' + row.quantity" />`
 */
@Component({
  selector: 'ui-kept-text',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `{{ parts().head }}<span class="kept">{{ parts().tail }}</span>`,
  styles: `
    .kept {
      white-space: nowrap;
    }
  `,
})
export class UiKeptTextComponent {
  readonly text = input.required<string>();

  protected readonly parts = computed(() => {
    const text = this.text();
    const tail = TAIL.exec(text)?.[0] ?? '';
    return { head: text.slice(0, text.length - tail.length), tail };
  });
}
