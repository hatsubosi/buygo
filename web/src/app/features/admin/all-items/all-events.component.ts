import { ChangeDetectionStrategy, Component, inject } from '@angular/core';
import { timestampDate } from '@bufbuild/protobuf/wkt';
import type { Event } from '../../../core/api/gen/buygo/v1/event_pb';
import { EventService } from '../../../core/event/event.service';
import { formatTaipeiDate } from '../../../shared/utils/taipei-time';
import { groupBuyStatus } from '../../manage/home/group-buy-row';
import { AdminHeaderComponent } from '../admin-header.component';
import {
  AllItemsListComponent,
  type AllItemsLoader,
  type AllItemsRow,
} from './all-items-list.component';

/** One row of 所有活動 for an event; the status is the effective one, the same words as a group buy. */
export function toEventRow(ev: Event): AllItemsRow {
  const status = groupBuyStatus(ev.effectiveStatus);
  return {
    id: ev.id,
    name: ev.settings?.title ?? '',
    statusLabel: status.label,
    statusTone: status.tone,
    creator: ev.creator?.displayName || '—',
    count: ev.registrationCount,
    created: ev.createdAt ? formatTaipeiDate(timestampDate(ev.createdAt)) : '—',
    link: ['/manage/e', ev.id],
  };
}

/** /admin/events: every event, for a sysadmin. */
@Component({
  selector: 'app-all-events',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [AdminHeaderComponent, AllItemsListComponent],
  template: `
    <div class="page">
      <app-admin-header current="events" />
      <app-all-items-list noun="活動" countLabel="報名數" [load]="load" />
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
export class AllEventsComponent {
  private readonly events = inject(EventService);

  protected readonly load: AllItemsLoader = async (query, limit, offset) => {
    const page = await this.events.listAllEvents(query, limit, offset);
    return { rows: page.events.map(toEventRow), total: page.total };
  };
}
