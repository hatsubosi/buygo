import {
  booleanAttribute,
  ChangeDetectionStrategy,
  Component,
  computed,
  ElementRef,
  inject,
  input,
  ViewEncapsulation,
} from '@angular/core';

export type UiButtonVariant = 'primary' | 'secondary' | 'text' | 'danger' | 'discord' | 'line';

/**
 * The one button (frontend.md「按鈕」). Put it on a native element:
 * `<button uiButton="primary" [submitting]="saving()">儲存</button>` or
 * `<a uiButton="secondary" routerLink="/">回首頁</a>`.
 *
 * - `size="page"`: the page's main button: full width and 48px on phones,
 *   natural width and 44px on desktop.
 * - `size="login"`: the 56px full-width login buttons. `discord` and `line` are
 *   the brand-colored login variants (UiNav board); Google uses `secondary`.
 * - `submitting`: keeps the label, adds a spinner before it and disables the
 *   button until the caller sets it back (when the RPC returns).
 */
@Component({
  selector: 'button[uiButton], a[uiButton]',
  changeDetection: ChangeDetectionStrategy.OnPush,
  encapsulation: ViewEncapsulation.None,
  host: {
    class: 'ui-btn',
    '[class.ui-btn--primary]': 'variant() === "primary"',
    '[class.ui-btn--secondary]': 'variant() === "secondary"',
    '[class.ui-btn--text]': 'variant() === "text"',
    '[class.ui-btn--danger]': 'variant() === "danger"',
    '[class.ui-btn--discord]': 'variant() === "discord"',
    '[class.ui-btn--line]': 'variant() === "line"',
    '[class.ui-btn--page]': 'size() === "page"',
    '[class.ui-btn--login]': 'size() === "login"',
    '[class.ui-btn--submitting]': 'submitting()',
    '[attr.disabled]': 'isButton && inactive() ? "" : null',
    '[attr.aria-disabled]': '!isButton && inactive() ? "true" : null',
    '[attr.tabindex]': '!isButton && inactive() ? "-1" : null',
    '[attr.aria-busy]': 'submitting() ? "true" : null',
    '[attr.type]': 'isButton ? type() : null',
  },
  template: `
    @if (submitting()) {
      <span class="ui-btn__spinner" aria-hidden="true"></span>
    }
    <ng-content />
  `,
  styleUrl: './button.css',
})
export class UiButton {
  readonly variant = input<UiButtonVariant, UiButtonVariant | ''>('primary', {
    alias: 'uiButton',
    transform: (v) => v || 'primary',
  });
  readonly size = input<'default' | 'page' | 'login'>('default');
  readonly type = input<'button' | 'submit' | 'reset'>('button');
  readonly disabled = input(false, { transform: booleanAttribute });
  readonly submitting = input(false, { transform: booleanAttribute });

  protected readonly isButton =
    inject<ElementRef<HTMLElement>>(ElementRef).nativeElement.tagName === 'BUTTON';
  protected readonly inactive = computed(() => this.disabled() || this.submitting());
}
