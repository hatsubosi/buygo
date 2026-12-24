import { Injectable, inject, signal } from '@angular/core';
import type { DescMessage, MessageInitShape } from '@bufbuild/protobuf';
import { createClient, type Transport } from '@connectrpc/connect';

import {
  GroupBuyService as GroupBuyServiceDef,
  type AddCostRequestSchema,
  type AddOrderAdjustmentRequestSchema,
  type AddOrderPaymentRequestSchema,
  type AddTrackingNumberRequestSchema,
  type AdvanceBundlesRequestSchema,
  type AdjustOrderRequestSchema,
  type AdvanceStatusRequestSchema,
  type ChangeBundleOwnerRequestSchema,
  type Cost,
  type CostInputSchema,
  type FailSpecItemsRequestSchema,
  type GroupBuy,
  type FailBundleRequestSchema,
  type ListGroupBuyOrdersRequestSchema,
  type MoveBundleItemRequestSchema,
  type OpenBundleRequestSchema,
  type PreviewBundleChangeRequestSchema,
  type PreviewAdvanceRequestSchema,
  type SetOrderPickupRequestSchema,
} from '../api/gen/buygo/v1/groupbuy_pb';
import { readAllPages } from '../api/read-all-pages';
import { TransportToken } from '../providers/transport.token';
import type { FrameFailure } from '../../shared/utils/frame-failure';
import { isNotFound } from '../../shared/utils/rpc-error';

/** What a request takes, as `create()` would: plain fields, nested messages as objects. */
type Init<S extends DescMessage> = MessageInitShape<S>;

/**
 * Group-buy management data for the group-buy management screens (frontend.md「資料層」):
 * read-only signals for the frame every management page shares, plus one
 * thin wrapper per manager RPC. Pages hold the answers they read.
 */
@Injectable({ providedIn: 'root' })
export class ManagerService {
  private transport = inject(TransportToken) as Transport;
  protected client = createClient(GroupBuyServiceDef, this.transport);

  private readonly shown = signal<GroupBuy | null>(null);
  private readonly pending = signal<number | null>(null);
  /** The group buy the management frame shows; null until read or when unreadable. */
  readonly groupBuy = this.shown.asReadonly();
  /** Pending payment records of that group buy (GetSpecSummary); null when unknown. */
  readonly pendingPaymentCount = this.pending.asReadonly();

  private readonly proposals = signal<number | null>(null);
  /** Proposals of that group buy waiting for review (GetSpecSummary); null when unknown. */
  readonly pendingProposalCount = this.proposals.asReadonly();

  private readonly unread = signal<FrameFailure>('');
  /** Why the frame has no group buy: 'failed' (read again may help) or 'missing'. */
  readonly frameFailure = this.unread.asReadonly();

  /** Drops the answer of a read that a newer one has replaced. */
  private generation = 0;

  /**
   * Reads what the frame shows for the group buy: the group buy itself and
   * the pending payment count. A group buy the caller cannot manage, or one
   * that cannot be read, leaves the frame without it and sets `frameFailure`
   * (the page says why).
   * The count is optional: when only it fails, the frame shows no number.
   */
  async openGroupBuy(id: string): Promise<void> {
    const generation = ++this.generation;
    if (this.shown()?.id !== id) {
      this.shown.set(null);
      this.pending.set(null);
      this.proposals.set(null);
    }
    this.unread.set('');
    const [gb, summary] = await Promise.allSettled([
      this.client.getGroupBuy({ id }),
      this.client.getSpecSummary({ groupBuyId: id }),
    ]);
    if (generation !== this.generation) return;
    const groupBuy = gb.status === 'fulfilled' ? gb.value.groupBuy : undefined;
    this.shown.set(groupBuy?.canManage ? groupBuy : null);
    this.pending.set(
      groupBuy?.canManage && summary.status === 'fulfilled'
        ? summary.value.pendingPaymentCount
        : null,
    );
    this.proposals.set(
      groupBuy?.canManage && summary.status === 'fulfilled'
        ? summary.value.pendingProposalCount
        : null,
    );
    if (gb.status === 'rejected' && !isNotFound(gb.reason)) this.unread.set('failed');
    else if (!groupBuy?.canManage) this.unread.set('missing');
  }

  /** A page reads again after a failure: so does the frame, if it failed too. */
  reopenFrame(id: string): void {
    if (this.unread() === 'failed') void this.openGroupBuy(id);
  }

  /** A page read or saved the group buy: the frame shows it from now on. */
  showGroupBuy(gb: GroupBuy): void {
    if (this.shown() && this.shown()?.id !== gb.id) return;
    this.shown.set(gb);
  }

  /** Reads the pending payment count again, after a payment was confirmed or rejected. */
  async refreshPendingPayments(groupBuyId: string): Promise<void> {
    const generation = this.generation;
    const res = await this.client.getSpecSummary({ groupBuyId });
    if (generation !== this.generation || this.shown()?.id !== groupBuyId) return;
    this.pending.set(res.pendingPaymentCount);
  }

  /** Reads the number waiting for review again, after a proposal was decided. */
  async refreshPendingProposals(groupBuyId: string): Promise<void> {
    const generation = this.generation;
    const res = await this.client.getSpecSummary({ groupBuyId });
    if (generation !== this.generation || this.shown()?.id !== groupBuyId) return;
    this.proposals.set(res.pendingProposalCount);
  }

  /** Forgets the frame (leaving management, or sign-out). */
  closeGroupBuy(): void {
    this.generation++;
    this.shown.set(null);
    this.pending.set(null);
    this.proposals.set(null);
    this.unread.set('');
  }

  // --- Arrival progress: A-7, A-18. ---

  getSpecSummary(groupBuyId: string) {
    return this.client.getSpecSummary({ groupBuyId });
  }

  previewAdvance(req: Init<typeof PreviewAdvanceRequestSchema>) {
    return this.client.previewAdvance(req);
  }

  advanceStatus(req: Init<typeof AdvanceStatusRequestSchema>) {
    return this.client.advanceStatus(req);
  }

  failSpecItems(req: Init<typeof FailSpecItemsRequestSchema>) {
    return this.client.failSpecItems(req);
  }

  // --- Bundles, managed as a whole (A-23). ---

  openBundle(req: Init<typeof OpenBundleRequestSchema>) {
    return this.client.openBundle(req);
  }

  changeBundleOwner(req: Init<typeof ChangeBundleOwnerRequestSchema>) {
    return this.client.changeBundleOwner(req);
  }

  previewBundleChange(req: Init<typeof PreviewBundleChangeRequestSchema>) {
    return this.client.previewBundleChange(req);
  }

  moveBundleItem(req: Init<typeof MoveBundleItemRequestSchema>) {
    return this.client.moveBundleItem(req);
  }

  advanceBundles(req: Init<typeof AdvanceBundlesRequestSchema>) {
    return this.client.advanceBundles(req);
  }

  failBundle(req: Init<typeof FailBundleRequestSchema>) {
    return this.client.failBundle(req);
  }

  // --- Orders: A-8, A-8b. ---

  listGroupBuyOrders(req: Init<typeof ListGroupBuyOrdersRequestSchema>) {
    return this.client.listGroupBuyOrders(req);
  }

  getOrder(orderId: string) {
    return this.client.getOrder({ orderId });
  }

  adjustOrder(req: Init<typeof AdjustOrderRequestSchema>) {
    return this.client.adjustOrder(req);
  }

  setOrderPickup(req: Init<typeof SetOrderPickupRequestSchema>) {
    return this.client.setOrderPickup(req);
  }

  failOrderItem(orderItemId: string, quantity?: number) {
    return this.client.failOrderItem({ orderItemId, quantity });
  }

  markOrderDelivered(orderId: string, orderItemIds: string[]) {
    return this.client.markOrderDelivered({ orderId, orderItemIds });
  }

  addOrderAdjustment(req: Init<typeof AddOrderAdjustmentRequestSchema>) {
    return this.client.addOrderAdjustment(req);
  }

  updateOrderAdjustment(adjustmentId: string, label: string, amount: bigint) {
    return this.client.updateOrderAdjustment({ adjustmentId, label, amount });
  }

  deleteOrderAdjustment(adjustmentId: string) {
    return this.client.deleteOrderAdjustment({ adjustmentId });
  }

  // --- Tracking numbers: each answers with the whole list of its group buy or order. ---

  addTrackingNumber(req: Init<typeof AddTrackingNumberRequestSchema>) {
    return this.client.addTrackingNumber(req);
  }

  updateTrackingNumber(trackingNumberId: string, number: string, note: string) {
    return this.client.updateTrackingNumber({ trackingNumberId, number, note });
  }

  deleteTrackingNumber(trackingNumberId: string) {
    return this.client.deleteTrackingNumber({ trackingNumberId });
  }

  // --- Payments: A-6. ---

  addOrderPayment(req: Init<typeof AddOrderPaymentRequestSchema>) {
    return this.client.addOrderPayment(req);
  }

  /** Records a letter for everyone with something left to pay; returns how many. */
  async remindUnpaid(groupBuyId: string): Promise<number> {
    return (await this.client.remindUnpaidGroupBuy({ groupBuyId })).recipientCount;
  }

  /** `expectedAmount` is the amount the manager saw (PY-07). */
  confirmPayment(paymentId: string, expectedAmount: bigint) {
    return this.client.confirmPayment({ paymentId, expectedAmount });
  }

  rejectPayment(paymentId: string, reason: string) {
    return this.client.rejectPayment({ paymentId, reason });
  }

  // --- Costs, re-pricing and profit: A-9, A-10, A-11. ---

  /** Every cost of the group buy, read page by page (PG-01). */
  async listCosts(groupBuyId: string): Promise<{ costs: Cost[] }> {
    const costs = await readAllPages(async (page) => {
      const res = await this.client.listCosts({ groupBuyId, page });
      return { rows: res.costs, total: res.pageInfo?.total };
    });
    return { costs };
  }

  addCost(req: Init<typeof AddCostRequestSchema>) {
    return this.client.addCost(req);
  }

  updateCost(costId: string, cost: Init<typeof CostInputSchema>) {
    return this.client.updateCost({ costId, cost });
  }

  deleteCost(costId: string) {
    return this.client.deleteCost({ costId });
  }

  previewCostShare(costId: string) {
    return this.client.previewCostShare({ costId });
  }

  confirmCostShare(costId: string) {
    return this.client.confirmCostShare({ costId });
  }

  unconfirmCostShare(costId: string) {
    return this.client.unconfirmCostShare({ costId });
  }

  repriceOrders(groupBuyId: string, dryRun: boolean) {
    return this.client.repriceOrders({ groupBuyId, dryRun });
  }

  getProfitSummary(groupBuyId: string) {
    return this.client.getProfitSummary({ groupBuyId });
  }
}
