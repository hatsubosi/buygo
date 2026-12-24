import { NgTemplateOutlet } from '@angular/common';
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
  type TrackingNumber,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { Busy } from '../../../../core/layout/busy';
import { Viewport } from '../../../../core/layout/viewport';
import { ManagerService } from '../../../../core/manager/manager.service';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiFold } from '../../../../shared/ui/fold/fold';
import { UiDialog } from '../../../../shared/ui/dialog/dialog.service';
import { UiColumns } from '../../../../shared/ui/columns/columns';
import { UiPage, UiPageHeader } from '../../../../shared/ui/page/page';
import { UiReread } from '../../../../shared/ui/reread/reread';
import { UiSheet } from '../../../../shared/ui/sheet/sheet';
import { UiSkeleton } from '../../../../shared/ui/skeleton/skeleton';
import {
  UiStationNames,
  UiStations,
  type UiStation,
} from '../../../../shared/ui/stations/stations';
import { UiEmpty, UiLoadError, UiNotFound } from '../../../../shared/ui/state-card/state-card';
import { STATUS_TONES, UiTag } from '../../../../shared/ui/tag/tag';
import { UiToastService } from '../../../../shared/ui/toast/toast.service';
import { loadErrorReason } from '../../../../shared/utils/rpc-error';
import { groupBuyIdOf } from './group-buy-id';
import { BundleSectionComponent } from '../bundles/bundle-section';
import { fullName } from './progress-actions';
import {
  ALL_STATUSES,
  defaultFromTo,
  overviewCards,
  perSpec,
  quantityIn,
  rowName,
  stationsOf,
  STATUS_LABELS,
  STOP_NAMES,
  totalOf,
} from './progress.store';
import { SpecPanelComponent } from './spec-panel.component';
import { type SpecSheetData, SpecSheetComponent } from './spec-sheet.component';
import { TrackingNumbersComponent, type TrackingTarget } from '../tracking/tracking-numbers';

export interface ProductGroup {
  productId: string;
  product: string;
  /** A member proposed it and it is not listed (they come last, PX-33). */
  proposed: boolean;
  total: number;
  rows: {
    row: SpecSummaryRow;
    spec: string;
    total: number;
    cells: { status: S; quantity: number; movable: boolean; name: string }[];
    /** The five stops on the way, for the phone's row of cells. */
    stations: UiStation[];
    /** The two statuses that are no stop on the way. */
    unordered: number;
    failed: number;
  }[];
}

const BEFORE_DOMESTIC = [S.UNORDERED, S.ORDERED, S.ARRIVED_OVERSEAS, S.SHIPPED_OVERSEAS];

/** Consecutive rows of one product, in the response's order. */
export function groupRows(rows: readonly SpecSummaryRow[]): ProductGroup[] {
  const groups: ProductGroup[] = [];
  for (const row of rows) {
    let group = groups.at(-1);
    if (group?.productId !== row.productId) {
      group = {
        productId: row.productId,
        product: row.productName,
        proposed: row.memberProposed,
        total: 0,
        rows: [],
      };
      groups.push(group);
    }
    const total = totalOf(row);
    group.total += total;
    group.rows.push({
      row,
      spec: rowName(row).spec || '單一規格',
      total,
      cells: ALL_STATUSES.map((status) => {
        const quantity = quantityIn(row, status);
        return {
          status,
          quantity,
          // Goods that can still be moved or failed: the number opens the panel on them.
          movable: status !== S.DELIVERED && status !== S.FAILED,
          name: `推進 ${fullName(row)} 在${STATUS_LABELS[status]}的 ${quantity} 件`,
        };
      }),
      stations: stationsOf((status) => quantityIn(row, status)),
      unordered: quantityIn(row, S.UNORDERED),
      failed: quantityIn(row, S.FAILED),
    });
  }
  return groups;
}

/** Below 900px the table gives way to one row per spec (the page's own styles). */
function isPhoneWidth(): boolean {
  return typeof matchMedia === 'function' && matchMedia('(max-width: 899px)').matches;
}

/**
 * /manage/g/:id/progress:
 * figures, the specs × statuses overview, and the single-spec panel (right
 * side from 900px, a bottom sheet below). 整批推進 is the main action.
 */
@Component({
  selector: 'app-progress-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    BundleSectionComponent,
    NgTemplateOutlet,
    RouterLink,
    SpecPanelComponent,
    TrackingNumbersComponent,
    UiButton,
    UiFold,
    UiEmpty,
    UiLoadError,
    UiNotFound,
    UiColumns,
    UiPage,
    UiPageHeader,
    UiReread,
    UiSheet,
    UiSkeleton,
    UiStationNames,
    UiStations,
    UiTag,
  ],
  templateUrl: './progress-page.component.html',
  styleUrl: './progress-page.component.css',
})
export class ProgressPageComponent implements OnInit {
  private readonly manager = inject(ManagerService);
  private readonly dialog = inject(UiDialog);
  private readonly busy = inject(Busy);
  private readonly toast = inject(UiToastService);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);

  protected readonly wide = inject(Viewport).wide;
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
  /** The numbers of parcels sent from overseas, as the last answer or change left them. */
  protected readonly overseasNumbers = signal<readonly TrackingNumber[]>([]);
  /** The phone's folded row: closed on arrival, left as the user left it. */
  protected readonly trackingOpen = signal(false);
  protected readonly trackingSummary = computed(() =>
    this.overseasNumbers().length ? `${this.overseasNumbers().length} 個` : '還沒有',
  );
  protected readonly target: TrackingTarget = { case: 'groupBuyId', value: this.id };
  protected readonly selectedId = signal<string | null>(null);
  /** The status whose number was pressed, for the panel to start from; null after the spec's name. */
  protected readonly selectedStart = signal<{ status: S } | null>(null);

  protected readonly stationNames = STOP_NAMES;

  /** The table and the phone's list: a bundle's pieces are in the section under them. */
  private readonly listed = computed(() => perSpec(this.rows()));
  protected readonly hasSpec = computed(() => this.listed().length > 0);
  protected readonly groups = computed(() => groupRows(this.listed()));
  protected readonly hasBundle = computed(() => this.rows().some((r) => r.bundle));
  /** Phones list only the specs somebody ordered, until the rest is asked for. */
  protected readonly showAll = signal(false);
  protected readonly nobodyOrdered = computed(
    () => this.listed().filter((r) => totalOf(r) === 0).length,
  );
  protected readonly phoneGroups = computed(() =>
    this.showAll()
      ? this.groups()
      : this.groups()
          .map((g) => ({ ...g, rows: g.rows.filter((r) => r.total > 0) }))
          .filter((g) => g.rows.length > 0),
  );
  protected readonly cards = computed(() => overviewCards(this.rows(), this.buyerCount()));
  protected readonly totals = computed(() =>
    this.statuses.map((s) => this.rows().reduce((t, r) => t + quantityIn(r, s.status), 0)),
  );
  protected readonly canMove = computed(() => defaultFromTo(this.rows()) !== null);
  /**
   * 「目前沒有可以推進的商品」: the table has rows, none of them can move, and no
   * bundle has goods short of 國內抵達 (those move in the section below).
   */
  protected readonly nothingToMove = computed(
    () =>
      !this.canMove() &&
      this.hasSpec() &&
      !this.rows().some(
        (r) => r.bundle && BEFORE_DOMESTIC.some((status) => quantityIn(r, status) > 0),
      ),
  );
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
    // Rows already on screen stay while they are read again.
    const keep = this.rows().length > 0;
    this.loading.set(!keep);
    this.loadFailed.set(null);
    this.manager.reopenFrame(this.id);
    try {
      const reading = this.manager.getSpecSummary(this.id);
      const res = await (keep ? this.busy.reread(reading) : reading);
      this.rows.set(res.rows);
      this.buyerCount.set(res.buyerCount);
      this.overseasNumbers.set(res.overseasTrackingNumbers ?? []);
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

  protected toggleAll(): void {
    this.showAll.update((all) => !all);
  }

  /**
   * Desktop: the panel on the right, starting from `status` when a number was
   * pressed. Phone: a bottom sheet (its rows have no numbers to press).
   */
  protected open(row: SpecSummaryRow, status?: S): void {
    if (!isPhoneWidth()) {
      this.selectedId.set(row.specId);
      this.selectedStart.set(status === undefined ? null : { status });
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
    const row = this.host.nativeElement.querySelector<HTMLElement>(
      'th[scope="row"] button[aria-pressed="true"]',
    );
    this.selectedId.set(null);
    row?.focus({ preventScroll: true });
    this.toast.show('已更新到貨進度');
    await this.load();
  }
}
