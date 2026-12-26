import { Injectable, inject, signal } from '@angular/core';
import type { MessageInitShape } from '@bufbuild/protobuf';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { createClient, type Transport } from '@connectrpc/connect';

import type {
  ContactSchema,
  LifecycleStatus,
  PaymentMethod,
  UserRef,
} from '../api/gen/buygo/v1/common_pb';
import {
  GroupBuyService as ProjectServiceDef,
  type Bundle,
  type CreateManagerInviteResponse,
  type GetGroupBuyResponse,
  type GroupBuy,
  type GroupBuySettings,
  type ManagerGroupBuy,
  type Order,
  type PastBundle,
  type PickupSchema,
  type Product,
  type ProductInput,
  type Proposal,
  type ProposalInputSchema,
  type ProposalStatus,
  type AcceptProposalRequestSchema,
  type RateRoundingTemplate,
  type RoundingMethod,
  type SpecTemplate,
} from '../api/gen/buygo/v1/groupbuy_pb';
import { readAllPages } from '../api/read-all-pages';
import { TransportToken } from '../providers/transport.token';

/** Rows asked for per ListManagerGroupBuys request (the server's cap). */
export const MANAGER_PAGE_SIZE = 200;

/** Rows asked for per GetMyOrders request (the server's cap). */
export const MY_ORDERS_PAGE_SIZE = 200;

/** Rows asked for per ListMyProposals request (the server's default). */
export const MY_PROPOSALS_PAGE_SIZE = 50;

/** What a proposal says (ProposalInput). */
export type ProposalFields = MessageInitShape<typeof ProposalInputSchema>;

/** A page of the caller's proposals, and what proposing again need not ask (PX-04). */
export interface MyProposals {
  proposals: Proposal[];
  total: number;
  hasContact: boolean;
  noticeAgreed: boolean;
}

/** Contact and pickup as a SaveMyOrder or UpdateMyPickup request takes them. */
export type ContactInit = MessageInitShape<typeof ContactSchema>;
export type PickupInit = MessageInitShape<typeof PickupSchema>;

/** What a create or an update of a rate and rounding template sends; the rate stays a string. */
export interface RateTemplateWrite {
  name: string;
  sourceCurrency: string;
  exchangeRate: string;
  rounding: { method: RoundingMethod; digit: number };
}

/** What a create or an update of a spec template sends; the names keep their order. */
export interface SpecTemplateWrite {
  name: string;
  specNames: string[];
}

/** A payment the member reports or edits (PaymentInput, PY-05). */
export interface MyPayment {
  method: PaymentMethod;
  /** Five digits for a transfer; the server drops it for cash. */
  accountLast5?: string;
  /** TWD, greater than 0. */
  amount: bigint;
  paidAt: Date;
}

/** One SaveMyOrder call (A-3). `items` come from GroupBuyCart.desired(). */
export interface SaveMyOrderInput {
  groupBuyId: string;
  /** A bundle's piece names which bundle it is claimed in; the quantity is all the member claims there. */
  items: { specId: string; quantity: number; bundleId?: string }[];
  /** Bundles the member opens and owns with this save; the ID is the client's, so a retry opens nothing twice. */
  openBundles?: { id: string; productId: string; pieces: { specId: string; quantity: number }[] }[];
  contact: ContactInit;
  /** Required on the first save when the pickup timing is AT_ORDER. */
  pickup?: PickupInit;
  /** Required while the group buy has a notice the member has not agreed to. */
  noticeAgreed?: boolean;
}

/** How UpdateGroupBuyStatus treats the deadline when reopening (GB-04). */
export type ReopenDeadline = { newDeadline: Date } | { clearDeadline: true } | undefined;

/**
 * Group buy data for the screens: read-only signals plus methods. Each page
 * brings its wrappers with it: the manager's list, the settings page and the
 * products page.
 */
/** A VIP of a group buy; `deleted` has deleted their account and stays on the list (VP-07). */
export type ListedVip = UserRef & { deleted?: boolean };

@Injectable({ providedIn: 'root' })
export class GroupBuyService {
  private transport = inject(TransportToken) as Transport;
  protected client = createClient(ProjectServiceDef, this.transport);

  private readonly managerRows = signal<ManagerGroupBuy[]>([]);
  private readonly managerTotalCount = signal(0);
  /** Group buys the caller created or manages, newest first (ListManagerGroupBuys). */
  readonly managerGroupBuys = this.managerRows.asReadonly();
  /** How many there are in all; more than the loaded ones means 載入更多. */
  readonly managerTotal = this.managerTotalCount.asReadonly();

  /** Drops the answer of a request that a newer one has replaced. */
  private managerGeneration = 0;

  /**
   * Reads the list from the start. The old rows stay in the signal until the
   * new ones arrive; on failure they stay and the error is thrown.
   */
  async loadManagerGroupBuys(includeArchived: boolean): Promise<void> {
    const generation = ++this.managerGeneration;
    const res = await this.client.listManagerGroupBuys({
      page: { limit: MANAGER_PAGE_SIZE, offset: 0 },
      includeArchived,
    });
    if (generation !== this.managerGeneration) return;
    this.managerRows.set(res.groupBuys);
    this.managerTotalCount.set(res.pageInfo?.total ?? res.groupBuys.length);
  }

  /** Appends the next page of the list that was last read with `includeArchived`. */
  async loadMoreManagerGroupBuys(includeArchived: boolean): Promise<void> {
    const generation = this.managerGeneration;
    const res = await this.client.listManagerGroupBuys({
      page: { limit: MANAGER_PAGE_SIZE, offset: this.managerRows().length },
      includeArchived,
    });
    if (generation !== this.managerGeneration) return;
    this.managerRows.update((rows) => [...rows, ...res.groupBuys]);
    this.managerTotalCount.set(res.pageInfo?.total ?? this.managerRows().length);
  }

  /** Forgets the list (sign-out must not leave one user's list for the next). */
  clearManagerGroupBuys(): void {
    this.managerGeneration++;
    this.managerRows.set([]);
    this.managerTotalCount.set(0);
  }

  /** Every group buy, drafts and archived ones included, matching `query` by name (sysadmin, SA-02). */
  async listAllGroupBuys(
    query: string,
    limit: number,
    offset: number,
  ): Promise<{ groupBuys: GroupBuy[]; total: number }> {
    const res = await this.client.listAllGroupBuys({ page: { limit, offset }, query });
    return { groupBuys: res.groupBuys, total: res.pageInfo?.total ?? res.groupBuys.length };
  }

  // --- One group buy (settings page); the page holds the answers. ---

  getGroupBuy(id: string): Promise<GetGroupBuyResponse> {
    return this.client.getGroupBuy({ id });
  }

  async createGroupBuy(settings: GroupBuySettings): Promise<GroupBuy> {
    return required((await this.client.createGroupBuy({ settings })).groupBuy);
  }

  /** Replaces every setting; send the full message (UpdateGroupBuy). */
  async updateGroupBuy(id: string, settings: GroupBuySettings): Promise<GroupBuy> {
    return required((await this.client.updateGroupBuy({ id, settings })).groupBuy);
  }

  async updateStatus(
    id: string,
    status: LifecycleStatus,
    reopen?: ReopenDeadline,
  ): Promise<GroupBuy> {
    const res = await this.client.updateGroupBuyStatus({
      id,
      status,
      newDeadline:
        reopen && 'newDeadline' in reopen ? timestampFromDate(reopen.newDeadline) : undefined,
      clearDeadline: !!reopen && 'clearDeadline' in reopen,
    });
    return required(res.groupBuy);
  }

  async deleteGroupBuy(id: string): Promise<void> {
    await this.client.deleteGroupBuy({ id });
  }

  async transferGroupBuy(id: string, newCreatorUserId: string): Promise<GroupBuy> {
    return required((await this.client.transferGroupBuy({ id, newCreatorUserId })).groupBuy);
  }

  /** The response carries the link's secret, which exists nowhere else. */
  createManagerInvite(groupBuyId: string): Promise<CreateManagerInviteResponse> {
    return this.client.createManagerInvite({ groupBuyId });
  }

  async revokeManagerInvite(inviteId: string): Promise<void> {
    await this.client.revokeManagerInvite({ inviteId });
  }

  /** Stores the Discord channel's webhook address; '' clears it (NT-25). */
  async setDiscordWebhook(id: string, webhookUrl: string): Promise<void> {
    await this.client.setGroupBuyDiscordWebhook({ id, webhookUrl });
  }

  /** Sends one test message to the stored channel (NT-32). */
  async sendDiscordTest(id: string): Promise<GroupBuy> {
    return required((await this.client.sendGroupBuyDiscordTest({ id })).groupBuy);
  }

  /** Removes a manager; a manager may remove themself (FM-04). */
  async removeManager(groupBuyId: string, userId: string): Promise<void> {
    await this.client.removeManager({ groupBuyId, userId });
  }

  /** Makes favourites managers right away (FM-02); returns every manager after it. */
  async addManagersFromFavorites(groupBuyId: string, userIds: string[]): Promise<UserRef[]> {
    return (await this.client.addManagersFromFavorites({ groupBuyId, userIds })).managers;
  }

  /** An empty rate clears it (SetGroupBuyVipRate, the creator's). */
  async setVipRate(groupBuyId: string, vipExchangeRate: string): Promise<GroupBuy> {
    return required(
      (await this.client.setGroupBuyVipRate({ groupBuyId, vipExchangeRate })).groupBuy,
    );
  }

  /** Every VIP, by display name then user ID; for the managers. */
  async listVips(groupBuyId: string): Promise<ListedVip[]> {
    return readAllPages<ListedVip>(async (page) => {
      const res = await this.client.listGroupBuyVips({ groupBuyId, page });
      const deleted = new Set(res.deletedUserIds);
      return {
        rows: res.users.map((u) => ({ ...u, deleted: deleted.has(u.id) })),
        total: res.pageInfo?.total,
      };
    });
  }

  async addVip(groupBuyId: string, userId: string): Promise<void> {
    await this.client.addGroupBuyVip({ groupBuyId, userId });
  }

  async removeVip(groupBuyId: string, userId: string): Promise<void> {
    await this.client.removeGroupBuyVip({ groupBuyId, userId });
  }

  async addVipsFromFavorites(groupBuyId: string, userIds: string[]): Promise<void> {
    await this.client.addGroupBuyVipsFromFavorites({ groupBuyId, userIds });
  }

  async listRateRoundingTemplates(): Promise<RateRoundingTemplate[]> {
    return readAllPages(async (page) => {
      const res = await this.client.listRateRoundingTemplates({ page });
      return { rows: res.templates, total: res.pageInfo?.total };
    });
  }

  // Writing templates is for sysadmins only (PR-10); an update replaces every field.

  async createRateRoundingTemplate(input: RateTemplateWrite): Promise<RateRoundingTemplate> {
    return required((await this.client.createRateRoundingTemplate({ template: input })).template);
  }

  async updateRateRoundingTemplate(
    id: string,
    input: RateTemplateWrite,
  ): Promise<RateRoundingTemplate> {
    return required(
      (await this.client.updateRateRoundingTemplate({ template: { ...input, id } })).template,
    );
  }

  async deleteRateRoundingTemplate(id: string): Promise<void> {
    await this.client.deleteRateRoundingTemplate({ id });
  }

  async createSpecTemplate(input: SpecTemplateWrite): Promise<SpecTemplate> {
    return required((await this.client.createSpecTemplate({ template: input })).template);
  }

  async updateSpecTemplate(id: string, input: SpecTemplateWrite): Promise<SpecTemplate> {
    return required(
      (await this.client.updateSpecTemplate({ template: { ...input, id } })).template,
    );
  }

  async deleteSpecTemplate(id: string): Promise<void> {
    await this.client.deleteSpecTemplate({ id });
  }

  // --- Products ---

  async addProduct(groupBuyId: string, product: ProductInput): Promise<Product> {
    return required((await this.client.addProduct({ groupBuyId, product })).product);
  }

  /** Send every existing spec's ID back, the default spec's included (A-1e). */
  async updateProduct(productId: string, product: ProductInput): Promise<Product> {
    return required((await this.client.updateProduct({ productId, product })).product);
  }

  async deleteProduct(productId: string): Promise<void> {
    await this.client.deleteProduct({ productId });
  }

  async listSpecTemplates(): Promise<SpecTemplate[]> {
    return readAllPages(async (page) => {
      const res = await this.client.listSpecTemplates({ page });
      return { rows: res.templates, total: res.pageInfo?.total };
    });
  }

  // --- What the member proposed (proxy mode). ---

  async listMyProposals(
    groupBuyId: string,
    offset = 0,
    limit = MY_PROPOSALS_PAGE_SIZE,
  ): Promise<MyProposals> {
    const res = await this.client.listMyProposals({ groupBuyId, page: { limit, offset } });
    return {
      proposals: res.proposals,
      total: res.pageInfo?.total ?? res.proposals.length,
      hasContact: res.hasContact,
      noticeAgreed: res.noticeAgreed,
    };
  }

  /** `contact` left out: the one the group buy already has (PX-04). */
  async proposeProduct(
    groupBuyId: string,
    proposal: ProposalFields,
    contact: ContactInit | undefined,
    noticeAgreed: boolean,
  ): Promise<void> {
    await this.client.proposeProduct({ groupBuyId, proposal, contact, noticeAgreed });
  }

  async updateMyProposal(proposalId: string, proposal: ProposalFields): Promise<void> {
    await this.client.updateMyProposal({ proposalId, proposal });
  }

  async withdrawMyProposal(proposalId: string): Promise<void> {
    await this.client.withdrawMyProposal({ proposalId });
  }

  // --- Reviewing what members proposed (proxy mode). ---

  async listProposals(
    groupBuyId: string,
    status: ProposalStatus,
    offset = 0,
    limit = MY_PROPOSALS_PAGE_SIZE,
  ): Promise<{ proposals: Proposal[]; total: number; pendingCount: number }> {
    const res = await this.client.listProposals({ groupBuyId, status, page: { limit, offset } });
    return {
      proposals: res.proposals,
      total: res.pageInfo?.total ?? res.proposals.length,
      pendingCount: res.pendingCount,
    };
  }

  async acceptProposal(
    request: MessageInitShape<typeof AcceptProposalRequestSchema>,
  ): Promise<void> {
    await this.client.acceptProposal(request);
  }

  async rejectProposal(proposalId: string, expectedVersion: number, reason: string): Promise<void> {
    await this.client.rejectProposal({ proposalId, expectedVersion, reason });
  }

  async convertProposedProduct(productId: string): Promise<void> {
    await this.client.convertProposedProduct({ productId });
  }

  // --- The member's own order. Amounts, payment status, the
  // difference and what may be changed all come from the server's Order;
  // nothing here computes them. ---

  /** The caller's order in the group buy; undefined when they have none. */
  async getMyGroupBuyOrder(groupBuyId: string): Promise<Order | undefined> {
    return (await this.client.getMyGroupBuyOrder({ groupBuyId })).order;
  }

  /** The caller's orders, the ones needing action first, then newest (A-15). */
  async getMyOrders(offset = 0): Promise<{ orders: Order[]; total: number }> {
    const res = await this.client.getMyOrders({ page: { limit: MY_ORDERS_PAGE_SIZE, offset } });
    return { orders: res.orders, total: res.pageInfo?.total ?? res.orders.length };
  }

  /**
   * Saves the order (A-3). Removing every item cancels it: then `order` is
   * undefined and `cancelled` true.
   */
  async saveMyOrder(input: SaveMyOrderInput): Promise<{ order?: Order; cancelled: boolean }> {
    const res = await this.client.saveMyOrder({
      groupBuyId: input.groupBuyId,
      items: input.items,
      openBundles: input.openBundles,
      contact: input.contact,
      pickup: input.pickup,
      noticeAgreed: input.noticeAgreed ?? false,
    });
    return { order: res.order, cancelled: res.cancelled };
  }

  // --- Bundles. ---

  /** Every opened bundle of the product with who claimed what (BD-43); signed in only. */
  async listBundles(groupBuyId: string, productId: string): Promise<Bundle[]> {
    return readAllPages(async (page) => {
      const res = await this.client.listBundles({ groupBuyId, productId, page });
      return { rows: res.bundles, total: res.pageInfo?.total };
    });
  }

  /** The bundle products of this name in the caller's other group buys, latest first (BD-08). */
  async listPastBundles(name: string, excludeGroupBuyId: string): Promise<PastBundle[]> {
    return readAllPages(async (page) => {
      const res = await this.client.listPastBundles({ name, excludeGroupBuyId, page });
      return { rows: res.bundles, total: res.pageInfo?.total };
    });
  }

  /** Gives up the member's own bundle (BD-21); the order goes with it when nothing is left. */
  async cancelMyBundle(bundleId: string): Promise<{ order?: Order; cancelled: boolean }> {
    const res = await this.client.cancelMyBundle({ bundleId });
    return { order: res.order, cancelled: res.orderCancelled };
  }

  /**
   * Sets or changes the pickup (A-3b), and/or reports the convenience-store
   * system filled in. Leave `pickup` out to only report.
   */
  async updateMyPickup(orderId: string, pickup?: PickupInit, externalDone = false): Promise<Order> {
    return required((await this.client.updateMyPickup({ orderId, pickup, externalDone })).order);
  }

  /** The order a scanned pickup code belongs to, for those who run its group buy (QR-04). */
  async orderByPickupCode(code: string): Promise<{ groupBuyId: string; orderId: string }> {
    const { groupBuyId, orderId } = await this.client.getOrderByPickupCode({ code });
    return { groupBuyId, orderId };
  }

  /** Cancels the order (A-3c); the server says why when it may not. */
  async cancelOrder(orderId: string): Promise<void> {
    await this.client.cancelOrder({ orderId });
  }

  async addMyPayment(orderId: string, payment: MyPayment): Promise<Order> {
    return required(
      (await this.client.addMyPayment({ orderId, payment: paymentInput(payment) })).order,
    );
  }

  /** Edits a pending payment record (PY-04). */
  async updateMyPayment(paymentId: string, payment: MyPayment): Promise<Order> {
    return required(
      (await this.client.updateMyPayment({ paymentId, payment: paymentInput(payment) })).order,
    );
  }

  /** Deletes a pending payment record (PY-04). */
  async deleteMyPayment(paymentId: string): Promise<Order> {
    return required((await this.client.deleteMyPayment({ paymentId })).order);
  }
}

/** A payment as a PaymentInput request field takes it (shared with the event service). */
export function paymentInput(p: MyPayment) {
  return {
    method: p.method,
    accountLast5: p.accountLast5 ?? '',
    amount: p.amount,
    paidAt: timestampFromDate(p.paidAt),
  };
}

function required<T>(value: T | undefined): T {
  if (value === undefined) throw new Error('GroupBuyService: the response is missing its message');
  return value;
}
