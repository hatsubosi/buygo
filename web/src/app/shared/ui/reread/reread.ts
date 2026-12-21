import { Directive, inject } from '@angular/core';
import { Busy } from '../../../core/layout/busy';

/**
 * On the part of a page that stays while it is read again (frontend.md
 * 「載入中」): once the read has taken more than 300 ms it fades, and comes
 * back when the answer is in. The page wraps the read in `Busy.reread`; the
 * line at the top runs for the same time.
 * `<ul class="ui-rows" uiReread> … </ul>`
 */
@Directive({
  selector: '[uiReread]',
  host: {
    class: 'ui-reread',
    '[class.ui-stale]': 'busy.stale()',
    '[attr.aria-busy]': 'busy.stale() ? "true" : null',
  },
})
export class UiReread {
  protected readonly busy = inject(Busy);
}
