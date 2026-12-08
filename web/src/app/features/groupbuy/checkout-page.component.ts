import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  computed,
  inject,
  signal,
} from '@angular/core';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
import { FormControl, FormGroup, ReactiveFormsModule } from '@angular/forms';
import { ActivatedRoute, Router } from '@angular/router';

import { ContactPlatform } from '../../core/api/gen/buygo/v1/common_pb';
import { PickupType, type Order } from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { AuthService } from '../../core/auth/auth.service';
import { GroupBuyCart } from '../../core/groupbuy/cart';
import { GroupBuyService } from '../../core/groupbuy/groupbuy.service';
import { formatTwd, groupDigits } from '../../core/groupbuy/money-format';
import { OrderDraft, type ContactDraft, type PickupDraft } from '../../core/groupbuy/order-draft';
import { UiButton } from '../../shared/ui/button/button';
import { UiField, UiInput } from '../../shared/ui/field/field';
import { UiSkeleton } from '../../shared/ui/skeleton/skeleton';
import { UiLoadError, UiNotFound } from '../../shared/ui/state-card/state-card';
import {
  CONTACT_PLATFORMS,
  PICKUP_LABELS,
  STORE_BRANDS,
  contactErrors,
  defaultContact,
  defaultPickup,
  feeLabel,
  isExternalStore,
  needsNotice,
  optionOf,
  pickupAtOrder,
  pickupErrors,
  shippingEstimate,
  type ContactField,
  type PickupField,
} from './checkout';
import { OrderStepComponent } from './order-step';
import { GroupBuyShop } from './shop.store';

type Field = PickupField | ContactField;

/** The order fields are checked and focused in. */
const FIELD_ORDER: Field[] = [
  'type',
  'storeBrand',
  'storeName',
  'address',
  'recipientName',
  'recipientPhone',
  'platform',
  'handle',
  'note',
];

/**
 * /g/:id/checkout (canvas Checkout): the pickup (fields by type, each
 * option with the organizer's note) and how the organizer reaches the
 * member. Nothing is sent here: the draft goes on to the confirm page.
 * A group buy that chooses the pickup after arrival shows only the contact.
 */
@Component({
  selector: 'app-checkout-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    ReactiveFormsModule,
    OrderStepComponent,
    UiButton,
    UiField,
    UiInput,
    UiSkeleton,
    UiLoadError,
    UiNotFound,
  ],
  templateUrl: './checkout-page.component.html',
  styleUrl: './checkout-page.component.css',
})
export class CheckoutPageComponent {
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly auth = inject(AuthService);
  private readonly groupBuys = inject(GroupBuyService);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  protected readonly shop = inject(GroupBuyShop);
  protected readonly cart = inject(GroupBuyCart);
  private readonly draft = inject(OrderDraft);

  protected readonly id = signal('');
  protected readonly ready = signal(false);
  protected readonly withNotice = signal(false);
  protected readonly platforms = CONTACT_PLATFORMS;
  protected readonly brands = STORE_BRANDS;
  protected readonly Type = PickupType;

  protected readonly form = new FormGroup({
    type: new FormControl<PickupType>(PickupType.UNSPECIFIED, { nonNullable: true }),
    storeBrand: new FormControl('', { nonNullable: true }),
    storeName: new FormControl('', { nonNullable: true }),
    recipientName: new FormControl('', { nonNullable: true }),
    recipientPhone: new FormControl('', { nonNullable: true }),
    address: new FormControl('', { nonNullable: true }),
    platform: new FormControl<ContactPlatform>(ContactPlatform.UNSPECIFIED, { nonNullable: true }),
    handle: new FormControl('', { nonNullable: true }),
    note: new FormControl('', { nonNullable: true }),
  });
  private readonly value = toSignal(this.form.valueChanges, {
    initialValue: this.form.getRawValue(),
  });

  /** Fields left once (errors show after leaving a field, or after 確認). */
  private readonly touched = signal<ReadonlySet<Field>>(new Set());
  private readonly submitted = signal(false);

  protected readonly options = computed(() => this.shop.groupBuy()?.settings?.pickupOptions ?? []);
  protected readonly atOrder = computed(() => {
    const gb = this.shop.groupBuy();
    return !!gb && pickupAtOrder(gb);
  });
  protected readonly external = computed(() => {
    const gb = this.shop.groupBuy();
    return !!gb && isExternalStore(optionOf(gb, this.value().type ?? PickupType.UNSPECIFIED));
  });
  private readonly pickup = computed<PickupDraft>(() => {
    const v = { ...this.form.getRawValue(), ...this.value() };
    return {
      type: v.type,
      storeBrand: v.storeBrand,
      storeName: v.storeName,
      recipientName: v.recipientName,
      recipientPhone: v.recipientPhone,
      address: v.address,
    };
  });
  private readonly contact = computed<ContactDraft>(() => {
    const v = { ...this.form.getRawValue(), ...this.value() };
    return { platform: v.platform, handle: v.handle, note: v.note };
  });
  private readonly errors = computed<Partial<Record<Field, string>>>(() => {
    const gb = this.shop.groupBuy();
    const pickup = gb && pickupAtOrder(gb) ? pickupErrors(gb, this.pickup()) : {};
    return { ...pickup, ...contactErrors(this.contact()) };
  });

  protected readonly shipping = computed(() => {
    const gb = this.shop.groupBuy();
    return gb ? shippingEstimate(gb, this.shop.order(), this.pickup()) : 0n;
  });
  /** 商品 1,240 + 運費 60 */
  protected readonly breakdown = computed(() => {
    const goods = groupDigits(this.cart.estimate().toString());
    return this.atOrder()
      ? `商品 ${goods} + 運費 ${groupDigits(this.shipping().toString())}（估計）`
      : `商品 ${goods}（估計），運費選好取貨方式後加上`;
  });
  protected readonly total = computed(() => formatTwd(this.cart.estimate() + this.shipping()));

  constructor() {
    this.route.paramMap.pipe(takeUntilDestroyed()).subscribe((params) => {
      this.id.set(params.get('id') ?? '');
      this.draft.use(this.id());
      void this.load();
    });
    this.form.valueChanges.pipe(takeUntilDestroyed()).subscribe(() => {
      if (this.ready()) this.draft.setDetails(this.pickup(), this.contact());
    });
  }

  protected async load(): Promise<void> {
    this.ready.set(false);
    await this.shop.load(this.id());
    const gb = this.shop.groupBuy();
    if (!gb || gb.id !== this.id()) return;
    const order = this.shop.order();
    this.withNotice.set(needsNotice(gb, order));
    if (this.withNotice() && !this.draft.noticeAgreed()) {
      void this.router.navigate(['/g', this.id(), 'notice'], { replaceUrl: true });
      return;
    }
    if (!this.draft.filled()) {
      const others = await this.otherOrders();
      this.draft.setDetails(
        defaultPickup(gb, order, others),
        defaultContact(order, this.auth.user(), others, gb.id),
      );
    }
    this.form.setValue({ ...this.draft.pickup(), ...this.draft.contact() });
    this.ready.set(true);
  }

  /** The member's other orders, for defaults; none when they cannot be read. */
  private async otherOrders(): Promise<Order[]> {
    try {
      return (await this.groupBuys.getMyOrders()).orders;
    } catch {
      return [];
    }
  }

  protected optionNote(type: PickupType): string {
    return this.options().find((o) => o.type === type)?.note ?? '';
  }

  protected label(type: PickupType): string {
    return PICKUP_LABELS[type] ?? '';
  }

  protected fee(type: PickupType): string {
    return feeLabel(this.options().find((o) => o.type === type)?.fee ?? 0n);
  }

  protected leave(field: Field): void {
    this.touched.update((s) => new Set(s).add(field));
  }

  /** The error under a field, once it was left or the form was sent. */
  protected error(field: Field): string {
    const shown = this.submitted() || this.touched().has(field);
    return shown ? (this.errors()[field] ?? '') : '';
  }

  protected next(): void {
    this.submitted.set(true);
    const first = FIELD_ORDER.find((f) => this.errors()[f]);
    if (first) {
      this.focus(first);
      return;
    }
    this.draft.setDetails(this.pickup(), this.contact());
    void this.router.navigate(['/g', this.id(), 'confirm']);
  }

  private focus(field: Field): void {
    // Wait for the error text to render so the field reads with it.
    setTimeout(() => {
      this.host.nativeElement.querySelector<HTMLElement>(`[data-field="${field}"]`)?.focus();
    });
  }
}
