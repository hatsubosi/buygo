import { ChangeDetectionStrategy, Component, inject, ViewEncapsulation } from '@angular/core';
import { UiIcon } from '../icon/icon';
import { UiToastService } from './toast.service';

/**
 * Renders the current toast. Place once, in the root component. The two live
 * regions always exist so screen readers announce what appears in them; the
 * toast never takes focus.
 */
@Component({
  selector: 'ui-toast-host',
  changeDetection: ChangeDetectionStrategy.OnPush,
  encapsulation: ViewEncapsulation.None,
  imports: [UiIcon],
  host: { class: 'ui-toast-host' },
  template: `
    <div role="status" class="ui-toast-region">
      @if (toast(); as t) {
        @if (t.kind === 'normal') {
          <div
            class="ui-toast"
            [class.ui-toast--leaving]="toasts.leaving()"
            (mouseenter)="toasts.pause()"
            (mouseleave)="toasts.resume()"
            (focusin)="toasts.pause()"
            (focusout)="toasts.resume()"
          >
            <ui-icon name="check" class="ui-toast__check" />
            <span>{{ t.message }}</span>
          </div>
        }
      }
    </div>
    <div role="alert" class="ui-toast-region">
      @if (toast(); as t) {
        @if (t.kind === 'error') {
          <div
            class="ui-toast ui-toast--error"
            [class.ui-toast--leaving]="toasts.leaving()"
            (mouseenter)="toasts.pause()"
            (mouseleave)="toasts.resume()"
            (focusin)="toasts.pause()"
            (focusout)="toasts.resume()"
          >
            <span>{{ t.message }}</span>
            <button
              type="button"
              class="ui-toast__close"
              aria-label="關閉"
              (click)="toasts.dismiss()"
            >
              <ui-icon name="close" />
            </button>
          </div>
        }
      }
    </div>
  `,
  styleUrl: './toast-host.css',
})
export class UiToastHost {
  protected readonly toasts = inject(UiToastService);
  protected readonly toast = this.toasts.current;
}
