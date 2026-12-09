import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { FormControl, ReactiveFormsModule } from '@angular/forms';
import { UiChoice } from '../../../shared/ui/choice/choice';
import { UiField, UiInput } from '../../../shared/ui/field/field';

/**
 * 付款方式 and 轉帳說明 of a settings page, shared by group buys and
 * events (the card and its heading stay with the page).
 */
@Component({
  selector: 'app-payment-methods',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ReactiveFormsModule, UiChoice, UiField, UiInput],
  template: `
    <fieldset>
      <legend [class.sr-only]="hideLegend()">付款方式</legend>
      <ui-choice><input type="checkbox" [formControl]="cash()" />{{ cashLabel() }}</ui-choice>
      <ui-choice><input type="checkbox" [formControl]="transfer()" />轉帳</ui-choice>
    </fieldset>
    <ui-field label="轉帳說明（成員回報付款時會看到）" [error]="instructionsError()">
      <textarea
        uiInput
        rows="2"
        [formControl]="instructions()"
        [maxlength]="instructionsMax()"
      ></textarea>
    </ui-field>
  `,
  styles: `
    :host {
      display: flex;
      flex-direction: column;
      gap: 12px;
    }
    fieldset {
      display: flex;
      flex-direction: column;
      gap: 2px;
      margin: 0;
      padding: 8px 14px 12px;
      border: 1px solid var(--line);
      border-radius: 12px;
    }
    legend {
      padding: 0 6px;
      color: var(--text-muted);
      font-size: 12px;
    }
  `,
})
export class PaymentMethodsBlockComponent {
  readonly cash = input.required<FormControl<boolean>>();
  readonly transfer = input.required<FormControl<boolean>>();
  readonly instructions = input.required<FormControl<string>>();
  readonly instructionsMax = input.required<number>();
  readonly instructionsError = input('');
  readonly cashLabel = input('現金');
  /** The card's own heading already says 付款方式: keep the legend for screen readers only. */
  readonly hideLegend = input(false);
}
