import {
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  effect,
  inject,
  signal,
  viewChild,
} from '@angular/core';
import { DOCUMENT } from '@angular/common';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { ActivatedRoute, Router, RouterLink } from '@angular/router';
import { combineLatest } from 'rxjs';

import { LifecycleStatus } from '../../core/api/gen/buygo/v1/common_pb';
import {
  OrderItemStatus,
  PaymentTiming,
  type Order,
  type OwnedBundle,
} from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { AuthService } from '../../core/auth/auth.service';
import { GroupBuyCart } from '../../core/groupbuy/cart';
import { formatTwd } from '../../core/groupbuy/money-format';
import { GroupBuyService } from '../../core/groupbuy/groupbuy.service';
import { contactInit } from '../../core/groupbuy/order-draft';
import { orderErrorMessage } from '../../core/groupbuy/order-error';
import { UiAlert } from '../../shared/ui/alert/alert';
import { UiButton } from '../../shared/ui/button/button';
import { UiChip } from '../../shared/ui/chip/chip';
import { UiCopy } from '../../shared/ui/copy/copy';
import { UiColumns } from '../../shared/ui/columns/columns';
import { UiConfirmDialog } from '../../shared/ui/dialog/confirm-dialog';
import { UiDialog } from '../../shared/ui/dialog/dialog.service';
import { UiIcon } from '../../shared/ui/icon/icon';
import { UiRoute } from '../../shared/ui/route/route';
import { UiPair, UiSheet } from '../../shared/ui/sheet/sheet';
import { UiSkeleton } from '../../shared/ui/skeleton/skeleton';
import { UiEmpty, UiLoadError, UiNotFound } from '../../shared/ui/state-card/state-card';
import { UiSummary, UiSummaryLine } from '../../shared/ui/summary/summary';
import { UiTag } from '../../shared/ui/tag/tag';
import { UiToastService } from '../../shared/ui/toast/toast.service';
import { SETTLE_REREAD_MS } from './bundle';
import { confirmCancelBundle, type CancelledBundle } from './cancel-bundle-dialog';
import { confirmCancelOrder } from './cancel-order-dialog';
import { inSubItemOrder } from '../../core/groupbuy/sub-item-order';
import { UiKeptTextComponent } from '../../shared/ui/kept-text/kept-text';
import { MyBundleComponent } from './my-bundle';
import { platformLabel } from './checkout';
import { OrganizerContactsComponent } from './organizer-contacts';
import {
  amountRows,
  balance,
  choosesLater,
  headerTags,
  itemCount,
  itemRows,
  lockedNote,
  orderAlerts,
  paymentRows,
  pickupChangeable,
  pickupView,
  routeStops,
  storeToFill,
  type ItemRow,
} from './my-order';
import { MyPaymentsComponent } from './my-payments';
import { OrderStepComponent } from './order-step';
import { acceptedMethods } from './payment-form';
import { paymentProgress } from './payment-progress';
import { PickupChoiceComponent } from './pickup-choice';
import { ReduceProposedDialog, type ReduceProposedData } from './reduce-proposed-dialog';
import { externalLink, isOpen } from './shop';
import { GroupBuyShop } from './shop.store';
import { pageSubject } from '../../core/layout/page-title';
import { PageArrival } from '../../core/layout/page-arrival';
import { QrDialogComponent } from '../event/checkin-qr/checkin-qr-dialog';
import { pickupQrData } from '../pickup/pickup-view';

/**
 * /g/:id/order: the member's order in one
 * group buy. Message bands at the top (choose the pickup, fill in the store
 * system, what is due, a changed payment timing); then two columns from
 * 900px: where the goods are (the route, the items per spec with their
 * statuses) and the pickup and contact at the left, the amounts and payment
 * records as the server sent them at the right. 修改訂單 / 取消訂單 show as
 * can_edit_items and can_cancel allow. `?pickup=choose` swaps in the pickup choice.
 */
@Component({
  selector: 'app-my-order-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    RouterLink,
    MyBundleComponent,
    UiKeptTextComponent,
    MyPaymentsComponent,
    OrderStepComponent,
    OrganizerContactsComponent,
    PickupChoiceComponent,
    UiAlert,
    UiButton,
    UiChip,
    UiColumns,
    UiIcon,
    UiPair,
    UiCopy,
    UiRoute,
    UiSheet,
    UiSkeleton,
    UiSummary,
    UiSummaryLine,
    UiEmpty,
    UiLoadError,
    UiNotFound,
    UiTag,
  ],
  templateUrl: './my-order-page.component.html',
  styleUrl: './my-order-page.component.css',
})
export class MyOrderPageComponent {
  private readonly route = inject(ActivatedRoute);
  private readonly router = inject(Router);
  private readonly groupBuys = inject(GroupBuyService);
  private readonly dialogs = inject(UiDialog);
  private readonly toast = inject(UiToastService);
  private readonly arrival = inject(PageArrival);
  private readonly cart = inject(GroupBuyCart);
  private readonly auth = inject(AuthService);
  private readonly origin = inject(DOCUMENT).location.origin;
  protected readonly shop = inject(GroupBuyShop);

  protected readonly id = signal('');
  protected readonly ready = signal(false);
  private readonly asked = signal(false);
  protected readonly choosing = computed(() => this.asked() && !this.archived());
  protected readonly choice = viewChild(PickupChoiceComponent);
  /** The action whose RPC is running, and the reason it failed. */
  protected readonly busy = signal('');
  protected readonly failure = signal<{ action: string; text: string } | null>(null);

  protected readonly gb = this.shop.groupBuy;
  protected readonly order = this.shop.order;
  protected readonly products = this.shop.products;

  protected readonly tags = computed(() => {
    const gb = this.gb();
    const order = this.order();
    return gb && order ? headerTags(gb, order) : [];
  });
  protected readonly alerts = computed(() => {
    const order = this.order();
    return order ? orderAlerts(order, this.archived()) : [];
  });
  /** An archived group buy is read only, except for payments (GB-06). */
  private readonly archived = computed(
    () => this.gb()?.effectiveStatus === LifecycleStatus.ARCHIVED,
  );
  /** Two columns once there is an order to show; the cards that stand in for it stay narrow. */
  protected readonly wide = computed(
    () =>
      !this.choosing() &&
      !this.shop.notFound() &&
      !this.shop.loadFailed() &&
      !(this.ready() && !this.order()),
  );
  /** The domestic numbers the organizers recorded for this order, oldest first. */
  protected readonly trackingNumbers = computed(() => this.order()?.trackingNumbers ?? []);
  /** What the pieces of a bundle the member owns are listed under: that bundle's own sheet. */
  protected readonly rows = computed(() => {
    const order = this.order();
    const owned = new Set(order?.bundles.map((b) => b.bundleId));
    return inSubItemOrder(
      itemRows((order?.items ?? []).filter((i) => !owned.has(i.bundleId))),
      this.products(),
    );
  });
  protected readonly bundles = computed(() => this.order()?.bundles ?? []);
  protected readonly orderOpen = computed(() => {
    const gb = this.gb();
    return !!gb && isOpen(gb, new Date());
  });
  /** What the settlement will add to what is payable now. */
  protected readonly fallNote = computed(() => {
    const total = this.order()?.bundlesFallTotal ?? 0n;
    return total > 0n ? `照現在的認領，截止時會再加 ${formatTwd(total)}` : '';
  });
  protected readonly stops = computed(() => routeStops(this.order()?.items ?? []));
  protected readonly count = computed(() => itemCount(this.order()?.items ?? []));
  protected readonly amounts = computed(() => {
    const order = this.order();
    return order ? amountRows(order) : [];
  });
  protected readonly balance = computed(() => {
    const order = this.order();
    return order ? balance(order) : null;
  });
  /** 出貨時才收款 and nothing is asked for yet. */
  protected readonly laterNote = computed(() => {
    const order = this.order();
    return (
      !!order &&
      !this.archived() &&
      order.paymentTiming === PaymentTiming.AT_DELIVERY &&
      (order.summary?.difference ?? 0n) > 0n &&
      !this.alerts().some((a) => a.kind === 'due' || a.kind === 'reported')
    );
  });
  protected readonly payments = computed(() =>
    paymentRows(this.order()?.payments ?? [], new Date()),
  );
  /** Everything owed is reported: another report is the exception. */
  protected readonly waiting = computed(() => paymentProgress(this.order()?.summary).waiting);
  protected readonly canPay = computed(() => {
    const gb = this.gb();
    return !!gb && acceptedMethods(gb).length > 0;
  });
  protected readonly transferNote = computed(() => {
    const p = this.gb()?.settings?.payment;
    return p?.transferEnabled ? p.transferInstructions.trim() : '';
  });
  protected readonly pickup = computed(() => {
    const gb = this.gb();
    const order = this.order();
    return gb && order ? pickupView(gb, order) : null;
  });
  /** 選取貨方式 / 修改: shown for a group buy that chooses later, or to change one. */
  protected readonly pickupAction = computed(() => {
    const gb = this.gb();
    const order = this.order();
    if (!gb || !order || this.archived()) return '';
    if (!order.pickup) return choosesLater(gb) || order.needsPickupChoice ? '選取貨方式' : '';
    return pickupChangeable(order) ? '修改' : '';
  });
  /** 取貨 QR: the order carries its code, and the group buy is not archived. */
  protected readonly canShowPickupQr = computed(
    () => !!this.order()?.pickupCode && !this.archived(),
  );
  protected readonly storeLink = computed(() => {
    const order = this.order();
    return order ? externalLink(storeToFill(order)) : undefined;
  });
  protected readonly contact = computed(() => {
    const c = this.order()?.contact;
    return c ? `${platformLabel(c.platform)} · ${c.handle}` : '';
  });
  protected readonly locked = computed(() => {
    const gb = this.gb();
    const order = this.order();
    return gb && order ? lockedNote(gb, order) : '';
  });

  private settleTimer: ReturnType<typeof setTimeout> | undefined;
  private rereadAfterDeadline = false;

  constructor() {
    pageSubject(() => this.shop.groupBuy()?.settings?.title);
    // Between the deadline and the settlement: look once more in a minute.
    effect(() => {
      const unsettled = !this.orderOpen() && this.bundles().some((b) => !b.settled);
      if (!unsettled || this.rereadAfterDeadline) return;
      this.rereadAfterDeadline = true;
      this.settleTimer = setTimeout(() => void this.shop.load(this.id()), SETTLE_REREAD_MS);
    });
    inject(DestroyRef).onDestroy(() => clearTimeout(this.settleTimer));
    combineLatest([this.route.paramMap, this.route.queryParamMap])
      .pipe(takeUntilDestroyed())
      .subscribe(([params, query]) => {
        this.asked.set(query.get('pickup') === 'choose');
        const id = params.get('id') ?? '';
        if (id !== this.id()) {
          this.id.set(id);
          void this.load();
        }
      });
  }

  protected async load(): Promise<void> {
    this.ready.set(false);
    await this.shop.load(this.id());
    if (this.gb()?.id === this.id()) this.ready.set(true);
  }

  protected choosePickup(): void {
    void this.router.navigate([], { relativeTo: this.route, queryParams: { pickup: 'choose' } });
  }

  protected pickupSaved(order: Order): void {
    this.shop.setOrder(order);
    this.toast.show('已儲存取貨方式');
    void this.router.navigate([], { relativeTo: this.route, queryParams: {}, replaceUrl: true });
    this.arrival.arrive();
  }

  /** 我已填好: tells the organizer the store system is filled in (PK-05). */
  protected async reportStoreDone(): Promise<void> {
    const order = this.order();
    if (!order || this.busy()) return;
    this.busy.set('store');
    this.failure.set(null);
    try {
      this.shop.setOrder(await this.groupBuys.updateMyPickup(order.id, undefined, true));
      this.toast.show('已告訴主辦人填好了');
    } catch (err) {
      this.failure.set({ action: 'store', text: orderErrorMessage(err) });
    } finally {
      this.busy.set('');
    }
  }

  protected showPickupQr(): void {
    const order = this.order();
    if (!order?.pickupCode || this.dialogs.isOpen) return;
    const data = pickupQrData(this.origin, order, this.gb()?.settings?.title);
    if (!data.name) data.name = this.auth.user()?.displayName ?? '';
    this.dialogs.open(QrDialogComponent, { data });
  }

  protected deletePayment(paymentId: string): void {
    this.dialogs
      .open(UiConfirmDialog, {
        data: {
          title: '刪除這筆付款紀錄？',
          body: '刪除後主辦人就看不到這筆回報，不能復原；之後可以再回報一筆。',
          action: '刪除',
          run: async () => {
            try {
              this.shop.setOrder(await this.groupBuys.deleteMyPayment(paymentId));
            } catch (err) {
              throw new Error(orderErrorMessage(err), { cause: err });
            }
          },
        },
      })
      .closed.subscribe((done) => {
        if (done) this.toast.show('已刪除付款紀錄');
      });
  }

  /**
   * A proposed product can only go down (PX-16): asks for the new quantity,
   * says it cannot be raised again, and saves that one line.
   */
  protected reduceProposed(row: ItemRow): void {
    const order = this.order();
    if (!order || !row.proposed) return;
    let cancelled = false;
    const data: ReduceProposedData = {
      name: row.name,
      quantity: row.proposed.live,
      locked: row.proposed.locked,
      // Its steps take a pickup choice and a notice agreement (PK-03, OR-07).
      groupBuyLink: ['/g', this.id()],
      // Down to 0 with nothing else on it, the order goes (OR-13), unless its
      // member owns a bundle (BD-22).
      lastOnOrder:
        order.bundles.length === 0 &&
        order.items.every((i) => i.specId === row.specId && i.status !== OrderItemStatus.FAILED),
      save: async (quantity) => {
        try {
          const res = await this.groupBuys.saveMyOrder({
            groupBuyId: order.groupBuyId,
            items: [{ specId: row.specId, quantity }],
            contact: contactInit({
              platform: order.contact?.platform ?? 0,
              handle: order.contact?.handle ?? '',
              note: order.contact?.note ?? '',
            }),
          });
          cancelled = res.cancelled;
          this.shop.setOrder(res.order);
        } catch (err) {
          throw new Error(orderErrorMessage(err), { cause: err });
        }
      },
    };
    this.dialogs
      .open(ReduceProposedDialog, { data, sheetOnPhone: true })
      .closed.subscribe((done) => {
        if (!done) return;
        if (!cancelled) {
          this.toast.show('已減少數量');
          return;
        }
        this.cart.clear();
        this.toast.show('已取消訂單');
        void this.router.navigate(['/g', this.id()]);
      });
  }

  /** Gives up a bundle nobody else claims from; the order goes with its last line. */
  protected cancelBundle(owned: OwnedBundle): void {
    const order = this.order();
    if (!order || this.dialogs.isOpen) return;
    let result: CancelledBundle | undefined;
    confirmCancelBundle(
      this.dialogs,
      this.groupBuys,
      order,
      owned,
      (r) => (result = r),
      () => void this.shop.load(this.id()),
    ).subscribe(() => {
      if (!result) return;
      if (result.cancelled) {
        this.shop.setOrder(undefined);
        this.cart.clear();
        this.toast.show('已取消這一套與訂單');
        void this.router.navigate(['/g', this.id()]);
        return;
      }
      this.shop.setOrder(result.order);
      this.toast.show('已取消這一套');
    });
  }

  protected cancelOrder(): void {
    const order = this.order();
    if (!order) return;
    confirmCancelOrder(this.dialogs, this.groupBuys, order.id).subscribe((done) => {
      if (!done) return;
      this.shop.setOrder(undefined);
      this.cart.clear();
      this.toast.show('已取消訂單');
      void this.router.navigate(['/g', this.id()]);
    });
  }
}
