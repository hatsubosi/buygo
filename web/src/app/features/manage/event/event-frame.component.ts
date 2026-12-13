import { ChangeDetectionStrategy, Component, computed, inject } from '@angular/core';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterOutlet } from '@angular/router';
import { map } from 'rxjs';
import type { Event } from '../../../core/api/gen/buygo/v1/event_pb';
import { eventDeadlineText } from '../home/event-row';
import { groupBuyStatus } from '../home/group-buy-row';
import { ManageHeaderComponent, type ManageTab } from '../manage-header.component';
import { EventFrameState } from './event-frame.state';
import { pageSubject } from '../../../core/layout/page-title';

/**
 * The event-management tabs (frontend.md「導覽」: 報名與出席、付款、設定).
 * 報名與出席 and 付款 come with their pages in 5-9.
 */
export const EVENT_TABS: readonly ManageTab[] = [
  { path: 'registrations', label: '報名與出席' },
  { path: 'payments', label: '付款' },
  { path: 'settings', label: '設定' },
];

/**
 * The frame of every event-management page: the head and the tab bar above
 * the page of the tab (no bottom navigation, like the group-buy frame).
 */
@Component({
  selector: 'app-event-frame',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterOutlet, ManageHeaderComponent],
  providers: [EventFrameState],
  template: `
    <div class="frame">
      <app-manage-header
        kind="活動"
        [title]="event()?.settings?.title ?? ''"
        [statusLabel]="status().label"
        [statusTone]="status().tone"
        [deadline]="deadline()"
        [tabs]="tabs"
        [base]="'/manage/e/' + id()"
        [missing]="missing()"
        [pendingPayments]="event()?.pendingPaymentCount ?? null"
      />
    </div>
    <router-outlet />
  `,
  styles: `
    .frame {
      box-sizing: border-box;
      max-width: var(--page-max);
      margin: 0 auto 16px;
      padding: 0 var(--page-gutter);
    }
    /* The canvas leaves 16px under the top navigation. */
    @media (min-width: 768px) {
      .frame {
        padding-top: 16px;
      }
    }
  `,
})
export class EventFrameComponent {
  private readonly state = inject(EventFrameState);
  protected readonly id = toSignal(
    inject(ActivatedRoute).paramMap.pipe(map((p) => p.get('id') ?? '')),
    { initialValue: '' },
  );
  protected readonly tabs = EVENT_TABS;
  /** The event of this URL only: never the previous one while the next loads. */
  protected readonly event = computed(() => {
    const ev = this.state.event();
    return ev && ev.id === this.id() ? ev : null;
  });
  protected readonly status = computed(() => {
    const ev = this.event();
    return ev ? groupBuyStatus(ev.effectiveStatus) : { label: '', tone: 'neutral' as const };
  });
  protected readonly deadline = computed(() => {
    const ev = this.event();
    return ev ? eventDeadlineText(ev, new Date()) : '';
  });
  /** No such event (the tab page says so): only the way back is left. */
  protected readonly missing = computed(() => this.state.failure() === 'missing');

  constructor() {
    pageSubject(() => this.event()?.settings?.title);
    inject(ActivatedRoute)
      .paramMap.pipe(
        map((p) => p.get('id') ?? ''),
        takeUntilDestroyed(),
      )
      .subscribe((id) => void this.state.open(id));
  }
}
