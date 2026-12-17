import {
  ChangeDetectionStrategy,
  Component,
  computed,
  ElementRef,
  inject,
  type OnInit,
  signal,
} from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { Code, ConnectError } from '@connectrpc/connect';
import { LifecycleStatus } from '../../../../core/api/gen/buygo/v1/common_pb';
import {
  OrderItemStatus as S,
  type SpecSummaryRow,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { ManagerService } from '../../../../core/manager/manager.service';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiDialog } from '../../../../shared/ui/dialog/dialog.service';
import { UiSkeleton } from '../../../../shared/ui/skeleton/skeleton';
import { UiEmpty, UiLoadError, UiNotFound } from '../../../../shared/ui/state-card/state-card';
import { STATUS_TONES, UiTag } from '../../../../shared/ui/tag/tag';
import { UiToastService } from '../../../../shared/ui/toast/toast.service';
import { loadErrorReason } from '../../../../shared/utils/rpc-error';
import { groupBuyIdOf } from './group-buy-id';
import {
  ALL_STATUSES,
  defaultFromTo,
  overviewCards,
  quantityIn,
  rowName,
  STATUS_LABELS,
  totalOf,
} from './progress.store';
import { SpecPanelComponent } from './spec-panel.component';
import { type SpecSheetData, SpecSheetComponent } from './spec-sheet.component';

export interface ProductGroup {
  productId: string;
  product: string;
  total: number;
  rows: {
    row: SpecSummaryRow;
    spec: string;
    total: number;
    cells: { status: S; quantity: number }[];
  }[];
}

/** Consecutive rows of one product, in the response's order. */
export function groupRows(rows: readonly SpecSummaryRow[]): ProductGroup[] {
  const groups: ProductGroup[] = [];
  for (const row of rows) {
    let group = groups.at(-1);
    if (group?.productId !== row.productId) {
      group = { productId: row.productId, product: row.productName, total: 0, rows: [] };
      groups.push(group);
    }
    const total = totalOf(row);
    group.total += total;
    group.rows.push({
      row,
      spec: rowName(row).spec || '單一規格',
      total,
      cells: ALL_STATUSES.map((status) => ({ status, quantity: quantityIn(row, status) })),
    });
  }
  return groups;
}

function isPhoneWidth(): boolean {
  return typeof matchMedia === 'function' && matchMedia('(max-width: 767px)').matches;
}

/**
 * /manage/g/:id/progress:
 * figures, the specs × statuses overview, and the single-spec panel (right
 * side on desktop, a bottom sheet on phones). 整批推進 is the main action.
 */
@Component({
  selector: 'app-progress-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    RouterLink,
    SpecPanelComponent,
    UiButton,
    UiEmpty,
    UiLoadError,
    UiNotFound,
    UiSkeleton,
    UiTag,
  ],
  templateUrl: './progress-page.component.html',
  styleUrl: './progress-page.component.css',
})
export class ProgressPageComponent implements OnInit {
  private readonly manager = inject(ManagerService);
  private readonly dialog = inject(UiDialog);
  private readonly toast = inject(UiToastService);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);

  protected readonly id = groupBuyIdOf(inject(ActivatedRoute));
  protected readonly statuses = ALL_STATUSES.map((status) => ({
    status,
    label: STATUS_LABELS[status],
  }));

  protected readonly loading = signal(true);
  protected readonly loadFailed = signal<{ reason: string } | null>(null);
  protected readonly notFound = signal(false);
  protected readonly rows = signal<SpecSummaryRow[]>([]);
  private readonly buyerCount = signal(0);
  protected readonly selectedId = signal<string | null>(null);

  protected readonly groups = computed(() => groupRows(this.rows()));
  protected readonly cards = computed(() => overviewCards(this.rows(), this.buyerCount()));
  protected readonly totals = computed(() =>
    this.statuses.map((s) => this.rows().reduce((t, r) => t + quantityIn(r, s.status), 0)),
  );
  protected readonly canMove = computed(() => defaultFromTo(this.rows()) !== null);
  protected readonly selected = computed(() =>
    this.rows().find((r) => r.specId === this.selectedId()),
  );
  protected readonly archived = computed(
    () => this.manager.groupBuy()?.effectiveStatus === LifecycleStatus.ARCHIVED,
  );

  ngOnInit(): void {
    void this.load();
  }

  async load(): Promise<void> {
    this.loading.set(this.rows().length === 0);
    this.loadFailed.set(null);
    this.manager.reopenFrame(this.id);
    try {
      const res = await this.manager.getSpecSummary(this.id);
      this.rows.set(res.rows);
      this.buyerCount.set(res.buyerCount);
    } catch (err) {
      if (err instanceof ConnectError && err.code === Code.NotFound) {
        this.notFound.set(true);
      } else {
        this.loadFailed.set({ reason: loadErrorReason(err) });
      }
    } finally {
      this.loading.set(false);
    }
  }

  protected tone(status: S) {
    return STATUS_TONES.product[STATUS_LABELS[status] as keyof typeof STATUS_TONES.product];
  }

  protected label(status: S): string {
    return STATUS_LABELS[status];
  }

  /** Desktop: the panel on the right. Phone: a bottom sheet. */
  protected open(row: SpecSummaryRow): void {
    if (!isPhoneWidth()) {
      this.selectedId.set(row.specId);
      return;
    }
    const specId = row.specId;
    const data: SpecSheetData = {
      groupBuyId: this.id,
      row: computed(() => this.rows().find((r) => r.specId === specId)),
      disabled: this.archived(),
      onStale: () => void this.load(),
    };
    this.dialog.open(SpecSheetComponent, { sheet: true, data }).closed.subscribe((done) => {
      if (done) void this.afterMove();
    });
  }

  /**
   * Closes the panel, as the phone's sheet closes, so a second click on 確認
   * cannot move the goods one more status. Focus goes back to the spec's row.
   */
  protected async afterMove(): Promise<void> {
    const row = this.host.nativeElement.querySelector<HTMLElement>('.row-btn[aria-pressed="true"]');
    this.selectedId.set(null);
    row?.focus({ preventScroll: true });
    this.toast.show('已更新到貨進度');
    await this.load();
  }
}
