import {
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  inject,
  type OnInit,
  signal,
} from '@angular/core';
import { ActivatedRoute, Router } from '@angular/router';
import { Code, ConnectError } from '@connectrpc/connect';
import { LifecycleStatus } from '../../../../core/api/gen/buygo/v1/common_pb';
import {
  type Allocation,
  OrderItemStatus as S,
  type SpecSummaryRow,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { orderErrorDetail } from '../../../../core/groupbuy/order-error';
import { ManagerService } from '../../../../core/manager/manager.service';
import { UiBottomBar } from '../../../../shared/ui/bottom-bar/bottom-bar';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiChoice } from '../../../../shared/ui/choice/choice';
import { UiColumns } from '../../../../shared/ui/columns/columns';
import { UiFact, UiFacts } from '../../../../shared/ui/facts/facts';
import { UiSheet } from '../../../../shared/ui/sheet/sheet';
import { UiConfirmDialog } from '../../../../shared/ui/dialog/confirm-dialog';
import { UiDialog } from '../../../../shared/ui/dialog/dialog.service';
import { UiInput } from '../../../../shared/ui/field/field';
import { UiPage, UiPageHeader } from '../../../../shared/ui/page/page';
import { UiSkeleton } from '../../../../shared/ui/skeleton/skeleton';
import { UiLoadError, UiNotFound } from '../../../../shared/ui/state-card/state-card';
import { UiToastService } from '../../../../shared/ui/toast/toast.service';
import { loadErrorReason } from '../../../../shared/utils/rpc-error';
import { parseWholeNumber } from '../../../../shared/utils/whole-number';
import { groupBuyIdOf } from './group-buy-id';
import { MovePickComponent } from './move-pick';
import {
  AllocationListComponent,
  confirmLabel,
  fullName,
  moveErrorText,
  sendLines,
} from './progress-actions';
import {
  buildSelection,
  carrySelection,
  changedSpecs,
  defaultFromTo,
  fromOptions,
  linesToSend,
  moveStops,
  nextAfter,
  peopleIn,
  perSpec,
  quantityIn,
  rowName,
  rowsIn,
  type Selection,
  STATUS_LABELS,
  summarise,
} from './progress.store';
import { PREVIEW_DELAY_MS } from './spec-panel.component';

/**
 * /manage/g/:id/progress/batch (phones get the same page
 * as cards): press the start on the route, every spec there is ticked with
 * all of its goods and 改成 is on the next status; change what did not all
 * arrive, confirm. Nothing is chosen on entry. Previews the ticked batch when
 * the start or 改成 changes and 300ms after each other change.
 */
@Component({
  selector: 'app-progress-batch',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    AllocationListComponent,
    UiBottomBar,
    UiButton,
    UiChoice,
    MovePickComponent,
    UiColumns,
    UiFact,
    UiFacts,
    UiInput,
    UiLoadError,
    UiNotFound,
    UiPage,
    UiPageHeader,
    UiSheet,
    UiSkeleton,
  ],
  templateUrl: './progress-batch.component.html',
  styleUrl: './progress-batch.component.css',
})
export class ProgressBatchComponent implements OnInit {
  private readonly manager = inject(ManagerService);
  private readonly dialog = inject(UiDialog);
  private readonly toast = inject(UiToastService);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);

  protected readonly id = groupBuyIdOf(this.route);

  protected readonly loading = signal(true);
  protected readonly loadFailed = signal<{ reason: string } | null>(null);
  protected readonly notFound = signal(false);
  /** No such group buy: the head's 「我經營的」 is the only way back. */
  protected readonly groupMissing = computed(() => this.manager.frameFailure() === 'missing');
  protected readonly summary = signal<SpecSummaryRow[]>([]);

  protected readonly from = signal<S>(S.UNSPECIFIED);
  protected readonly to = signal<S>(S.UNSPECIFIED);
  protected readonly selection = signal<Selection>(new Map());
  protected readonly allocations = signal<readonly Allocation[]>([]);
  /** Specs whose rows above are from before their last change. */
  protected readonly stale = signal<ReadonlySet<string>>(new Set());
  /** Specs whose number was emptied to type another: nothing to send yet. */
  protected readonly blank = signal<ReadonlySet<string>>(new Set());
  /** 影響, from the last answer: it waits for the next one instead of dropping to 0. */
  protected readonly people = signal(0);
  protected readonly previewError = signal('');
  protected readonly error = signal('');
  protected readonly submitting = signal(false);

  /** The route: the goods of every spec at each stop. */
  protected readonly stops = computed(() => {
    const rows = perSpec(this.summary());
    return moveStops((status) => rows.reduce((sum, r) => sum + quantityIn(r, status), 0));
  });
  /** Nothing to move, goods only in 國內抵達 included: the route is off. */
  protected readonly nothing = computed(() => defaultFromTo(this.summary()) === null);
  /** A start is picked: its specs are listed. */
  protected readonly started = computed(() => this.from() !== S.UNSPECIFIED);
  /** The start and what the goods become are both picked: there is a move to preview and send. */
  protected readonly chosen = computed(() => this.started() && this.to() !== S.UNSPECIFIED);
  protected readonly fromLabel = computed(() => STATUS_LABELS[this.from()]);
  protected readonly failing = computed(() => this.to() === S.FAILED);
  protected readonly rows = computed(() => rowsIn(this.summary(), this.from()));
  protected readonly changed = computed(() => changedSpecs(this.selection()));
  protected readonly lines = computed(() => linesToSend(this.rows(), this.selection()));
  protected readonly totals = computed(() => summarise(this.rows(), this.selection()));
  protected readonly allChecked = computed(() => {
    const rows = perSpec(this.rows());
    return rows.length > 0 && rows.every((r) => this.selection().get(r.specId)?.checked);
  });
  protected readonly someChecked = computed(
    () => !this.allChecked() && this.rows().some((r) => this.selection().get(r.specId)?.checked),
  );
  protected readonly confirmText = computed(() =>
    this.chosen() ? confirmLabel(this.to(), this.totals().moved) : '先選起點與終點',
  );
  protected readonly archived = computed(
    () => this.manager.groupBuy()?.effectiveStatus === LifecycleStatus.ARCHIVED,
  );
  /** Ticked rows that leave goods behind, for the warning under the summary. */
  protected readonly short = computed(() =>
    this.rows()
      .map((r) => ({ row: r, state: this.selection().get(r.specId) }))
      .filter((x) => x.state?.checked && x.state.quantity > 0 && x.state.quantity < x.state.max)
      .map((x) => ({
        name: fullName(x.row),
        moved: x.state?.quantity ?? 0,
        left: (x.state?.max ?? 0) - (x.state?.quantity ?? 0),
      })),
  );

  /** The spec whose number is being typed, '' for none. */
  protected editing = '';

  private timer: ReturnType<typeof setTimeout> | undefined;
  private generation = 0;

  constructor() {
    inject(DestroyRef).onDestroy(() => clearTimeout(this.timer));
  }

  ngOnInit(): void {
    void this.load();
  }

  /** `short` is the spec QUANTITY_EXCEEDED named; other rows keep their edits. */
  async load(short = ''): Promise<void> {
    this.loading.set(this.summary().length === 0);
    this.loadFailed.set(null);
    this.manager.reopenFrame(this.id);
    try {
      const res = await this.manager.getSpecSummary(this.id);
      this.summary.set(res.rows);
      // Keep the chosen statuses across a re-read while they still apply; else start over.
      const keep = fromOptions(res.rows).some((o) => o.status === this.from());
      const old = keep ? this.selection() : new Map();
      if (!keep) {
        this.from.set(S.UNSPECIFIED);
        this.to.set(S.UNSPECIFIED);
      }
      this.selection.set(carrySelection(buildSelection(res.rows, this.from()), old, short));
      this.blank.set(new Set());
      void this.preview();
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

  protected name(row: SpecSummaryRow) {
    return rowName(row);
  }

  /** 「HEATTECH・灰 M」, or the product alone, for control names. */
  protected label(row: SpecSummaryRow): string {
    return fullName(row);
  }

  protected state(specId: string) {
    return this.selection().get(specId) ?? { checked: false, quantity: 0, max: 0 };
  }

  protected allocationsOf(specId: string): Allocation[] {
    return this.allocations().filter((a) => a.specId === specId);
  }

  /** What to say beside rows that do not match the number on screen. */
  protected allocationNote(specId: string): string {
    if (this.blank().has(specId)) return '還沒填數量';
    return this.stale().has(specId) ? '重新計算中' : '';
  }

  /** A new start: all of its goods, moved to the next status (none after 國內抵達). */
  protected pickFrom(from: S): void {
    this.from.set(from);
    this.to.set(nextAfter(from));
    this.selection.set(buildSelection(this.summary(), from));
    this.blank.set(new Set());
    this.error.set('');
    void this.preview();
  }

  protected pickTo(to: S): void {
    this.to.set(to);
    this.error.set('');
    this.stale.set(new Set(this.rows().map((r) => r.specId)));
    void this.preview();
  }

  protected toggleAll(event: Event): void {
    const checked = (event.target as HTMLInputElement).checked;
    const movable = new Set(perSpec(this.rows()).map((r) => r.specId));
    this.selection.update(
      (sel) =>
        new Map([...sel].map(([id, s]) => [id, { ...s, checked: checked && movable.has(id) }])),
    );
    this.schedule();
  }

  protected toggle(specId: string, event: Event): void {
    const checked = (event.target as HTMLInputElement).checked;
    this.patch(specId, { checked });
  }

  protected setQuantity(specId: string, event: Event): void {
    const input = event.target as HTMLInputElement;
    const max = this.state(specId).max;
    this.blank.update((set) => {
      const next = new Set(set);
      if (input.value.trim() === '') next.add(specId);
      else next.delete(specId);
      return next;
    });
    const typed = input.value.trim() === '' ? 0 : parseWholeNumber(input.value);
    // A fraction or an exponent is not a count: keep the number that was there.
    const quantity = Math.max(0, Math.min(max, typed ?? this.state(specId).quantity));
    if (input.value !== '' && String(quantity) !== input.value) input.value = String(quantity);
    this.patch(specId, { quantity });
  }

  private patch(specId: string, change: Partial<{ checked: boolean; quantity: number }>): void {
    this.selection.update((sel) => {
      const next = new Map(sel);
      const cur = next.get(specId);
      if (cur) next.set(specId, { ...cur, ...change });
      return next;
    });
    this.stale.update((set) => new Set(set).add(specId));
    this.error.set('');
    this.schedule();
  }

  private schedule(): void {
    clearTimeout(this.timer);
    // A response still on its way is for the old numbers: drop it.
    this.generation++;
    this.timer = setTimeout(() => void this.preview(), PREVIEW_DELAY_MS);
  }

  private async preview(): Promise<void> {
    clearTimeout(this.timer);
    const generation = ++this.generation;
    const lines = this.lines();
    this.previewError.set('');
    if (lines.length === 0 || !this.chosen() || this.archived()) {
      this.settle([]);
      return;
    }
    try {
      const res = await this.manager.previewAdvance({
        groupBuyId: this.id,
        fromStatus: this.from(),
        toStatus: this.to(),
        lines,
      });
      if (generation === this.generation) this.settle(res.allocations);
    } catch (err) {
      if (generation === this.generation) {
        this.settle([]);
        this.previewError.set(moveErrorText(err, this.rows()));
      }
    }
  }

  /** Takes an answer. A spec with no number yet keeps the rows it had, and they still count. */
  private settle(answer: readonly Allocation[]): void {
    const blank = this.blank();
    const kept = this.allocations().filter((a) => blank.has(a.specId));
    const next = [...answer.filter((a) => !blank.has(a.specId)), ...kept];
    this.allocations.set(next);
    this.stale.set(new Set());
    this.countPeople();
  }

  /** A number left empty is 0 goods: those people are not part of this move. */
  protected leaveQuantity(): void {
    this.editing = '';
    if (this.blank().size > 0) this.countPeople();
  }

  private countPeople(): void {
    const blank = this.blank();
    this.people.set(
      peopleIn(this.allocations().filter((a) => !blank.has(a.specId) || a.specId === this.editing)),
    );
  }

  protected async confirm(): Promise<void> {
    const lines = this.lines();
    if (lines.length === 0 || !this.chosen() || this.submitting()) return;
    const from = this.from();
    const to = this.to();
    const moved = this.totals().moved;
    if (to === S.FAILED) {
      let stale = false;
      const ref = this.dialog.open(UiConfirmDialog, {
        data: {
          title: `把 ${moved} 件標記為失敗？`,
          body: `${lines.length} 個規格在「${STATUS_LABELS[from]}」的 ${moved} 件會標記為失敗，從最晚下單的開始。標記失敗不能復原。`,
          action: `標記 ${moved} 件失敗`,
          run: async () => {
            try {
              await sendLines(this.manager, this.id, from, to, lines);
            } catch (err) {
              // The numbers in this dialog are old: close it and show why on the page.
              if (orderErrorDetail(err)?.reason === 'QUANTITY_EXCEEDED') {
                stale = true;
                this.error.set(this.failed(err));
                return;
              }
              throw new Error(this.failed(err), { cause: err });
            }
          },
        },
      });
      ref.closed.subscribe((done) => {
        if (done && !stale) void this.done();
      });
      return;
    }
    this.submitting.set(true);
    this.error.set('');
    try {
      await sendLines(this.manager, this.id, from, to, lines);
      await this.done();
    } catch (err) {
      this.error.set(this.failed(err));
    } finally {
      this.submitting.set(false);
    }
  }

  /** QUANTITY_EXCEEDED means the numbers on screen are old: read them again. */
  private failed(err: unknown): string {
    const text = moveErrorText(err, this.rows());
    const d = orderErrorDetail(err);
    if (d?.reason === 'QUANTITY_EXCEEDED') void this.load(d.specId);
    return text;
  }

  private async done(): Promise<void> {
    this.toast.show('已更新到貨進度');
    await this.router.navigate(['..'], { relativeTo: this.route });
  }
}
