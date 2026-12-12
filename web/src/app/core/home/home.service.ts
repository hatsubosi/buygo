import { Injectable, inject } from '@angular/core';
import { createClient, type Transport } from '@connectrpc/connect';

import {
  GroupBuyService as GroupBuyServiceDef,
  type GroupBuy,
} from '../api/gen/buygo/v1/groupbuy_pb';
import {
  UserService as UserServiceDef,
  type Announcement,
  type GetHomeFeaturedResponse,
  type Todo,
} from '../api/gen/buygo/v1/user_pb';
import { TransportToken } from '../providers/transport.token';

/** Group buys the home page reads at once (the server's cap). */
export const HOME_LIST_SIZE = 200;

/** The home page's RPCs (A-15); the order of everything comes from the server. */
@Injectable({ providedIn: 'root' })
export class HomeService {
  private readonly transport = inject(TransportToken) as Transport;
  private readonly users = createClient(UserServiceDef, this.transport);
  private readonly groupBuyClient = createClient(GroupBuyServiceDef, this.transport);

  /** The one group buy (or event) to feature; both IDs empty when nothing is open. */
  async featured(): Promise<GetHomeFeaturedResponse> {
    return this.users.getHomeFeatured({});
  }

  /** Open group buys first, then closed ones, as ListGroupBuys sorts them. */
  async groupBuys(): Promise<GroupBuy[]> {
    return (await this.groupBuyClient.listGroupBuys({ page: { limit: HOME_LIST_SIZE } })).groupBuys;
  }

  /** What the signed-in member has to act on. */
  async todos(): Promise<Todo[]> {
    return (await this.users.getMyTodos({})).todos;
  }

  /**
   * The announcements in force, in the server's order (pinned first, then newest
   * start); `total` counts all of them, also those beyond the page.
   */
  async announcements(): Promise<{ rows: Announcement[]; total: number }> {
    const res = await this.users.listAnnouncements({ page: { limit: HOME_LIST_SIZE } });
    return { rows: res.announcements, total: res.pageInfo?.total ?? res.announcements.length };
  }
}
