import { NgTemplateOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';

import { OrderItemStatus, PricingMode } from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { GroupBuyCart, PROXY_FEE_APART, type PendingOpening } from '../../core/groupbuy/cart';
import { GroupBuyService } from '../../core/groupbuy/groupbuy.service';
import { formatTwd, groupDigits } from '../../core/groupbuy/money-format';
import { OrderDraft, contactInit, pickupInit } from '../../core/groupbuy/order-draft';
import {
  bundleErrorMessage,
  isConflict,
  orderErrorDetail,
  orderErrorMessage,
  refusesOpening,
} from '../../core/groupbuy/order-error';
import { UiAlert } from '../../shared/ui/alert/alert';
import { UiButton } from '../../shared/ui/button/button';
import { UiColumns } from '../../shared/ui/columns/columns';
import { UiPair, UiSheet } from '../../shared/ui/sheet/sheet';
import { UiSummary, UiSummaryLine } from '../../shared/ui/summary/summary';
import { UiDialog } from '../../shared/ui/dialog/dialog.service';
import { UiSkeleton } from '../../shared/ui/skeleton/skeleton';
import { UiLoadError, UiNotFound } from '../../shared/ui/state-card/state-card';
import { UiToastService } from '../../shared/ui/toast/toast.service';
import { formatDeadline } from '../../shared/utils/local-time';
import { confirmCancelOrder } from './cancel-order-dialog';
import {
  PICKUP_LABELS,
  isExternalStore,
  needsNotice,
  optionOf,
  paymentTimingNote,
  pickupAtOrder,
  pickupLine,
  platformLabel,
  recipientLine,
  shippingEstimate,
} from './checkout';
import { OrderStepComponent } from './order-step';
import {
  isOpen,
  lineAmount,
  lineName,
  openBundleCount,
  paymentTimingLabel,
  summaryLines,
  type SummaryLine,
} from './shop';
import { GroupBuyShop } from './shop.store';
import { pageSubject } from '../../core/layout/page-title';

/** Errors about one spec's quantity: the way out is to adjust it on the list. */
const QUANTITY_REASONS = ['QUANTITY_EXCEEDED', 'PER_PERSON_LIMIT', 'BELOW_LOCKED'];

/**
 * /g/:id/confirm: everything from the steps before, the
 * estimated amounts and the payment timing, then 送出訂單 (SaveMyOrder,
 * the only call of the three steps). A failure stays here with the reason
 * and keeps every input; a quantity error names the spec and offers
 * 回去調整. Success goes to /g/:id/order. With every quantity of an existing
 * order at zero the step is 取消訂單 instead, asked first (OR-13).
 */
@Component({
  selector: 'app-confirm-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    NgTemplateOutlet,
    RouterLink,
    OrderStepComponent,
    UiAlert,
    UiButton,
    UiColumns,
    UiPair,
    UiSheet,
    UiSkeleton,
    UiSummary,
    UiSummaryLine,
    UiLoadError,
    UiNotFound,
  ],
  templateUrl: './confirm-page.component.html',
  styleUrl: './confirm-page.component.css',
})
export class ConfirmPageComponent {
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly groupBuys = inject(GroupBuyService);
  private readonly dialogs = inject(UiDialog);
  private readonly toast = inject(UiToastService);
  protected readonly shop = inject(GroupBuyShop);
  protected readonly cart = inject(GroupBuyCart);
  protected readonly draft = inject(OrderDraft);

  protected readonly id = signal('');
  protected readonly ready = signal(false);
  protected readonly sending = signal(false);
  /** Why the order was not sent; `adjust` is where to go to change what was refused. */
  protected readonly failure = signal<{ text: string; adjust: string[] | null } | null>(null);
  /** A bundle of an earlier try turned out to be open; the rest was not sent. */
  protected readonly alreadyOpen = signal('');
  /** The order holds or is about to hold a bundle claim: those are changed on the product's page. */
  protected readonly withClaims = computed(() => this.cart.bundleLines().length > 0);

  protected readonly withNotice = computed(() => {
    const gb = this.shop.groupBuy();
    return gb ? needsNotice(gb, this.shop.order()) : null;
  });
  protected readonly open = computed(() => {
    const gb = this.shop.groupBuy();
    return !!gb && isOpen(gb, new Date());
  });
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
  protected readonly atOrder = computed(() => {
    const gb = this.shop.groupBuy();
    return !!gb && pickupAtOrder(gb);
  });
  protected readonly pickupText = computed(() => {
    const gb = this.shop.groupBuy();
    if (!gb) return '';
    return this.atOrder() ? pickupLine(gb, this.draft.pickup()) : '貨到國內後再選';
  });
  /** The organizer's note on the chosen option (PK-08). */
  protected readonly pickupNote = computed(() => {
    const gb = this.shop.groupBuy();
    return gb && this.atOrder() ? (optionOf(gb, this.draft.pickup().type)?.note ?? '') : '';
  });
  protected readonly recipient = computed(() => {
    const gb = this.shop.groupBuy();
    return gb && this.atOrder() ? recipientLine(gb, this.draft.pickup()) : '';
  });
  protected readonly contactText = computed(() => {
    const c = this.draft.contact();
    return `${platformLabel(c.platform)} · ${c.handle.trim()}`;
  });
  protected readonly shipping = computed(() => {
    const gb = this.shop.groupBuy();
    return gb ? shippingEstimate(gb, this.shop.order(), this.draft.pickup()) : 0n;
  });
  /** 運費（自取） */
  protected readonly shippingLabel = computed(
    () => `運費（${PICKUP_LABELS[this.draft.pickup().type] ?? ''}）`,
  );
  protected readonly goods = computed(() => groupDigits(this.cart.estimate().toString()));
  /** With the saved order's proxy fee while nothing in the cart changed (design 9.2). */
  protected readonly total = computed(
    () => this.cart.estimate() + this.shipping() + this.cart.savedProxyFee(),
  );
  protected readonly totalLabel = computed(() =>
    this.cart.proxyFeeApart() ? '應付金額（未含代購費）' : '應付金額',
  );
  protected readonly feeApart = PROXY_FEE_APART;
  protected readonly totalText = computed(() => formatTwd(this.total()));
  protected readonly timingLabel = computed(() =>
    paymentTimingLabel(this.shop.groupBuy()?.settings?.paymentTiming),
  );
  protected readonly timingNote = computed(() =>
    paymentTimingNote(
      this.shop.groupBuy()?.settings?.paymentTiming,
      this.total(),
      !!this.shop.order(),
    ),
  );
  /** 11/30（一）23:59 截止前都可以回來修改 */
  protected readonly editUntil = computed(() => {
    const ts = this.shop.groupBuy()?.settings?.deadline;
    if (!ts) return '截止前都可以回來修改';
    const at = formatDeadline(new Date(Number(ts.seconds) * 1000), new Date());
    return `${at} 截止前都可以回來修改`;
  });
  /** Nothing to save: no order yet and nothing chosen. */
  protected readonly empty = computed(() => !this.shop.order() && this.cart.count() === 0);

  /**
   * Every quantity of the order was taken away: saving would leave it without
   * a single item, which cancels it (OR-13). A failed item stays on the order,
   * as does an emptied order of a bundle's owner (BD-22).
   */
  protected readonly cancels = computed(() => {
    const order = this.shop.order();
    return (
      !!order &&
      this.cart.count() === 0 &&
      this.cart.changed() &&
      order.bundles.length === 0 &&
      order.items.every((i) => i.status !== OrderItemStatus.FAILED)
    );
  });

  constructor() {
    pageSubject(() => this.shop.groupBuy()?.settings?.title);
    this.route.paramMap.pipe(takeUntilDestroyed()).subscribe((params) => {
      this.id.set(params.get('id') ?? '');
      this.draft.use(this.id());
      void this.load();
    });
  }

  protected amountOf(line: SummaryLine): string {
    const mode = this.shop.groupBuy()?.settings?.pricingMode;
    return lineAmount(line, mode === PricingMode.WHOLE_ORDER);
  }

  protected digits(amount: bigint): string {
    return groupDigits(amount.toString());
  }

  protected async load(): Promise<void> {
    this.ready.set(false);
    await this.shop.load(this.id());
    const gb = this.shop.groupBuy();
    if (!gb || gb.id !== this.id()) return;
    // Arrived without the steps before (a reload empties the draft): go back to them.
    if (this.withNotice() && !this.draft.noticeAgreed()) {
      void this.router.navigate(['/g', this.id(), 'notice'], { replaceUrl: true });
      return;
    }
    if (!this.draft.filled()) {
      void this.router.navigate(['/g', this.id(), 'checkout'], { replaceUrl: true });
      return;
    }
    this.ready.set(true);
  }

  protected cancelOrder(): void {
    const order = this.shop.order();
    if (!order) return;
    confirmCancelOrder(this.dialogs, this.groupBuys, order.id).subscribe((done) => {
      if (!done) return;
      this.shop.setOrder(undefined);
      this.cart.clear();
      this.draft.clear();
      this.toast.show('已取消訂單');
      void this.router.navigate(['/g', this.id()]);
    });
  }

  protected async send(): Promise<void> {
    const gb = this.shop.groupBuy();
    if (!gb || this.sending()) return;
    this.failure.set(null);
    this.alreadyOpen.set('');
    this.sending.set(true);
    // From here until an answer the cart keeps them as sent, also if this page goes.
    const openings = this.cart.openings().map((o) => this.cart.sendOpening(o));
    try {
      const external = isExternalStore(optionOf(gb, this.draft.pickup().type));
      const res = await this.groupBuys.saveMyOrder({
        groupBuyId: gb.id,
        items: this.cart.desired(),
        ...(openings.length > 0 ? { openBundles: openings } : {}),
        contact: contactInit(this.draft.contact()),
        pickup: this.atOrder() ? pickupInit(this.draft.pickup(), external) : undefined,
        noticeAgreed: this.withNotice() ? this.draft.noticeAgreed() : undefined,
      });
      for (const o of openings) this.cart.openingOpened(o.productId, o.id);
      this.cart.clear();
      this.draft.clear();
      if (res.cancelled) {
        this.toast.show('已取消訂單');
        await this.router.navigate(['/g', gb.id]);
      } else {
        this.toast.show('已送出訂單');
        await this.router.navigate(['/g', gb.id, 'order']);
      }
    } catch (err) {
      for (const o of openings) this.cart.openingSettled(o.id, refusesOpening(err));
      const marks = openings.map((o) => this.cart.readMark(o.id));
      // What someone else took meanwhile leaves the list once it is read again.
      const read = this.ofBundle(err) && (await this.shop.load(gb.id));
      const mine = read && isConflict(err) ? this.takeOpened(openings, marks) : [];
      if (mine.length > 0) {
        this.toast.show('已開新的一套');
        this.alreadyOpen.set(
          `${mine.map((name) => `「${name}」`).join('')}新的一套已經開好了，「訂購內容」是現在的樣子。其他的修改還沒送出，請看過再按「送出訂單」。`,
        );
      } else {
        this.failure.set(this.describe(err, openings));
      }
    } finally {
      this.sending.set(false);
    }
  }

  /**
   * After a conflict and the read that followed it: the openings that are open
   * by now wait no more and show what the server holds; the others were not
   * stored. The product names of those that are the member's.
   */
  private takeOpened(
    openings: readonly PendingOpening[],
    marks: readonly (number | undefined)[],
  ): string[] {
    const products = this.shop.products();
    const owned = this.shop.order()?.bundles ?? [];
    const names: string[] = [];
    openings.forEach((o, i) => {
      const product = products.find((p) => p.id === o.productId);
      const mine = owned.some((b) => b.bundleId === o.id);
      if (mine) names.push(product?.name ?? '');
      if (mine || product?.bundle?.bundles.some((b) => b.id === o.id)) {
        this.cart.openingOpened(o.productId, o.id);
      } else {
        this.cart.openingAbsent(o.id, marks[i]);
      }
    });
    return names;
  }

  private ofBundle(err: unknown): boolean {
    const d = orderErrorDetail(err);
    return !!d && (!!d.bundleId || ['BUNDLE_LIMIT', 'BUNDLE_OWNER', 'CONFLICT'].includes(d.reason));
  }

  /** The reason to show; a quantity error names its spec and offers 回去調整. */
  private describe(
    err: unknown,
    openings: readonly PendingOpening[],
  ): { text: string; adjust: string[] | null } {
    const d = orderErrorDetail(err);
    const list = ['/g', this.id()];
    if (d && this.ofBundle(err)) {
      const products = this.shop.products();
      const named = products.find(
        (p) =>
          p.specs.some((s) => s.id === d.specId) ||
          p.bundle?.bundles.some((b) => b.id === d.bundleId),
      );
      // A full product is not named by the error: it is the opened one that is full now.
      const opened = openings.flatMap((o) => products.filter((p) => p.id === o.productId));
      const full = opened.find((p) => p.bundle && openBundleCount(p) >= p.bundle.maxBundles);
      const product = named ?? full ?? (opened.length === 1 ? opened[0] : undefined);
      const said = bundleErrorMessage(err, {
        piece: (specId) => product?.specs.find((s) => s.id === specId)?.name ?? '',
        number: (id) => product?.bundle?.bundles.find((b) => b.id === id)?.number,
        max: product?.bundle?.maxBundles,
      });
      // Every product with an opening may be the full one: say which.
      const text = d.reason === 'BUNDLE_LIMIT' && product ? `「${product.name}」${said}` : said;
      return { text, adjust: product ? [...list, 'p', product.id] : list };
    }
    const text = orderErrorMessage(err);
    if (d && QUANTITY_REASONS.includes(d.reason)) {
      const name = this.specName(d.specId);
      return { text: name ? `「${name}」${text}` : text, adjust: list };
    }
    return { text, adjust: null };
  }

  private specName(specId: string): string {
    for (const p of this.shop.products()) {
      const s = p.specs.find((x) => x.id === specId);
      if (s) return lineName(p, s);
    }
    return '';
  }
}
