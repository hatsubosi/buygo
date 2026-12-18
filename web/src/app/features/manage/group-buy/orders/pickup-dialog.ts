import { DIALOG_DATA } from '@angular/cdk/dialog';
import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { FormControl, FormGroup, ReactiveFormsModule } from '@angular/forms';
import {
  type GroupBuy,
  type Order,
  PickupType,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { EMPTY_PICKUP, pickupInit, type PickupDraft } from '../../../../core/groupbuy/order-draft';
import {
  HTTPS_LINK_MESSAGE,
  MAX_LINK_CHARS,
  isHttpsLink,
} from '../../../../shared/utils/https-link';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiDialogCancel, UiDialogFrame } from '../../../../shared/ui/dialog/dialog-frame';
import { UiDialogRef } from '../../../../shared/ui/dialog/dialog.service';
import { UiField, UiInput } from '../../../../shared/ui/field/field';
import {
  isExternalStore,
  optionOf,
  pickupErrors,
  type PickupField,
} from '../../../groupbuy/checkout';
import { PickupFieldsComponent, pickupControls } from '../../../groupbuy/pickup-fields';

export interface PickupChange {
  pickup: ReturnType<typeof pickupInit>;
  /** Only for a store pickup through the convenience-store system; '' clears it. */
  externalUrl?: string;
}

export interface PickupDialogData {
  groupBuy: GroupBuy;
  order: Order;
  /** Rejects with an Error whose message is the sentence to show. */
  run: (change: PickupChange) => Promise<void>;
}

function draftOf(order: Order): PickupDraft {
  const p = order.pickup;
  if (!p || p.type === PickupType.UNSPECIFIED) return EMPTY_PICKUP;
  return {
    type: p.type,
    storeBrand: p.storeBrand,
    storeName: p.storeName,
    recipientName: p.recipientName,
    recipientPhone: p.recipientPhone,
    address: p.address,
  };
}

/**
 * 改取貨方式 (SetOrderPickup): the member's pickup fields, each option with
 * its note. A store pickup through the convenience-store system has no
 * recipient fields, only this member's own link (optional; empty clears it).
 */
@Component({
  selector: 'app-pickup-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    ReactiveFormsModule,
    PickupFieldsComponent,
    UiButton,
    UiDialogCancel,
    UiDialogFrame,
    UiField,
    UiInput,
  ],
  template: `
    <ui-dialog-frame title="改取貨方式" [error]="error()">
      <app-pickup-fields
        [group]="form"
        [options]="options()"
        [errorOf]="errorOf"
        (left)="leave($event)"
      >
        <div storeExternal>
          <ui-field
            label="個別的超商連結"
            optional
            hint="只給這位成員用；留空就用團購的連結"
            [error]="urlError()"
          >
            <input uiInput type="url" [formControl]="url" data-testid="pickup-url" />
          </ui-field>
        </div>
      </app-pickup-fields>
      <p class="note">運費會依新的取貨方式重算。</p>
      <ng-container uiDialogFooter>
        <button uiButton="secondary" type="button" uiDialogCancel>取消</button>
        <button
          uiButton="primary"
          type="button"
          [submitting]="ref.submitting()"
          (click)="confirm()"
        >
          改取貨方式
        </button>
      </ng-container>
    </ui-dialog-frame>
  `,
  styles: `
    .note {
      margin: 12px 0 0;
      color: var(--text-muted);
      font-size: 13px;
    }
  `,
})
export class PickupDialogComponent {
  protected readonly ref = inject<UiDialogRef<boolean>>(UiDialogRef);
  protected readonly data = inject<PickupDialogData>(DIALOG_DATA);

  protected readonly form = new FormGroup(pickupControls());
  private readonly value = toSignal(this.form.valueChanges, {
    initialValue: this.form.getRawValue(),
  });
  /** Prefilled only when the order has its own link, not the group buy's. */
  protected readonly url = new FormControl(this.ownLink(), { nonNullable: true });
  private readonly touched = signal<ReadonlySet<PickupField>>(new Set());
  private readonly submitted = signal(false);
  protected readonly error = signal('');
  protected readonly urlError = signal('');

  protected readonly options = computed(() => this.data.groupBuy.settings?.pickupOptions ?? []);
  private readonly draft = computed<PickupDraft>(() => ({
    ...this.form.getRawValue(),
    ...this.value(),
  }));
  private readonly errors = computed(() => pickupErrors(this.data.groupBuy, this.draft()));
  protected readonly errorOf = (field: PickupField): string =>
    this.submitted() || this.touched().has(field) ? (this.errors()[field] ?? '') : '';

  constructor() {
    this.form.setValue(draftOf(this.data.order));
  }

  private ownLink(): string {
    const order = this.data.order;
    const group = optionOf(this.data.groupBuy, PickupType.STORE)?.externalUrl ?? '';
    return order.pickupExternalUrl && order.pickupExternalUrl !== group
      ? order.pickupExternalUrl
      : '';
  }

  protected leave(field: PickupField): void {
    this.touched.update((s) => new Set(s).add(field));
  }

  protected async confirm(): Promise<void> {
    if (this.ref.submitting()) return;
    this.submitted.set(true);
    if (Object.keys(this.errors()).length > 0) return;
    const external = isExternalStore(optionOf(this.data.groupBuy, this.draft().type));
    const url = this.url.value.trim();
    if (external && url && !isHttpsLink(url)) {
      this.urlError.set(
        [...url].length > MAX_LINK_CHARS ? `連結最多 ${MAX_LINK_CHARS} 字` : HTTPS_LINK_MESSAGE,
      );
      return;
    }
    this.urlError.set('');
    this.error.set('');
    this.ref.submitting.set(true);
    try {
      await this.data.run({
        pickup: pickupInit(this.draft(), external),
        externalUrl: external ? url : undefined,
      });
      this.ref.submitting.set(false);
      this.ref.close(true);
    } catch (err) {
      this.ref.submitting.set(false);
      this.error.set(err instanceof Error ? err.message : '操作失敗，請再試一次');
    }
  }
}
