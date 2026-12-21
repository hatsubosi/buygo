import {
  ChangeDetectionStrategy,
  Component,
  computed,
  DestroyRef,
  effect,
  inject,
  input,
  linkedSignal,
  output,
  signal,
  untracked,
} from '@angular/core';
import {
  type Allocation,
  OrderItemStatus as S,
  type SpecSummaryRow,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { orderErrorDetail } from '../../../../core/groupbuy/order-error';
import { ManagerService } from '../../../../core/manager/manager.service';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiConfirmDialog } from '../../../../shared/ui/dialog/confirm-dialog';
import { UiDialog } from '../../../../shared/ui/dialog/dialog.service';
import { UiStepper } from '../../../../shared/ui/stepper/stepper';
import {
  AllocationListComponent,
  confirmLabel,
  fullName,
  moveErrorText,
  sendLines,
} from './progress-actions';
import { MovePickComponent } from './move-pick';
import {
  defaultFromTo,
  fromOptions,
  moveStops,
  nextAfter,
  quantityIn,
  STATUS_LABELS,
} from './progress.store';

/** How long a typed quantity waits before it is previewed. */
export const PREVIEW_DELAY_MS = 300;

/**
 * 推進狀態 for one spec: the panel on the right of the overview (desktop) and
 * inside the bottom sheet (phone). The start and what the goods become are
 * picked on the spec's own route, as on 整批推進. Previews on entry and 300ms
 * after each quantity change; 失敗 asks once more because it cannot be undone
 * (IT-10).
 */
@Component({
  selector: 'app-spec-panel',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [AllocationListComponent, MovePickComponent, UiButton, UiStepper],
  template: `
    @if (!hideTitle()) {
      <p class="eyebrow">推進狀態</p>
      <h3 class="title">{{ name() }}</h3>
    }
    @if (froms().length === 0) {
      <p class="none">這個規格目前沒有可以推進的商品</p>
    } @else {
      <app-move-pick
        class="way"
        [stops]="stops()"
        [from]="from()"
        [to]="to()"
        [moved]="quantity()"
        [disabled]="disabled()"
        (fromPicked)="pickFrom($event)"
        (toPicked)="pickTo($event)"
      />
      <div class="qty">
        <span class="qty__label">{{ quantityLabel() }}（最多 {{ max() }}）</span>
        <div class="qty__row">
          <ui-stepper
            [value]="quantity()"
            (valueChange)="setQuantity($event)"
            [min]="0"
            [max]="max()"
            [label]="quantityLabel()"
            [itemName]="name()"
          />
          <button uiButton="secondary" type="button" (click)="setQuantity(max())">全部</button>
        </div>
      </div>
      @if (chosen()) {
        <app-allocation-list
          [allocations]="allocations()"
          [failing]="failing()"
          [emptyText]="quantity() > 0 ? '正在計算…' : '數量是 0，不會動到任何人'"
        />
      }
      @if (notice() || error(); as text) {
        <p class="error" role="alert">{{ text }}</p>
      }
      @if (disabled()) {
        <p class="none">團購已封存，不能再推進。</p>
      } @else {
        <button
          [uiButton]="failing() ? 'danger' : 'primary'"
          type="button"
          class="go"
          [disabled]="!chosen() || quantity() === 0"
          [submitting]="submitting()"
          (click)="confirm()"
        >
          {{ label() }}
        </button>
      }
    }
  `,
  styles: `
    :host {
      display: flex;
      flex-direction: column;
      gap: 14px;
    }
    .eyebrow {
      margin: 0;
      color: var(--accent);
      font-size: 13px;
      font-weight: 700;
    }
    .title {
      margin: -10px 0 0;
      font-size: 18px;
      overflow-wrap: anywhere;
    }
    /* The route takes the holder's whole width (its padding is 14px): six stops need the room. */
    .way {
      margin: 0 -14px;
    }
    .qty {
      display: flex;
      flex-direction: column;
      gap: 6px;
    }
    .qty__label {
      font-size: 13px;
      color: var(--text-muted);
    }
    .qty__row {
      display: flex;
      align-items: flex-start;
      gap: 10px;
    }
    .none {
      margin: 0;
      color: var(--text-muted);
    }
    .error {
      margin: 0;
      color: var(--danger);
    }
    .go {
      width: 100%;
    }
  `,
})
export class SpecPanelComponent {
  private readonly manager = inject(ManagerService);
  private readonly dialog = inject(UiDialog);

  readonly groupBuyId = input.required<string>();
  readonly row = input.required<SpecSummaryRow>();
  /**
   * The status whose number was pressed in the overview: the panel starts
   * from it. A new object for each press, so pressing the same number again
   * comes back to it.
   */
  readonly start = input<{ status: S } | null>(null);
  /** Archived group buys can't be moved. */
  readonly disabled = input(false);
  /** The sheet shows the name in its own title. */
  readonly hideTitle = input(false);
  /** Goods were moved or failed: close this panel and read the overview again. */
  readonly moved = output<void>();
  /** The server said the overview is out of date (QUANTITY_EXCEEDED). */
  readonly stale = output<void>();

  protected readonly name = computed(() => fullName(this.row()));
  protected readonly froms = computed(() => fromOptions([this.row()]));
  /** The spec's own route: its goods at each stop. */
  protected readonly stops = computed(() => {
    const row = this.row();
    return moveStops((status) => quantityIn(row, status));
  });
  /**
   * A re-read of the same spec (after QUANTITY_EXCEEDED) keeps the chosen
   * start, 改成 and quantity while they still apply; another spec, or a
   * number pressed in the overview, starts over.
   */
  readonly from = linkedSignal<{ row: SpecSummaryRow; start: { status: S } | null }, S>({
    source: () => ({ row: this.row(), start: this.start() }),
    computation: (src, prev) => {
      const options = fromOptions([src.row]);
      const has = (status: S) => options.some((o) => o.status === status);
      if (
        prev?.source.row.specId === src.row.specId &&
        prev.source.start === src.start &&
        has(prev.value)
      ) {
        return prev.value;
      }
      if (src.start && has(src.start.status)) return src.start.status;
      return defaultFromTo([src.row])?.from ?? options[0]?.status ?? S.UNSPECIFIED;
    },
  });
  /**
   * The next status, none after 國內抵達 (only 失敗 is left, and it is pressed,
   * not assumed). Recomputed only when the start really changes, so a re-read
   * keeps 改成 (失敗 included).
   */
  readonly to = linkedSignal<S, S>({
    source: this.from,
    computation: (from) => (from === S.UNSPECIFIED ? S.UNSPECIFIED : nextAfter(from)),
  });
  /** The start and what the goods become are both picked: there is a move to preview and send. */
  protected readonly chosen = computed(
    () => this.from() !== S.UNSPECIFIED && this.to() !== S.UNSPECIFIED,
  );
  protected readonly max = computed(() => quantityIn(this.row(), this.from()));
  /** All of it for a new spec or source; a re-read only clamps what was typed. */
  readonly quantity = linkedSignal<{ specId: string; from: S; max: number }, number>({
    source: () => ({ specId: this.row().specId, from: this.from(), max: this.max() }),
    computation: (src, prev) =>
      prev && prev.source.specId === src.specId && prev.source.from === src.from
        ? Math.min(prev.value, src.max)
        : src.max,
  });
  protected readonly failing = computed(() => this.to() === S.FAILED);
  protected readonly quantityLabel = computed(() =>
    this.failing() ? '標記失敗幾件' : '這次到了幾件',
  );
  protected readonly label = computed(() =>
    this.chosen() ? confirmLabel(this.to(), this.quantity()) : '先選起點與終點',
  );

  protected readonly allocations = signal<readonly Allocation[]>([]);
  protected readonly error = signal('');
  /** Kept across the re-read that QUANTITY_EXCEEDED triggers; cleared by the next edit. */
  protected readonly notice = signal('');
  protected readonly submitting = signal(false);

  private timer: ReturnType<typeof setTimeout> | undefined;
  private generation = 0;

  constructor() {
    // A new spec, source or target previews at once with the whole quantity.
    effect(() => {
      this.row();
      this.from();
      this.to();
      untracked(() => this.preview());
    });
    inject(DestroyRef).onDestroy(() => clearTimeout(this.timer));
  }

  protected pickFrom(from: S): void {
    this.notice.set('');
    this.from.set(from);
  }

  protected pickTo(to: S): void {
    this.notice.set('');
    this.to.set(to);
  }

  setQuantity(value: number): void {
    this.notice.set('');
    this.quantity.set(Math.max(0, Math.min(this.max(), Math.trunc(value) || 0)));
    clearTimeout(this.timer);
    // A response still on its way is for the old quantity: drop it.
    this.generation++;
    this.timer = setTimeout(() => this.preview(), PREVIEW_DELAY_MS);
  }

  /** Shows why a move failed; an out-of-date overview is read again. */
  private failed(err: unknown): string {
    const text = moveErrorText(err, [this.row()]);
    if (orderErrorDetail(err)?.reason === 'QUANTITY_EXCEEDED') {
      this.notice.set(text);
      this.stale.emit();
    }
    return text;
  }

  private async preview(): Promise<void> {
    clearTimeout(this.timer);
    const generation = ++this.generation;
    const quantity = this.quantity();
    this.error.set('');
    this.allocations.set([]);
    if (quantity === 0 || !this.chosen() || this.disabled()) return;
    try {
      const res = await this.manager.previewAdvance({
        groupBuyId: this.groupBuyId(),
        fromStatus: this.from(),
        toStatus: this.to(),
        lines: [{ specId: this.row().specId, quantity }],
      });
      if (generation === this.generation) this.allocations.set(res.allocations);
    } catch (err) {
      if (generation === this.generation) this.error.set(moveErrorText(err, [this.row()]));
    }
  }

  protected async confirm(): Promise<void> {
    if (this.submitting() || !this.chosen()) return;
    const lines = [{ specId: this.row().specId, quantity: this.quantity() }];
    const from = this.from();
    const to = this.to();
    if (to === S.FAILED) {
      let stale = false;
      const ref = this.dialog.open(UiConfirmDialog, {
        data: {
          title: `把 ${this.quantity()} 件標記為失敗？`,
          body: `「${this.name()}」在「${STATUS_LABELS[from]}」的 ${this.quantity()} 件會標記為失敗，從最晚下單的開始。標記失敗不能復原。`,
          action: `標記 ${this.quantity()} 件失敗`,
          run: async () => {
            try {
              await sendLines(this.manager, this.groupBuyId(), from, to, lines);
            } catch (err) {
              // The numbers in this dialog are old: close it and show why here.
              if (orderErrorDetail(err)?.reason === 'QUANTITY_EXCEEDED') {
                stale = true;
                this.failed(err);
                return;
              }
              throw new Error(this.failed(err), { cause: err });
            }
          },
        },
      });
      ref.closed.subscribe((done) => {
        if (done && !stale) this.moved.emit();
      });
      return;
    }
    this.submitting.set(true);
    this.error.set('');
    this.notice.set('');
    try {
      await sendLines(this.manager, this.groupBuyId(), from, to, lines);
      // Stays submitting: the parent closes the panel. Offering the button again
      // would let a second click move the same goods on once more.
      this.moved.emit();
    } catch (err) {
      const text = this.failed(err);
      if (!this.notice()) this.error.set(text);
      this.submitting.set(false);
    }
  }
}
