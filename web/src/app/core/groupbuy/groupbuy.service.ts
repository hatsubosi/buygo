import { Injectable, inject } from '@angular/core';
import { createClient, type Transport } from '@connectrpc/connect';

import { GroupBuyService as ProjectServiceDef } from '../api/gen/buygo/v1/groupbuy_pb';
import { TransportToken } from '../providers/transport.token';

/**
 * Wrappers for the group buy RPCs. The old ones were removed with the RPCs
 * they called (group buys in work item 2-3, the old product grouping and price
 * templates in 2-8); new ones come with the pages that use them (from work item 2-10).
 */
@Injectable({ providedIn: 'root' })
export class GroupBuyService {
  private transport = inject(TransportToken) as Transport;
  protected client = createClient(ProjectServiceDef, this.transport);
}
