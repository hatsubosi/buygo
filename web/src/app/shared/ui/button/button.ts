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

export type UiButtonVariant =
  'primary' | 'secondary' | 'text' | 'danger' | 'text-danger' | 'discord' | 'line';

/**
 * The one button (frontend.md「按鈕」). Put it on a native element:
 * `<button uiButton="primary" [submitting]="saving()">儲存</button>` or
 * `<a uiButton="secondary" routerLink="/">回首頁</a>`.
 *
 * - `text-danger`: a text button for an action that makes something go away
 *   (移除, 撤銷), where a framed `danger` button would be too loud for a row.
 * - `size="small"`: inside a list row or a card: drawn 40px high, clicks land on 44px.
 * - `size="page"`: the page's main button: full width and 48px on phones,
 *   natural width and 44px on desktop.
 * - `wide`: fills the width of its container at any screen size.
 * - `size="login"`: the 52px full-width login buttons. `discord` and `line` are
 *   the brand-colored login variants; Google uses `secondary`.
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
    '[class.ui-btn--text]': 'variant() === "text" || variant() === "text-danger"',
    '[class.ui-btn--danger]': 'variant() === "danger"',
    '[class.ui-btn--text-danger]': 'variant() === "text-danger"',
    '[class.ui-btn--discord]': 'variant() === "discord"',
    '[class.ui-btn--line]': 'variant() === "line"',
    '[class.ui-btn--small]': 'size() === "small"',
    '[class.ui-btn--page]': 'size() === "page"',
    '[class.ui-btn--wide]': 'wide()',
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
  readonly size = input<'default' | 'small' | 'page' | 'login'>('default');
  readonly wide = input(false, { transform: booleanAttribute });
  readonly type = input<'button' | 'submit' | 'reset'>('button');
  readonly disabled = input(false, { transform: booleanAttribute });
  readonly submitting = input(false, { transform: booleanAttribute });

  protected readonly isButton =
    inject<ElementRef<HTMLElement>>(ElementRef).nativeElement.tagName === 'BUTTON';
  protected readonly inactive = computed(() => this.disabled() || this.submitting());
}
