import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';

/**
 * What ends a text and stays on one line: 「第 1 套」 with its 「 ×2」 when there is
 * one, or the 「下單時的單價」 of the note about held pieces.
 */
const TAIL = /(?:第 \d+ 套(?: ×\d+)?|下單時的單價)$/;

/**
 * An order line's name, or the note about held pieces. The end that `TAIL`
 * matches is kept on one line; the text itself is unchanged.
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
