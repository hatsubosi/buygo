import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { timestampDate } from '@bufbuild/protobuf/wkt';
import type { GroupBuy } from '../../../core/api/gen/buygo/v1/groupbuy_pb';
import { GroupBuyService } from '../../../core/groupbuy/groupbuy.service';
import { formatTaipeiDate } from '../../../shared/utils/taipei-time';
import { groupBuyStatus } from '../../manage/home/group-buy-row';
import { AdminHeaderComponent } from '../admin-header.component';
import {
  AllItemsListComponent,
  type AllItemsLoader,
  type AllItemsRow,
} from './all-items-list.component';

/** One row of 所有團購 for a group buy; the status is the effective one (GB-03). */
export function toGroupBuyRow(gb: GroupBuy): AllItemsRow {
  const status = groupBuyStatus(gb.effectiveStatus);
  return {
    id: gb.id,
    name: gb.settings?.title ?? '',
    statusLabel: status.label,
    statusTone: status.tone,
    creator: gb.creator?.displayName || '—',
    count: gb.orderCount,
    created: gb.createdAt ? formatTaipeiDate(timestampDate(gb.createdAt)) : '—',
    link: ['/manage/g', gb.id],
  };
}

/** /admin/group-buys: every group buy, for a sysadmin. */
@Component({
  selector: 'app-all-group-buys',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [AdminHeaderComponent, AllItemsListComponent],
  template: `
    <div class="page">
      <app-admin-header current="group-buys" />
      <app-all-items-list noun="團購" countLabel="訂單數" [load]="load" />
    </div>
  `,
  styles: `
    :host {
      display: block;
    }

    .page {
      display: flex;
      flex-direction: column;
      gap: 12px;
      box-sizing: border-box;
      max-width: var(--page-max);
      margin: 0 auto;
      padding: 0 var(--page-gutter) 24px;
    }
  `,
})
export class AllGroupBuysComponent {
  private readonly groupBuys = inject(GroupBuyService);

  protected readonly load: AllItemsLoader = async (query, limit, offset) => {
    const page = await this.groupBuys.listAllGroupBuys(query, limit, offset);
    return { rows: page.groupBuys.map(toGroupBuyRow), total: page.total };
  };
}
