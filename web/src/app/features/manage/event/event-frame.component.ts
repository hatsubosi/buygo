import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import { takeUntilDestroyed, toSignal } from '@angular/core/rxjs-interop';
import { ActivatedRoute, RouterOutlet } from '@angular/router';
import { map } from 'rxjs';
import type { Event } from '../../../core/api/gen/buygo/v1/event_pb';
import { UiSkeleton } from '../../../shared/ui/skeleton/skeleton';
import { eventDeadlineText } from '../home/event-row';
import { groupBuyStatus } from '../home/group-buy-row';
import { ManageHeaderComponent, type ManageTab } from '../manage-header.component';
import { EventFrameState } from './event-frame.state';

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
  imports: [RouterOutlet, ManageHeaderComponent, UiSkeleton],
  providers: [EventFrameState],
  template: `
    @if (event(); as ev) {
      <div class="frame">
        <app-manage-header
          kind="活動"
          [title]="ev.settings?.title ?? ''"
          [statusLabel]="status().label"
          [statusTone]="status().tone"
          [deadline]="deadline()"
          [tabs]="tabs"
          [base]="'/manage/e/' + ev.id"
          [pendingPayments]="ev.pendingPaymentCount"
        />
      </div>
    } @else if (!failed()) {
      <div class="frame"><ui-skeleton [rows]="1" /></div>
    }
    <router-outlet />
  `,
  styles: `
    .frame {
      box-sizing: border-box;
      max-width: var(--page-max);
      margin: 0 auto 16px;
      padding: 0 var(--page-gutter);
    }
  `,
})
export class EventFrameComponent {
  private readonly state = inject(EventFrameState);
  private readonly id = toSignal(
    inject(ActivatedRoute).paramMap.pipe(map((p) => p.get('id') ?? '')),
    { initialValue: '' },
  );
  protected readonly tabs = EVENT_TABS;
  /** The event of this URL only: never the previous one while the next loads. */
  protected readonly event = computed(() => {
    const ev = this.state.event();
    return ev && ev.id === this.id() ? ev : null;
  });
  protected readonly status = computed(() => groupBuyStatus(this.event()?.effectiveStatus));
  protected readonly deadline = computed(() => {
    const ev = this.event();
    return ev ? eventDeadlineText(ev, new Date()) : '';
  });
  /** Opening this URL's event failed: no head, no skeleton (the page says why). */
  protected readonly failed = signal(false);

  constructor() {
    inject(ActivatedRoute)
      .paramMap.pipe(
        map((p) => p.get('id') ?? ''),
        takeUntilDestroyed(),
      )
      .subscribe((id) => {
        this.failed.set(false);
        this.state.open(id).catch(() => this.failed.set(true));
      });
  }
}
