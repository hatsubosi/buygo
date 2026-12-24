import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  computed,
  inject,
  input,
  type OnInit,
  output,
  signal,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { FormControl, FormGroup, ReactiveFormsModule } from '@angular/forms';

import { PickupType, type GroupBuy, type Order } from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { GroupBuyService } from '../../core/groupbuy/groupbuy.service';
import { pickupInit, type PickupDraft } from '../../core/groupbuy/order-draft';
import { orderErrorMessage } from '../../core/groupbuy/order-error';
import { UiAlert } from '../../shared/ui/alert/alert';
import { UiButton } from '../../shared/ui/button/button';
import { UiChoice } from '../../shared/ui/choice/choice';
import { UiIcon } from '../../shared/ui/icon/icon';
import { UiSheet } from '../../shared/ui/sheet/sheet';
import { UiTag } from '../../shared/ui/tag/tag';
import {
  defaultPickup,
  isExternalStore,
  optionOf,
  pickupErrors,
  type PickupField,
} from './checkout';
import { arrivedCount, itemRows, onTheWayCount } from './my-order';
import { PickupFieldsComponent, pickupControls } from './pickup-fields';
import { externalLink } from './shop';

const FIELD_ORDER: PickupField[] = [
  'type',
  'storeBrand',
  'storeName',
  'address',
  'recipientName',
  'recipientPhone',
];

function draftOf(order: Order): PickupDraft | undefined {
  const p = order.pickup;
  if (!p || p.type === PickupType.UNSPECIFIED) return undefined;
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
 * Choosing the pickup on the order page: for a group
 * buy that chooses after arrival, also before it (PK-04), and to change it
 * (PK-06). The options carry the organizer's notes; a store pickup through
 * the convenience-store system links there and takes 我已填好 (PK-05).
 * Saves with UpdateMyPickup and hands back the order the server answered.
 */
import { UiKeptTextComponent } from '../../shared/ui/kept-text/kept-text';
@Component({
  selector: 'app-pickup-choice',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    UiKeptTextComponent,
    ReactiveFormsModule,
    PickupFieldsComponent,
    UiAlert,
    UiButton,
    UiChoice,
    UiIcon,
    UiSheet,
    UiTag,
  ],
  template: `
    <ui-alert [tone]="arrived() > 0 ? 'warn' : 'info'">
      <strong>{{ order().pickup ? '修改取貨方式' : '請選擇取貨方式' }}</strong>
      @if (arrived() > 0) {
        你有 {{ arrived() }} 件商品已到國內，選好之後主辦人才能出貨。
      } @else {
        先選好，貨到國內後主辦人就能直接出貨；出貨前都還可以改。
      }
    </ui-alert>

    <form class="form" [formGroup]="form" (ngSubmit)="save()" novalidate>
      <app-pickup-fields
        [group]="form"
        [options]="options()"
        [errorOf]="errorOf"
        (left)="leave($event)"
      >
        <ui-sheet storeExternal heading="店到店：到超商系統填寫" padded>
          <ol class="how">
            <li>點下面的按鈕，會另開分頁到超商的系統。</li>
            <li>在那邊選門市、填收件人並完成下單。</li>
            <li>回到這一頁，勾選「我已填好」。</li>
          </ol>
          @if (link(); as l) {
            <a uiButton="secondary" class="out" [href]="l.href" target="_blank" rel="noopener">
              前往超商系統填寫 <ui-icon name="external" />
            </a>
            <span class="hint center">會另開 {{ l.domain }}</span>
          } @else {
            <p class="hint">主辦人還沒放上超商系統的連結，放上後這裡會出現。</p>
          }
          <ui-choice class="done">
            <input type="checkbox" [formControl]="externalDone" />
            <span class="done__text">
              我已在超商系統填好
              <span class="hint">勾選後主辦人會看到，才會寄出。</span>
            </span>
          </ui-choice>
        </ui-sheet>
      </app-pickup-fields>

      <ui-sheet [heading]="arrived() > 0 ? '已到國內的商品' : '訂購的商品'">
        <ul class="items">
          @for (row of rows(); track row.specId + (row.bundleId ?? '')) {
            <li>
              <span class="name"><ui-kept-text [text]="row.name + ' ×' + row.quantity" /></span>
              <span class="tags">
                @for (t of row.tags; track t.label) {
                  <ui-tag [tone]="t.tone">{{ t.label }}</ui-tag>
                }
              </span>
            </li>
          }
        </ul>
        @if (arrived() > 0 && onTheWay() > 0) {
          <p class="hint after">
            還在路上的那 {{ onTheWay() }} 件到了之後會一起用這種取貨方式寄出；出貨前都還可以改。
          </p>
        }
      </ui-sheet>
    </form>
  `,
  styleUrl: './pickup-choice.css',
})
export class PickupChoiceComponent implements OnInit {
  private readonly groupBuys = inject(GroupBuyService);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);

  readonly groupBuy = input.required<GroupBuy>();
  readonly order = input.required<Order>();
  /** The order as saved. */
  readonly saved = output<Order>();

  protected readonly form = new FormGroup(pickupControls());
  protected readonly externalDone = new FormControl(false, { nonNullable: true });
  private readonly value = toSignal(this.form.valueChanges, {
    initialValue: this.form.getRawValue(),
  });
  private readonly touched = signal<ReadonlySet<PickupField>>(new Set());
  private readonly submitted = signal(false);
  /** For the page's bar, which holds 儲存取貨方式. */
  readonly saving = signal(false);
  readonly failure = signal('');

  protected readonly options = computed(() => this.groupBuy().settings?.pickupOptions ?? []);
  protected readonly rows = computed(() => itemRows(this.order().items));
  protected readonly arrived = computed(() => arrivedCount(this.order().items));
  protected readonly onTheWay = computed(() => onTheWayCount(this.order().items));
  private readonly draft = computed<PickupDraft>(() => ({
    ...this.form.getRawValue(),
    ...this.value(),
  }));
  private readonly external = computed(() =>
    isExternalStore(optionOf(this.groupBuy(), this.draft().type)),
  );
  /** The convenience-store link: this order's, else the group buy's. */
  protected readonly link = computed(() =>
    externalLink(
      this.order().pickupExternalUrl ||
        optionOf(this.groupBuy(), PickupType.STORE)?.externalUrl ||
        '',
    ),
  );
  private readonly errors = computed(() => pickupErrors(this.groupBuy(), this.draft()));

  protected readonly errorOf = (field: PickupField): string =>
    this.submitted() || this.touched().has(field) ? (this.errors()[field] ?? '') : '';

  /** Starts from the order's pickup, else the only option there is. */
  ngOnInit(): void {
    const order = this.order();
    const start = draftOf(order) ?? defaultPickup(this.groupBuy(), undefined, []);
    this.form.setValue(start);
    this.externalDone.setValue(!!order.pickupExternalDoneAt);
    if (!this.link() || order.pickupExternalDoneAt) this.externalDone.disable();
  }

  protected leave(field: PickupField): void {
    this.touched.update((s) => new Set(s).add(field));
  }

  async save(): Promise<void> {
    if (this.saving()) return;
    this.submitted.set(true);
    this.failure.set('');
    const first = FIELD_ORDER.find((f) => this.errors()[f]);
    if (first) {
      setTimeout(() => {
        this.host.nativeElement.querySelector<HTMLElement>(`[data-field="${first}"]`)?.focus();
      });
      return;
    }
    this.saving.set(true);
    try {
      const external = this.external();
      const order = await this.groupBuys.updateMyPickup(
        this.order().id,
        pickupInit(this.draft(), external),
        external && this.externalDone.value && !this.order().pickupExternalDoneAt,
      );
      this.saved.emit(order);
    } catch (err) {
      this.failure.set(orderErrorMessage(err));
    } finally {
      this.saving.set(false);
    }
  }
}
