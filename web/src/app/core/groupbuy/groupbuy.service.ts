import { Injectable, inject, signal } from '@angular/core';
import { createClient, type Transport } from '@connectrpc/connect';

import {
  GroupBuyService as ProjectServiceDef,
  type ManagerGroupBuy,
} from '../api/gen/buygo/v1/groupbuy_pb';
import { TransportToken } from '../providers/transport.token';

/** Rows asked for per ListManagerGroupBuys request (the server's cap). */
export const MANAGER_PAGE_SIZE = 200;

/**
 * Group buy data for the screens: read-only signals plus methods. Each page
 * brings its wrappers with it (the old ones went with their RPCs in 2-3 and
 * 2-8); this one has the manager's list (2-10).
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
}
