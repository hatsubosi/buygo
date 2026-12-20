import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { UiButton } from '../../../shared/ui/button/button';

/**
 * What a registration card shows in place of its items once everyone is in:
 * 「入場 ×2、午餐便當，都到了」 and 展開, which asks for the items back.
 */
@Component({
  selector: 'app-arrived-line',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiButton],
  template: `
    <span>{{ line() }}</span>
    <button
      type="button"
      uiButton="text"
      size="small"
      [attr.aria-label]="'展開 ' + name()"
      (click)="unfold.emit()"
    >
      展開
    </button>
  `,
  styles: `
    :host {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 12px;
      min-height: 44px;
      color: var(--text-muted);
      font-size: 14px;
    }
  `,
})
export class ArrivedLineComponent {
  readonly line = input.required<string>();
  /** The person, for the button's name. */
  readonly name = input.required<string>();
  readonly unfold = output<void>();
}
