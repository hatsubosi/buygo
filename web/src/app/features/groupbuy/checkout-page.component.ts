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
import { ActivatedRoute, Router, RouterLink } from '@angular/router';

import { ContactPlatform } from '../../core/api/gen/buygo/v1/common_pb';
import { PickupType, PricingMode, type Order } from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { AuthService } from '../../core/auth/auth.service';
import { GroupBuyCart, PROXY_FEE_APART } from '../../core/groupbuy/cart';
import { GroupBuyService } from '../../core/groupbuy/groupbuy.service';
import { formatTwd, groupDigits } from '../../core/groupbuy/money-format';
import { OrderDraft, type ContactDraft, type PickupDraft } from '../../core/groupbuy/order-draft';
import { UiButton } from '../../shared/ui/button/button';
import { UiColumns } from '../../shared/ui/columns/columns';
import { UiContactFields } from '../../shared/ui/contact-fields/contact-fields';
import { UiSheet } from '../../shared/ui/sheet/sheet';
import { UiSkeleton } from '../../shared/ui/skeleton/skeleton';
import { UiLoadError, UiNotFound } from '../../shared/ui/state-card/state-card';
import { UiSummary, UiSummaryLine } from '../../shared/ui/summary/summary';
import {
  CONTACT_PLATFORMS,
  PICKUP_LABELS,
  contactErrors,
  defaultContact,
  defaultPickup,
  needsNotice,
  pickupAtOrder,
  pickupErrors,
  shippingEstimate,
  type ContactField,
  type PickupField,
} from './checkout';
import { OrderStepComponent } from './order-step';
import { PickupFieldsComponent } from './pickup-fields';
import { lineAmount, summaryLines, type SummaryLine } from './shop';
import { GroupBuyShop } from './shop.store';
import { pageSubject } from '../../core/layout/page-title';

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
 * /g/:id/checkout: the pickup (fields by type, each
 * option with the organizer's note) and how the organizer reaches the
 * member. Nothing is sent here: the draft goes on to the confirm page.
 * A group buy that chooses the pickup after arrival shows only the contact.
 */
@Component({
  selector: 'app-checkout-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    ReactiveFormsModule,
    RouterLink,
    OrderStepComponent,
    UiButton,
    UiColumns,
    UiContactFields,
    UiSheet,
    UiSkeleton,
    UiSummary,
    UiSummaryLine,
    UiLoadError,
    UiNotFound,
    PickupFieldsComponent,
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
  protected readonly withNotice = signal<boolean | null>(null);
  protected readonly platforms = CONTACT_PLATFORMS;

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
  /** The shipping is in the total: the pickup is asked for here and chosen. */
  protected readonly withShipping = computed(
    () => this.atOrder() && this.pickup().type !== PickupType.UNSPECIFIED,
  );
  /** The phone's bar: 4 件，自取免運，估計 / 2 件，運費選取貨方式後計算 */
  protected readonly breakdown = computed(() => `${this.shippingWords()}${this.feeWords()}`);
  private readonly shippingWords = computed(() => {
    const count = `${this.cart.count()} 件`;
    if (!this.atOrder()) return `${count}，估計，運費選好取貨方式後加上`;
    if (!this.withShipping()) return `${count}，運費選取貨方式後計算`;
    const fee = this.shipping();
    const shipping = fee > 0n ? `運費 ${groupDigits(fee.toString())}` : '免運';
    return `${count}，${PICKUP_LABELS[this.pickup().type] ?? ''}${shipping}，估計`;
  });
  /** What the phone's bar says of the proxy fee, when the order has one. */
  private readonly feeWords = computed(() => {
    if (this.cart.proxyFeeApart()) return '，代購費另計';
    const fee = this.cart.savedProxyFee();
    if (fee === 0n) return '';
    return this.withShipping() ? '，含代購費' : `，代購費 ${groupDigits(fee.toString())} 另加`;
  });
  /** The side column's sheet: what was chosen, the shipping, what it adds up to. */
  protected readonly heading = computed(() => `你選了 ${this.cart.count()} 件`);
  protected readonly lines = computed(() => [
    ...summaryLines(
      this.shop.products(),
      this.cart.quantities(),
      this.cart.vip(),
      this.cart.order(),
    ),
    ...this.cart.bundleLines(),
    ...this.cart.proposedLines(),
  ]);
  /** 運費（自取）once a pickup is chosen here. */
  protected readonly shippingLabel = computed(() =>
    this.withShipping() ? `運費（${PICKUP_LABELS[this.pickup().type] ?? ''}）` : '運費',
  );
  protected readonly shippingText = computed(() => {
    if (!this.atOrder()) return '選好取貨方式後加上';
    return this.withShipping() ? groupDigits(this.shipping().toString()) : '選取貨方式後計算';
  });
  protected readonly sumLabel = computed(() => {
    if (!this.withShipping()) return '商品小計（估計）';
    return this.cart.proxyFeeApart() ? '應付金額（估計，未含代購費）' : '應付金額（估計）';
  });
  protected readonly total = computed(() => {
    // A subtotal of goods carries no fee; what is payable does (design 9.2).
    const fee = this.withShipping() ? this.cart.savedProxyFee() : 0n;
    return formatTwd(this.cart.estimate() + this.shipping() + fee);
  });
  protected readonly feeApart = PROXY_FEE_APART;

  constructor() {
    pageSubject(() => this.shop.groupBuy()?.settings?.title);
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

  protected readonly errorOf = (field: Field): string => this.error(field);

  protected amountOf(line: SummaryLine): string {
    const mode = this.shop.groupBuy()?.settings?.pricingMode;
    return lineAmount(line, mode === PricingMode.WHOLE_ORDER);
  }

  protected digits(amount: bigint): string {
    return groupDigits(amount.toString());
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
