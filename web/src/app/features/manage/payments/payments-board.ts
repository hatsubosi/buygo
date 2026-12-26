import { NgTemplateOutlet } from '@angular/common';
import { ChangeDetectionStrategy, Component, computed, inject, input, output } from '@angular/core';
import { RouterLink } from '@angular/router';
import type { PaymentTotals } from '../../../core/api/gen/buygo/v1/common_pb';
import { Viewport } from '../../../core/layout/viewport';
import { UiButton } from '../../../shared/ui/button/button';
import { UiColumns } from '../../../shared/ui/columns/columns';
import { UiDue } from '../../../shared/ui/due/due';
import { UiFilters, type UiFilterOption } from '../../../shared/ui/filters/filters';
import { UiFold } from '../../../shared/ui/fold/fold';
import { UiReread } from '../../../shared/ui/reread/reread';
import { UiIcon } from '../../../shared/ui/icon/icon';
import { UiMore } from '../../../shared/ui/more/more';
import { UiPage, UiPageHeader } from '../../../shared/ui/page/page';
import { UiSheet } from '../../../shared/ui/sheet/sheet';
import { UiSkeleton } from '../../../shared/ui/skeleton/skeleton';
import { UiSummary, UiSummaryLine } from '../../../shared/ui/summary/summary';
import { UiEmpty, UiLoadError, UiNotFound } from '../../../shared/ui/state-card/state-card';
import { UiTag } from '../../../shared/ui/tag/tag';
import {
  totalsView,
  type PaymentCard,
  type PendingRecord,
  type RemindButton,
} from '../group-buy/payments/payments-view';

export interface PaymentChip {
  key: string;
  label: string;
  /** Null while unknown. */
  count: number | null;
}

/** Where a card without pending records links to (查看訂單, 查看報名). */
export interface PaymentCardLink {
  text: string;
  commands: readonly unknown[];
  queryParams?: Record<string, string>;
}

export interface PaymentDecision {
  card: PaymentCard;
  record: PendingRecord;
}

/**
 * The 付款 tab of a group buy or an event: a search and the filters, then one
 * sheet per order or registration with its pending payment records, each an
 * amber block confirmed or rejected on its own (PY-07). The page reads and
 * decides; this only shows.
 *
 * Beside the list (from 900px) or folded to one line under the filters (a
 * phone) is the 收款 block: the money of the whole group buy or event, which
 * no search or filter changes. It is drawn once, in the place the width asks
 * for. Without `totals` (not read yet, or the server sends none) it is absent.
 *
 * Nothing may move under a second click: while a decision is in flight every
 * button of its card is off, and a decided record keeps its row with its new
 * status and no button.
 */
@Component({
  selector: 'app-payments-board',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    NgTemplateOutlet,
    RouterLink,
    UiButton,
    UiColumns,
    UiDue,
    UiFold,
    UiReread,
    UiEmpty,
    UiFilters,
    UiIcon,
    UiLoadError,
    UiMore,
    UiNotFound,
    UiPage,
    UiPageHeader,
    UiSheet,
    UiSkeleton,
    UiSummary,
    UiSummaryLine,
    UiTag,
  ],
  templateUrl: './payments-board.html',
  styleUrl: './payments-board.css',
})
export class PaymentsBoardComponent {
  readonly chips = input.required<readonly PaymentChip[]>();
  readonly current = input.required<string>();
  /** What is in the search box. */
  readonly query = input('');
  protected readonly options = computed<UiFilterOption<string>[]>(() =>
    this.chips().map((c) => ({ value: c.key, label: c.label, count: c.count })),
  );
  readonly loading = input(false);
  readonly notFound = input(false);
  readonly notFoundText = input.required<string>();
  readonly loadFailed = input<{ reason: string } | null>(null);
  /** The server's totals of the whole group buy or event; null while unknown. */
  readonly totals = input<PaymentTotals | null | undefined>(null);
  /** The block's name for a screen reader: 「這個團購的收款」. */
  readonly totalsLabel = input('收款');
  protected readonly wide = inject(Viewport).wide;
  protected readonly totalsView = computed(() => {
    const totals = this.totals();
    return totals && !this.notFound() ? totalsView(totals) : null;
  });
  readonly cards = input.required<readonly PaymentCard[]>();
  readonly emptyText = input('');
  /** Payment IDs with a confirm in flight. */
  readonly busy = input<ReadonlySet<string>>(new Set());
  /** Card IDs with a decision in flight: all their buttons are off. */
  protected readonly busyCards = computed(() => {
    const busy = this.busy();
    return new Set(
      this.cards()
        .filter((c) => c.records.some((r) => busy.has(r.id)))
        .map((c) => c.id),
    );
  });
  /** Card IDs with nothing left to decide: they link to the order or registration. */
  protected readonly settled = computed(
    () =>
      new Set(
        this.cards()
          .filter((c) => c.records.every((r) => r.done))
          .map((c) => c.id),
      ),
  );
  /** Card ID → the server's message for its last failed decision. */
  readonly errors = input<Readonly<Record<string, string>>>({});
  readonly total = input(0);
  readonly loadingMore = input(false);
  readonly link = input.required<(card: PaymentCard) => PaymentCardLink>();

  /** 通知還沒付清的人; null where there is no such button. */
  readonly remind = input<RemindButton | null>(null);
  readonly reminding = input(false);
  readonly reminded = output<void>();

  readonly pick = output<string>();
  /** The search box's text after each keystroke; the page waits before it reads. */
  readonly queryChange = output<string>();
  /** 清除搜尋 under a search that matches nobody; the chosen filter stays. */
  readonly clearSearch = output<void>();
  readonly retry = output<void>();
  readonly more = output<void>();
  readonly confirmed = output<PaymentDecision>();
  readonly rejected = output<PaymentDecision>();

  protected typed(event: Event): void {
    this.queryChange.emit((event.target as HTMLInputElement).value);
  }
}
