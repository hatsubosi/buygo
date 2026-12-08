import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { FormControl, FormGroup, ReactiveFormsModule } from '@angular/forms';

import {
  PickupInfoMode,
  PickupType,
  type PickupOption,
} from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { UiField, UiInput } from '../../shared/ui/field/field';
import { PICKUP_LABELS, STORE_BRANDS, feeLabel, type PickupField } from './checkout';

/** The pickup controls a form passes in; it may hold other controls too. */
export interface PickupControls {
  type: FormControl<PickupType>;
  storeBrand: FormControl<string>;
  storeName: FormControl<string>;
  recipientName: FormControl<string>;
  recipientPhone: FormControl<string>;
  address: FormControl<string>;
}

/** The pickup controls, empty. */
export function pickupControls(): PickupControls {
  return {
    type: new FormControl<PickupType>(PickupType.UNSPECIFIED, { nonNullable: true }),
    storeBrand: new FormControl('', { nonNullable: true }),
    storeName: new FormControl('', { nonNullable: true }),
    recipientName: new FormControl('', { nonNullable: true }),
    recipientPhone: new FormControl('', { nonNullable: true }),
    address: new FormControl('', { nonNullable: true }),
  };
}

/**
 * Choosing the pickup (canvases Checkout and PickupLater): the offered
 * options, each with the organizer's note and its fee (PK-08), then the
 * fields the chosen type needs (PK-02). A store pickup filled in the
 * convenience-store system shows the projected `[storeExternal]` content
 * instead of fields (PK-05). Errors come from the page, which decides when
 * they show; `left` says a field was left.
 */
@Component({
  selector: 'app-pickup-fields',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ReactiveFormsModule, UiField, UiInput],
  template: `
    <ng-container [formGroup]="group()">
      <fieldset class="options" data-field="type" tabindex="-1">
        <legend class="h2">取貨方式</legend>
        @for (option of options(); track option.type) {
          <label class="option" [class.option--on]="type() === option.type">
            <input
              type="radio"
              formControlName="type"
              [value]="option.type"
              (blur)="left.emit('type')"
            />
            <span class="option__text">
              <span class="option__name">{{ label(option.type) }}</span>
              @if (option.note) {
                <span class="option__note">{{ option.note }}</span>
              }
            </span>
            <span class="option__fee">{{ fee(option) }}</span>
          </label>
        }
        @if (errorOf()('type'); as e) {
          <span class="error" role="alert">{{ e }}</span>
        }
      </fieldset>

      @switch (type()) {
        @case (Type.STORE) {
          @if (external()) {
            <ng-content select="[storeExternal]" />
          } @else {
            <section class="card">
              <h2 class="h2">店到店的收件資料</h2>
              <div class="row">
                <ui-field label="超商" [error]="errorOf()('storeBrand')">
                  <select
                    uiInput
                    formControlName="storeBrand"
                    data-field="storeBrand"
                    (blur)="left.emit('storeBrand')"
                  >
                    <option value="">請選擇</option>
                    @for (b of brands; track b) {
                      <option [value]="b">{{ b }}</option>
                    }
                  </select>
                </ui-field>
                <ui-field label="門市名稱" [error]="errorOf()('storeName')">
                  <input
                    uiInput
                    type="text"
                    formControlName="storeName"
                    data-field="storeName"
                    autocomplete="off"
                    (blur)="left.emit('storeName')"
                  />
                </ui-field>
              </div>
              <ui-field label="收件人姓名（要和證件相同）" [error]="errorOf()('recipientName')">
                <input
                  uiInput
                  type="text"
                  formControlName="recipientName"
                  data-field="recipientName"
                  autocomplete="name"
                  (blur)="left.emit('recipientName')"
                />
              </ui-field>
              <ui-field label="手機" [error]="errorOf()('recipientPhone')">
                <input
                  uiInput
                  type="tel"
                  formControlName="recipientPhone"
                  data-field="recipientPhone"
                  autocomplete="tel"
                  (blur)="left.emit('recipientPhone')"
                />
              </ui-field>
            </section>
          }
        }
        @case (Type.HOME) {
          <section class="card">
            <h2 class="h2">宅配的收件資料</h2>
            <ui-field label="地址" [error]="errorOf()('address')">
              <input
                uiInput
                type="text"
                formControlName="address"
                data-field="address"
                autocomplete="street-address"
                (blur)="left.emit('address')"
              />
            </ui-field>
            <ui-field label="收件人姓名" [error]="errorOf()('recipientName')">
              <input
                uiInput
                type="text"
                formControlName="recipientName"
                data-field="recipientName"
                autocomplete="name"
                (blur)="left.emit('recipientName')"
              />
            </ui-field>
            <ui-field label="手機" [error]="errorOf()('recipientPhone')">
              <input
                uiInput
                type="tel"
                formControlName="recipientPhone"
                data-field="recipientPhone"
                autocomplete="tel"
                (blur)="left.emit('recipientPhone')"
              />
            </ui-field>
          </section>
        }
      }
    </ng-container>
  `,
  styleUrl: './pickup-fields.css',
})
export class PickupFieldsComponent {
  /** A form holding the PickupControls (and maybe more). */
  readonly group = input.required<FormGroup>();
  readonly options = input.required<readonly PickupOption[]>();
  /** The error to show under a field; empty for none. */
  readonly errorOf = input.required<(field: PickupField) => string>();
  readonly left = output<PickupField>();

  protected readonly brands = STORE_BRANDS;
  protected readonly Type = PickupType;

  protected type(): PickupType {
    return (this.group().get('type')?.value as PickupType | undefined) ?? PickupType.UNSPECIFIED;
  }

  protected external(): boolean {
    const type = this.type();
    const option = this.options().find((o) => o.type === type);
    return option?.type === PickupType.STORE && option.infoMode === PickupInfoMode.EXTERNAL_LINK;
  }

  protected label(type: PickupType): string {
    return PICKUP_LABELS[type] ?? '';
  }

  protected fee(option: PickupOption): string {
    return feeLabel(option.fee);
  }
}
