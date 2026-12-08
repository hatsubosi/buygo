import { Injectable, inject, signal } from '@angular/core';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { createClient, type Transport } from '@connectrpc/connect';

import type { LifecycleStatus, UserRef } from '../api/gen/buygo/v1/common_pb';
import {
  GroupBuyService as ProjectServiceDef,
  type CreateManagerInviteResponse,
  type GetGroupBuyResponse,
  type GroupBuy,
  type GroupBuySettings,
  type ManagerGroupBuy,
  type Product,
  type ProductInput,
  type RateRoundingTemplate,
  type SpecTemplate,
} from '../api/gen/buygo/v1/groupbuy_pb';
import { TransportToken } from '../providers/transport.token';

/** Rows asked for per ListManagerGroupBuys request (the server's cap). */
export const MANAGER_PAGE_SIZE = 200;

/** How UpdateGroupBuyStatus treats the deadline when reopening (GB-04). */
export type ReopenDeadline = { newDeadline: Date } | { clearDeadline: true } | undefined;

/**
 * Group buy data for the screens: read-only signals plus methods. Each page
 * brings its wrappers with it (the old ones went with their RPCs in 2-3 and
 * 2-8): the manager's list (2-10), the settings page (2-11) and the
 * products page (2-12).
 */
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

  // --- One group buy (2-11 settings page); the page holds the answers. ---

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

  /** Removes a manager; a manager may remove themself (FM-04). */
  async removeManager(groupBuyId: string, userId: string): Promise<void> {
    await this.client.removeManager({ groupBuyId, userId });
  }

  /** Makes favourites managers right away (FM-02); returns every manager after it. */
  async addManagersFromFavorites(groupBuyId: string, userIds: string[]): Promise<UserRef[]> {
    return (await this.client.addManagersFromFavorites({ groupBuyId, userIds })).managers;
  }

  async listRateRoundingTemplates(): Promise<RateRoundingTemplate[]> {
    return (await this.client.listRateRoundingTemplates({})).templates;
  }

  // --- Products (2-12) ---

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
    return (await this.client.listSpecTemplates({})).templates;
  }
}

function required<T>(value: T | undefined): T {
  if (value === undefined) throw new Error('GroupBuyService: the response is missing its message');
  return value;
}
