import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { toObservable, toSignal } from '@angular/core/rxjs-interop';
import { FormControl, ReactiveFormsModule } from '@angular/forms';
import { startWith, switchMap } from 'rxjs';
import { UiChoice } from '../../../shared/ui/choice/choice';
import { UiField, UiInput } from '../../../shared/ui/field/field';

/**
 * 付款方式 and 轉帳說明 of a settings page, shared by group buys and
 * events (the part and its heading stay with the page).
 */
@Component({
  selector: 'app-payment-methods',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ReactiveFormsModule, UiChoice, UiField, UiInput],
  template: `
    @if (!hideLegend()) {
      <span class="name">付款方式</span>
    }
    <div class="ui-rows" role="group" aria-label="付款方式">
      <ui-choice><input type="checkbox" [formControl]="cash()" />{{ cashLabel() }}</ui-choice>
      <ui-choice><input type="checkbox" [formControl]="transfer()" />轉帳</ui-choice>
    </div>
    <!-- Only once 轉帳 is ticked: an unticked choice takes one row. -->
    @if (transferOn()) {
      <ui-field label="轉帳說明（成員回報付款時會看到）" [error]="instructionsError()">
        <textarea
          uiInput
          rows="2"
          [formControl]="instructions()"
          [maxlength]="instructionsMax()"
        ></textarea>
      </ui-field>
    }
  `,
  styles: `
    :host {
      display: flex;
      flex-direction: column;
      gap: 12px;
    }
    .name {
      margin-bottom: -6px;
      font-size: 14px;
      font-weight: 700;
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
  /** The part's own heading already says 付款方式: no visible name above the choices. */
  readonly hideLegend = input(false);

  /** 轉帳 as a signal: the control changes without this component's inputs changing. */
  protected readonly transferOn = toSignal(
    toObservable(this.transfer).pipe(switchMap((c) => c.valueChanges.pipe(startWith(c.value)))),
    { initialValue: false },
  );
}
