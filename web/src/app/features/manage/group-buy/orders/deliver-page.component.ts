import {
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  inject,
  signal,
} from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { Code, ConnectError } from '@connectrpc/connect';
import { LifecycleStatus } from '../../../../core/api/gen/buygo/v1/common_pb';
import {
  type Order,
  OrderFilter,
  PricingMode,
  type TrackingNumber,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { formatTwd } from '../../../../core/groupbuy/money-format';
import { orderErrorMessage } from '../../../../core/groupbuy/order-error';
import { PageArrival } from '../../../../core/layout/page-arrival';
import { ManagerService } from '../../../../core/manager/manager.service';
import { UiBottomBar } from '../../../../shared/ui/bottom-bar/bottom-bar';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiChoice } from '../../../../shared/ui/choice/choice';
import { UiColumns } from '../../../../shared/ui/columns/columns';
import { UiDialog } from '../../../../shared/ui/dialog/dialog.service';
import { UiDue, type UiDueFigure } from '../../../../shared/ui/due/due';
import { UiFact, UiFacts } from '../../../../shared/ui/facts/facts';
import { UiIcon } from '../../../../shared/ui/icon/icon';
import { UiPage, UiPageHeader } from '../../../../shared/ui/page/page';
import { UiKeptTextComponent } from '../../../../shared/ui/kept-text/kept-text';
import { UiSheet } from '../../../../shared/ui/sheet/sheet';
import { UiSkeleton } from '../../../../shared/ui/skeleton/skeleton';
import { UiLoadError, UiNotFound } from '../../../../shared/ui/state-card/state-card';
import { UiTag } from '../../../../shared/ui/tag/tag';
import { UiToastService } from '../../../../shared/ui/toast/toast.service';
import { loadErrorReason } from '../../../../shared/utils/rpc-error';
import { platformLabel } from '../../../groupbuy/checkout';
import { arrivedCount, ITEM_STATUS } from '../../../groupbuy/my-order';
import { groupBuyIdOf } from '../progress/group-buy-id';
import {
  defaultSelection,
  deliverRows,
  nextLine,
  nextOrder,
  pickupDetail,
  recipientText,
  selectedIds,
  tickedPieces,
  withoutOverseas,
} from './deliver-view';
import { TrackingNumbersComponent, type TrackingTarget } from '../tracking/tracking-numbers';
import { paymentCard, type PendingRecord } from '../payments/payments-view';
import { paymentCell } from './order-view';
import {
  PaymentDecisionDialogComponent,
  type PaymentDecisionData,
} from './payment-decision-dialog';
import { RecordPaymentDialogComponent, type RecordPaymentData } from './record-payment-dialog';

/** Orders read per page while looking for the next person; the server caps it at 100. */
const LIST_PAGE = 100;

/** What the page says after a delivery, and who comes next. */
interface Delivered {
  name: string;
  pieces: number;
  next?: { id: string; name: string; pieces: number };
  /** The list was read and nobody else has anything to give. */
  nobodyLeft: boolean;
}

/**
 * /manage/g/:id/orders/:orderId/deliver:
 * hand one person their items. Items in Taiwan start ticked; 海外交付 lets
 * the manager tick items that are still overseas too. After a delivery the page
 * says so and offers the next person with something to give, or the list.
 */
@Component({
  selector: 'app-deliver-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    UiKeptTextComponent,
    RouterLink,
    UiBottomBar,
    UiButton,
    UiChoice,
    UiColumns,
    UiDue,
    UiFact,
    UiFacts,
    UiIcon,
    UiLoadError,
    UiNotFound,
    UiPage,
    UiPageHeader,
    TrackingNumbersComponent,
    UiSheet,
    UiSkeleton,
    UiTag,
  ],
  templateUrl: './deliver-page.component.html',
  styleUrl: './deliver-page.component.css',
})
export class DeliverPageComponent {
  private readonly manager = inject(ManagerService);
  private readonly dialog = inject(UiDialog);
  private readonly toast = inject(UiToastService);
  private readonly arrival = inject(PageArrival);
  private readonly route = inject(ActivatedRoute);

  protected readonly id = groupBuyIdOf(this.route);

  protected readonly loading = signal(true);
  protected readonly loadFailed = signal<{ reason: string } | null>(null);
  protected readonly notFound = signal(false);
  /** No such group buy: the head's 「我經營的」 is the only way back. */
  protected readonly groupMissing = computed(() => this.manager.frameFailure() === 'missing');
  protected readonly order = signal<Order | null>(null);
  /** 海外交付: never saved, off again for the next person and after a reload. */
  protected readonly overseas = signal(false);
  protected readonly selected = signal<ReadonlySet<string>>(new Set());
  protected readonly submitting = signal(false);
  /** This person is done: the page stays to say so until the manager goes on. */
  protected readonly delivered = signal<Delivered | null>(null);
  protected readonly error = signal('');
  /** Everyone with something in Taiwan, oldest first; null until read. */
  private readonly deliverable = signal<readonly Order[] | null>(null);

  protected readonly archived = computed(
    () => this.manager.groupBuy()?.effectiveStatus === LifecycleStatus.ARCHIVED,
  );
  private readonly showPrice = computed(
    () => this.manager.groupBuy()?.settings?.pricingMode !== PricingMode.WHOLE_ORDER,
  );
  protected readonly name = computed(() => this.order()?.user?.displayName ?? '');
  /** 「交給小明」, and 「已出貨給小明」 once it is done; nothing while the order is read. */
  protected readonly heading = computed(() => {
    const d = this.delivered();
    if (d) return `已出貨給${d.name}`;
    return this.order() ? `交給${this.name()}` : null;
  });
  protected readonly pickup = computed(() => pickupDetail(this.order()));
  protected readonly pickupNote = computed(() => this.order()?.pickupNote ?? '');
  protected readonly recipient = computed(() => recipientText(this.order()));
  protected readonly contact = computed(() => {
    const c = this.order()?.contact;
    return c ? `${platformLabel(c.platform)}・${c.handle}` : '';
  });
  protected readonly contactNote = computed(() => this.order()?.contact?.note ?? '');
  protected readonly payment = computed(() => {
    const o = this.order();
    if (!o) return null;
    const cell = paymentCell(o);
    return { ...cell, text: cell.amount ? `${cell.label}・${cell.amount}` : cell.label };
  });
  /** Payment IDs decided here: they keep their rows (已確認, 已退回) until the page is left. */
  private readonly decided = signal<ReadonlySet<string>>(new Set());
  /**
   * Reports waiting for the organizer, decided here without leaving the page (PY-07).
   * A decided one keeps its row with no button, so a second click hits nothing.
   */
  protected readonly records = computed(() => {
    const o = this.order();
    return o ? paymentCard(o, this.decided()).records : [];
  });
  protected readonly waiting = computed(() => this.records().some((r) => !r.done));
  /** The payment ID with a ConfirmPayment in flight, and why the last one failed. */
  protected readonly confirming = signal('');
  protected readonly paymentError = signal('');
  /** 應補, only when the person still owes something. */
  protected readonly due = computed(() => {
    const diff = this.order()?.summary?.difference ?? 0n;
    return diff > 0n ? formatTwd(diff) : '';
  });
  protected readonly dueFigures = computed((): UiDueFigure[] | null => {
    const amount = this.due();
    return amount ? [{ label: `應補（向${this.name()}收）`, value: amount }] : null;
  });

  protected readonly trackingNumbers = computed(() => this.order()?.trackingNumbers ?? []);
  protected readonly trackingTarget = computed<TrackingTarget>(() => ({
    case: 'orderId',
    value: this.order()?.id ?? '',
  }));

  protected readonly rows = computed(() =>
    deliverRows(this.order(), this.overseas()).map((r) => ({
      ...r,
      name: r.item.specName ? `${r.item.productName}・${r.item.specName}` : r.item.productName,
      status: ITEM_STATUS[r.item.status],
      price:
        this.showPrice() && r.item.unitPrice !== undefined
          ? formatTwd(r.item.unitPrice * BigInt(r.item.quantity))
          : '',
      ticked: r.checkable && this.selected().has(r.item.id),
    })),
  );
  /** What can be handed over now, each with a box to tick. */
  protected readonly ready = computed(() => this.rows().filter((r) => r.checkable));
  /** What is not in Taiwan yet: listed under the others, with no box. */
  protected readonly notHere = computed(() => this.rows().filter((r) => !r.checkable));
  protected readonly notHerePieces = computed(() =>
    this.notHere().reduce((n, r) => n + r.item.quantity, 0),
  );
  /** Something is not in Taiwan yet: only then is 海外交付 worth asking about. */
  protected readonly hasOverseas = computed(() =>
    deliverRows(this.order(), false).some((r) => !r.checkable),
  );
  protected readonly pieces = computed(() =>
    tickedPieces(this.order(), this.selected(), this.overseas()),
  );
  protected readonly next = computed(() => {
    const list = this.deliverable();
    const o = this.order();
    return list && o ? nextLine(nextOrder(list, o)) : '';
  });

  private generation = 0;
  private orderId = '';

  constructor() {
    this.route.paramMap.pipe(takeUntilDestroyed(inject(DestroyRef))).subscribe((params) => {
      void this.load(params.get('orderId') ?? '');
    });
  }

  /** Reads the order (and the people after it) and starts the page from it. */
  async load(orderId = this.orderId): Promise<void> {
    this.orderId = orderId;
    const generation = ++this.generation;
    this.loading.set(true);
    this.loadFailed.set(null);
    this.manager.reopenFrame(this.id);
    this.notFound.set(false);
    this.error.set('');
    this.confirming.set('');
    this.paymentError.set('');
    this.decided.set(new Set());
    this.order.set(null);
    this.delivered.set(null);
    this.deliverable.set(null);
    this.overseas.set(false);
    this.selected.set(new Set());
    try {
      const res = await this.manager.getOrder(orderId);
      if (generation !== this.generation) return;
      this.order.set(res.order ?? null);
      this.selected.set(defaultSelection(res.order ?? null));
      this.notFound.set(!res.order);
    } catch (err) {
      if (generation !== this.generation) return;
      if (err instanceof ConnectError && err.code === Code.NotFound) this.notFound.set(true);
      else this.loadFailed.set({ reason: loadErrorReason(err) });
    } finally {
      if (generation === this.generation) this.loading.set(false);
    }
    if (generation === this.generation && this.order()) {
      // The preview is a nicety: when it fails, the delivery still works.
      const list = await this.readDeliverable().catch(() => null);
      if (generation === this.generation) this.deliverable.set(list);
    }
  }

  /** The numbers after a change, for the order they were recorded on (the page may have moved on). */
  protected takeTrackingNumbers(list: TrackingNumber[]): void {
    this.order.update((o) => (o ? { ...o, trackingNumbers: list } : o));
  }

  protected setOverseas(on: boolean): void {
    if (this.archived() || this.submitting()) return;
    this.overseas.set(on);
    // Turning it off again unticks what only 海外交付 allowed.
    if (!on) this.selected.update((s) => withoutOverseas(this.order(), s));
  }

  protected toggleOverseas(): void {
    this.setOverseas(!this.overseas());
  }

  protected tick(itemId: string, on: boolean): void {
    this.selected.update((s) => {
      const next = new Set(s);
      if (on) next.add(itemId);
      else next.delete(itemId);
      return next;
    });
  }

  /** 確認: one click, with the amount on screen as expected_amount (as on 付款). */
  protected async confirmPayment(record: PendingRecord): Promise<void> {
    if (this.confirming() || record.done) return;
    const orderId = this.orderId;
    this.paymentError.set('');
    this.confirming.set(record.id);
    try {
      const res = await this.manager.confirmPayment(record.id, record.amount);
      this.takeOrder(orderId, res.order, record.id);
      this.toast.show(`已確認 ${record.amountText}`);
    } catch (err) {
      if (orderId === this.orderId) this.paymentError.set(orderErrorMessage(err));
      void this.reread(orderId);
    } finally {
      if (this.confirming() === record.id) this.confirming.set('');
    }
  }

  /** 退回: asks for an optional reason first. */
  protected rejectPayment(record: PendingRecord): void {
    if (this.confirming() || record.done) return;
    const orderId = this.orderId;
    this.paymentError.set('');
    const data: PaymentDecisionData = {
      mode: 'reject',
      payment: record.summary,
      run: async (reason) => {
        try {
          const res = await this.manager.rejectPayment(record.id, reason);
          this.takeOrder(orderId, res.order, record.id);
        } catch (err) {
          void this.reread(orderId);
          throw new Error(orderErrorMessage(err), { cause: err });
        }
      },
    };
    this.dialog.open(PaymentDecisionDialogComponent, { data, sheetOnPhone: true });
  }

  /** The order after a payment decision; the ticks stay as they are. */
  private takeOrder(orderId: string, order: Order | undefined, decided = ''): void {
    if (orderId !== this.orderId) return;
    if (decided) this.decided.update((s) => new Set(s).add(decided));
    if (order) this.order.set(order);
    void this.manager.refreshPendingPayments(this.id).catch(() => undefined);
  }

  /** After a failed decision: the order as it is now (the member may have changed it). */
  private async reread(orderId: string): Promise<void> {
    try {
      this.takeOrder(orderId, (await this.manager.getOrder(orderId)).order);
    } catch {
      // The message already shown stays.
    }
  }

  protected openRecordPayment(): void {
    const gb = this.manager.groupBuy();
    const order = this.order();
    if (!gb || !order) return;
    const data: RecordPaymentData = {
      groupBuy: gb,
      order,
      now: () => new Date(),
      run: async (p) => {
        try {
          const res = await this.manager.addOrderPayment({
            orderId: order.id,
            payment: {
              method: p.method,
              accountLast5: p.accountLast5 ?? '',
              amount: p.amount,
              paidAt: { seconds: BigInt(Math.floor(p.paidAt.getTime() / 1000)), nanos: 0 },
            },
          });
          if (res.order) this.order.set(res.order);
        } catch (err) {
          throw new Error(orderErrorMessage(err), { cause: err });
        }
      },
    };
    this.dialog.open(RecordPaymentDialogComponent, { data, sheetOnPhone: true });
  }

  protected async submit(): Promise<void> {
    const order = this.order();
    if (!order || this.submitting() || this.archived()) return;
    // An empty list means "every item in Taiwan" to the server: never send it.
    const ids = selectedIds(order, this.selected(), this.overseas());
    if (ids.length === 0) return;
    const pieces = this.pieces();
    this.error.set('');
    this.submitting.set(true);
    try {
      await this.manager.markOrderDelivered(order.id, ids);
    } catch (err) {
      this.error.set(
        err instanceof ConnectError && err.code === Code.FailedPrecondition && this.archived()
          ? '團購已封存，不能再修改'
          : orderErrorMessage(err),
      );
      this.submitting.set(false);
      return;
    }
    // Delivered: whatever happens to the next-person lookup, say so.
    let next: Order | undefined;
    let nobodyLeft = false;
    try {
      next = nextOrder(await this.readDeliverable(), order);
      nobodyLeft = !next;
    } catch {
      next = undefined;
    }
    this.submitting.set(false);
    if (order.id !== this.orderId) return;
    this.delivered.set({
      name: order.user?.displayName ?? '',
      pieces,
      nobodyLeft,
      next: next && {
        id: next.id,
        name: next.user?.displayName ?? '',
        pieces: arrivedCount(next.items),
      },
    });
    this.arrival.arrive();
  }

  /** Every order with something in Taiwan, all pages, oldest first. */
  private async readDeliverable(): Promise<Order[]> {
    const out: Order[] = [];
    for (let offset = 0; ; offset += LIST_PAGE) {
      const res = await this.manager.listGroupBuyOrders({
        groupBuyId: this.id,
        filter: OrderFilter.DELIVERABLE,
        query: '',
        page: { limit: LIST_PAGE, offset },
      });
      out.push(...res.orders);
      if (res.orders.length === 0 || offset + res.orders.length >= (res.pageInfo?.total ?? 0)) {
        return out;
      }
    }
  }
}
