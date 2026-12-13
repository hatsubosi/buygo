import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { RouterLink } from '@angular/router';
import { UiButton } from '../../../shared/ui/button/button';
import { UiSkeleton } from '../../../shared/ui/skeleton/skeleton';
import { UiEmpty, UiLoadError, UiNotFound } from '../../../shared/ui/state-card/state-card';
import { UiTag } from '../../../shared/ui/tag/tag';
import type { PaymentCard, PendingRecord } from '../group-buy/payments/payments-view';

export interface PaymentChip {
  key: string;
  label: string;
  /** Null while unknown. */
  count: number | null;
}

/** Where a card without pending records links to (開啟訂單, 開啟報名). */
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
 * The 付款 tab of a group buy or an event (canvas `ManagerPayments`): the
 * filter chips, then one card per order or registration with its pending
 * payment records, each confirmed or rejected on its own (PY-07). The page
 * reads and decides; this only shows.
 */
@Component({
  selector: 'app-payments-board',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, UiButton, UiEmpty, UiLoadError, UiNotFound, UiSkeleton, UiTag],
  templateUrl: './payments-board.html',
  styleUrl: './payments-board.css',
})
export class PaymentsBoardComponent {
  readonly chips = input.required<readonly PaymentChip[]>();
  readonly current = input.required<string>();
  readonly loading = input(false);
  readonly notFound = input(false);
  readonly notFoundText = input.required<string>();
  readonly loadFailed = input<{ reason: string } | null>(null);
  readonly cards = input.required<readonly PaymentCard[]>();
  readonly emptyText = input('');
  /** Set while archived: the line above the cards, and every decision is off. */
  readonly archivedText = input('');
  /** Payment IDs with a confirm in flight. */
  readonly busy = input<ReadonlySet<string>>(new Set());
  /** Card ID → the server's message for its last failed decision. */
  readonly errors = input<Readonly<Record<string, string>>>({});
  readonly total = input(0);
  readonly loadingMore = input(false);
  readonly link = input.required<(card: PaymentCard) => PaymentCardLink>();

  readonly pick = output<string>();
  readonly retry = output<void>();
  readonly more = output<void>();
  readonly confirmed = output<PaymentDecision>();
  readonly rejected = output<PaymentDecision>();
}
