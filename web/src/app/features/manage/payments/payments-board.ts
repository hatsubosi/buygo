import { ChangeDetectionStrategy, Component, computed, input, output } from '@angular/core';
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
 * The 付款 tab of a group buy or an event: the
 * filter chips, then one card per order or registration with its pending
 * payment records, each confirmed or rejected on its own (PY-07). The page
 * reads and decides; this only shows.
 *
 * Nothing may move under a second click: while a decision is in flight every
 * button of its card is off, and a decided record keeps its row with its new
 * status and no button.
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

  readonly pick = output<string>();
  readonly retry = output<void>();
  readonly more = output<void>();
  readonly confirmed = output<PaymentDecision>();
  readonly rejected = output<PaymentDecision>();
}
