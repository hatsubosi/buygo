import { Directive, inject, input } from '@angular/core';

import { UiToastService } from '../toast/toast.service';

/**
 * A button that copies a piece of text and says 已複製 in a toast; when the
 * browser refuses, the toast says to select it by hand, so the text itself
 * has to be on the page too.
 * `<button uiButton="secondary" size="small" type="button" [uiCopy]="id">複製</button>`
 */
@Directive({
  selector: 'button[uiCopy]',
  host: { '(click)': 'copy()' },
})
export class UiCopy {
  private readonly toast = inject(UiToastService);

  /** The text to copy. */
  readonly uiCopy = input.required<string>();

  protected async copy(): Promise<void> {
    try {
      await navigator.clipboard.writeText(this.uiCopy());
      this.toast.show('已複製');
    } catch {
      this.toast.error('無法複製，請手動選取');
    }
  }
}
