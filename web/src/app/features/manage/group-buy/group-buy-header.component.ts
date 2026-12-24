import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { timestampDate } from '@bufbuild/protobuf/wkt';
import type { GroupBuy } from '../../../core/api/gen/buygo/v1/groupbuy_pb';
import { deadlineText, groupBuyStatus } from '../home/group-buy-row';
import { ManageHeaderComponent, type ManageTab } from '../manage-header.component';

/** The management tabs, in the fixed order (frontend.md「導覽」; no 總覽). */
const TABS: readonly ManageTab[] = [
  { path: 'progress', label: '到貨進度' },
  { path: 'orders', label: '訂單' },
  { path: 'payments', label: '付款' },
  { path: 'products', label: '商品' },
  { path: 'costs', label: '費用與獲利' },
  { path: 'settings', label: '設定' },
];

/** Head of every group-buy management page (shown by GroupBuyFrameComponent). */
@Component({
  selector: 'app-group-buy-header',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [ManageHeaderComponent],
  template: `
    <app-manage-header
      kind="團購"
      [title]="title()"
      [statusLabel]="status().label"
      [statusTone]="status().tone"
      [deadline]="deadline()"
      [tabs]="tabs"
      [base]="'/manage/g/' + id()"
      [missing]="missing()"
      [pendingPayments]="pendingPayments()"
      [pendingProposals]="pendingProposals()"
    />
  `,
})
export class GroupBuyHeaderComponent {
  readonly id = input.required<string>();
  /** Null until read, and when it cannot be. */
  readonly groupBuy = input.required<GroupBuy | null>();
  readonly missing = input(false);
  /** Pending payment records, shown on the 付款 tab when above 0 (GetSpecSummary). */
  readonly pendingPayments = input<number | null>(null);
  /** Proposals waiting for review, shown on the 商品 tab when above 0. */
  readonly pendingProposals = input<number | null>(null);
  protected readonly tabs = TABS;

  protected readonly title = computed(() => this.groupBuy()?.settings?.title ?? '');
  protected readonly status = computed(() => {
    const gb = this.groupBuy();
    return gb ? groupBuyStatus(gb.effectiveStatus) : { label: '', tone: 'neutral' as const };
  });
  protected readonly deadline = computed(() => {
    const gb = this.groupBuy();
    if (!gb) return '';
    const d = gb.settings?.deadline;
    return deadlineText(this.status().label, d ? timestampDate(d) : undefined, new Date());
  });
}
