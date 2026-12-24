import {
  ChangeDetectionStrategy,
  Component,
  computed,
  ElementRef,
  inject,
  type OnInit,
  signal,
  viewChild,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { FormControl, FormGroup, ReactiveFormsModule } from '@angular/forms';
import { ActivatedRoute } from '@angular/router';
import { Code, ConnectError } from '@connectrpc/connect';
import { create } from '@bufbuild/protobuf';
import { LifecycleStatus } from '../../../../core/api/gen/buygo/v1/common_pb';
import {
  type Cost,
  type GetProfitSummaryResponse,
  type GroupBuy,
  GroupBuySettingsSchema,
  type PreviewCostShareResponse,
  PricingMode,
  type SplitMethod,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { GroupBuyService } from '../../../../core/groupbuy/groupbuy.service';
import { ManagerService } from '../../../../core/manager/manager.service';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiColumns } from '../../../../shared/ui/columns/columns';
import { UiConfirmDialog } from '../../../../shared/ui/dialog/confirm-dialog';
import { UiDialog } from '../../../../shared/ui/dialog/dialog.service';
import { UiField, UiInput } from '../../../../shared/ui/field/field';
import { UiFold } from '../../../../shared/ui/fold/fold';
import { UiPage, UiPageHeader } from '../../../../shared/ui/page/page';
import { UiSegmented, type UiSegment } from '../../../../shared/ui/segmented/segmented';
import { UiSheet } from '../../../../shared/ui/sheet/sheet';
import { UiSkeleton } from '../../../../shared/ui/skeleton/skeleton';
import { UiLoadError, UiNotFound } from '../../../../shared/ui/state-card/state-card';
import { UiTag } from '../../../../shared/ui/tag/tag';
import { UiToastService } from '../../../../shared/ui/toast/toast.service';
import { parseRate } from '../../../../shared/utils/amount';
import { loadErrorReason, rpcServerText } from '../../../../shared/utils/rpc-error';
import { groupBuyIdOf } from '../progress/group-buy-id';
import { ActionConfirmDialogComponent, type ActionConfirmData } from './action-confirm-dialog';
import { CostDialogComponent, type CostDialogData, type CostDialogResult } from './cost-dialog';
import {
  costAmount,
  costDraft,
  costInput,
  type CostDraft,
  type CostState,
  costState,
  HOWS,
  KIND_LABELS,
  NOT_SHARED,
  plain,
  profitView,
  rateError,
  shareRows,
  shippingNote,
  STATE_VIEW,
  twd,
} from './costs-view';
import { RepriceDialogComponent, type RepriceDialogData } from './reprice-dialog';

/** CO-05, GB-17, PR-12 and field checks speak in the server's own sentence. */
function serverText(err: unknown): string {
  return rpcServerText(err, [Code.FailedPrecondition, Code.InvalidArgument, Code.NotFound]);
}

/** The pricing mode as the form shows it: per item unless the whole order is chosen. */
function savedMode(mode: PricingMode | undefined): PricingMode {
  return mode === PricingMode.WHOLE_ORDER ? PricingMode.WHOLE_ORDER : PricingMode.PER_ITEM;
}

/**
 * /manage/g/:id/costs: one sheet per cost (what it is, how it is shared, who
 * pays how much of it, 確定分攤), pricing and rates and re-pricing folded
 * under them, and the profit estimate at the side (at the bottom below 900px,
 * with one line of it at the top). Confirmed shares are read only from
 * ListCosts; estimates only from PreviewCostShare.
 */
@Component({
  selector: 'app-costs-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    ReactiveFormsModule,
    UiButton,
    UiColumns,
    UiField,
    UiFold,
    UiInput,
    UiLoadError,
    UiNotFound,
    UiPage,
    UiPageHeader,
    UiSegmented,
    UiSheet,
    UiSkeleton,
    UiTag,
  ],
  templateUrl: './costs-page.component.html',
  styleUrl: './costs-page.component.css',
})
export class CostsPageComponent implements OnInit {
  private readonly manager = inject(ManagerService);
  private readonly groupBuys = inject(GroupBuyService);
  private readonly dialog = inject(UiDialog);
  private readonly toast = inject(UiToastService);

  protected readonly id = groupBuyIdOf(inject(ActivatedRoute));
  /** How a cost is shared: not at all, or one of the three ways. */
  protected readonly hows: UiSegment<string>[] = HOWS;
  /** Cost ID → the choice being saved, shown until the answer comes. */
  private readonly choosing = signal<ReadonlyMap<string, string>>(new Map());
  protected readonly pricingOpen = signal(false);
  private readonly profitSheet = viewChild('profitSheet', { read: ElementRef });
  protected readonly modes = [
    { value: PricingMode.PER_ITEM, label: '逐項定價（下單時定住單價）' },
    { value: PricingMode.WHOLE_ORDER, label: '整單結算（到貨後再算總價）' },
  ];

  protected readonly loading = signal(true);
  protected readonly loadFailed = signal<{ reason: string } | null>(null);
  protected readonly notFound = signal(false);
  protected readonly groupBuy = signal<GroupBuy | null>(null);
  protected readonly costs = signal<readonly Cost[]>([]);
  protected readonly previews = signal<ReadonlyMap<string, PreviewCostShareResponse>>(new Map());
  protected readonly profit = signal<GetProfitSummaryResponse | null>(null);
  protected readonly profitFailed = signal(false);
  /** Cost IDs with a table switch or select being saved. */
  protected readonly busy = signal<ReadonlySet<string>>(new Set());
  protected readonly costError = signal('');

  // --- 計價與匯率 ---
  protected readonly pricingForm = new FormGroup({
    mode: new FormControl(PricingMode.PER_ITEM, { nonNullable: true }),
    rate: new FormControl('', { nonNullable: true }),
    actualRate: new FormControl('', { nonNullable: true }),
  });
  private readonly pricingValue = toSignal(this.pricingForm.valueChanges, {
    initialValue: this.pricingForm.getRawValue(),
  });
  protected readonly pricingTried = signal(false);
  protected readonly pricingSaving = signal(false);
  protected readonly pricingError = signal('');

  protected readonly archived = computed(
    () => this.groupBuy()?.effectiveStatus === LifecycleStatus.ARCHIVED,
  );
  /** GB-17: the pricing mode is fixed once anyone has ordered. */
  /** A bundle was opened: the pricing mode is fixed like the currency (BD-04). */
  private readonly bundleOpened = signal(false);
  protected readonly modeLocked = computed(
    () => this.bundleOpened() || (this.groupBuy()?.orderCount ?? 0) > 0,
  );
  protected readonly modeHint = computed(() =>
    this.bundleOpened()
      ? '已經開過套，不能改計價方式與幣別'
      : this.modeLocked()
        ? '已經有人下單，計價方式不能改'
        : '',
  );
  /** A-10: re-pricing exists only under per-item pricing (as saved). */
  protected readonly canReprice = computed(
    () => this.groupBuy()?.settings?.pricingMode !== PricingMode.WHOLE_ORDER,
  );
  private readonly rateErrors = computed(() => {
    const v = this.pricingValue();
    return {
      rate: rateError(v.rate ?? '', true),
      actualRate: rateError(v.actualRate ?? '', false),
    };
  });
  protected readonly pricingDirty = computed(() => {
    this.pricingValue();
    // The raw value: a locked 計價方式 is disabled, and `value` leaves it out.
    const v = this.pricingForm.getRawValue();
    const s = this.groupBuy()?.settings;
    if (!s) return false;
    return (
      v.mode !== savedMode(s.pricingMode) ||
      (parseRate(v.rate) ?? v.rate.trim()) !== s.exchangeRate ||
      (parseRate(v.actualRate) ?? v.actualRate.trim()) !== s.actualExchangeRate
    );
  });

  protected readonly rows = computed(() =>
    this.costs().map((c) => {
      const state = costState(c);
      const kind = KIND_LABELS[c.kind] ?? '';
      const busy = this.busy().has(c.id);
      return {
        cost: c,
        // 關稅 named 關稅 needs no second line.
        kind: kind === c.name ? '' : kind,
        amount: costAmount(c),
        state,
        view: STATE_VIEW[state],
        confirmed: state === 'confirmed',
        busy,
        how: this.choosing().get(c.id) ?? (c.shared ? String(c.splitMethod) : NOT_SHARED),
        shares: this.sharesOf(c, state),
      };
    }),
  );
  /** The costs still estimated: the profit line at the top says how many. */
  private readonly estimated = computed(
    () => this.costs().filter((c) => costState(c) === 'preview').length,
  );
  protected readonly shippingNote = computed(() =>
    shippingNote(this.groupBuy()?.settings?.pickupOptions ?? []),
  );
  protected readonly profitView = computed(() => {
    const p = this.profit();
    return p ? profitView(p) : null;
  });
  /** The profit in one line, for the top of a narrow screen. */
  protected readonly peek = computed(() => {
    const p = this.profit();
    const view = this.profitView();
    if (!p || !view) return null;
    const waiting = this.estimated();
    return {
      profit: view.profit,
      negative: view.negative,
      text:
        `收入 ${plain(p.revenue)}，成本 ${plain(p.cost)}。` +
        (waiting ? `有 ${waiting} 筆費用還在預估` : ''),
    };
  });
  /** 「逐項定價。報價匯率 0.22，還沒填實際結匯匯率」: what the folded pricing row says. */
  protected readonly pricingSummary = computed(() => {
    const s = this.groupBuy()?.settings;
    if (!s) return '';
    const mode = savedMode(s.pricingMode) === PricingMode.WHOLE_ORDER ? '整單結算' : '逐項定價';
    const actual = s.actualExchangeRate
      ? `實際結匯匯率 ${s.actualExchangeRate}`
      : '還沒填實際結匯匯率';
    return `${mode}。報價匯率 ${s.exchangeRate}，${actual}`;
  });

  /** Who pays how much of a shared cost: estimated until confirmed. */
  private sharesOf(c: Cost, state: CostState) {
    if (state === 'confirmed') {
      return {
        confirmed: true,
        title: `${c.name} ${twd(c.amountTwd)} 的分攤`,
        rows: shareRows(c.confirmedShares),
        total: plain(c.confirmedSharesTotal),
      };
    }
    if (state !== 'preview') return null;
    const p = this.previews().get(c.id);
    return {
      confirmed: false,
      title: `${c.name} ${twd(c.amountTwd)} 的預估分攤`,
      rows: p ? shareRows(p.shares, true) : null,
      total: p ? `約 ${plain(p.sharesTotal)}` : '',
    };
  }

  /** The line at the top of a narrow screen: goes to the profit sheet and puts focus on it. */
  protected toProfit(): void {
    const sheet = this.profitSheet()?.nativeElement as HTMLElement | undefined;
    sheet?.scrollIntoView({ block: 'start' });
    sheet?.focus({ preventScroll: true });
  }

  ngOnInit(): void {
    void this.load();
  }

  protected rateErrorOf(field: 'rate' | 'actualRate'): string {
    return this.pricingTried() ? this.rateErrors()[field] : '';
  }

  /** Reads the group buy, the costs and the profit; then every estimate. */
  async load(): Promise<void> {
    this.loading.set(!this.groupBuy());
    this.loadFailed.set(null);
    this.manager.reopenFrame(this.id);
    try {
      const [gb, costs] = await Promise.all([
        this.groupBuys.getGroupBuy(this.id),
        this.manager.listCosts(this.id),
      ]);
      const groupBuy = gb.groupBuy ?? null;
      this.groupBuy.set(groupBuy);
      if (groupBuy) this.manager.showGroupBuy(groupBuy);
      this.bundleOpened.set(gb.products.some((p) => p.bundle?.bundles.length));
      this.resetPricing();
      this.costs.set(costs.costs);
      void this.refreshPreviews();
      void this.refreshProfit();
    } catch (err) {
      if (err instanceof ConnectError && err.code === Code.NotFound) this.notFound.set(true);
      else this.loadFailed.set({ reason: loadErrorReason(err) });
    } finally {
      this.loading.set(false);
    }
  }

  private resetPricing(): void {
    const s = this.groupBuy()?.settings;
    this.pricingForm.reset({
      mode: savedMode(s?.pricingMode),
      rate: s?.exchangeRate ?? '',
      actualRate: s?.actualExchangeRate ?? '',
    });
    if (this.modeLocked() || this.archived()) this.pricingForm.controls.mode.disable();
    else this.pricingForm.controls.mode.enable();
    if (this.archived()) {
      this.pricingForm.controls.rate.disable();
      this.pricingForm.controls.actualRate.disable();
    }
    this.pricingTried.set(false);
  }

  private async refreshProfit(): Promise<void> {
    try {
      this.profit.set(await this.manager.getProfitSummary(this.id));
      this.profitFailed.set(false);
    } catch {
      this.profitFailed.set(true);
    }
  }

  /** Estimates of every shared cost not yet confirmed (CO-02: read only). */
  private async refreshPreviews(): Promise<void> {
    const pending = this.costs().filter((c) => costState(c) === 'preview');
    const results = await Promise.allSettled(
      pending.map((c) => this.manager.previewCostShare(c.id)),
    );
    const next = new Map<string, PreviewCostShareResponse>();
    results.forEach((r, i) => {
      if (r.status === 'fulfilled') next.set(pending[i].id, r.value);
    });
    this.previews.set(next);
  }

  /** After a cost changed: the list, the estimates and the profit again. */
  private async afterCostChange(): Promise<void> {
    try {
      this.costs.set((await this.manager.listCosts(this.id)).costs);
    } catch (err) {
      this.costError.set(serverText(err));
    }
    await Promise.all([this.refreshPreviews(), this.refreshProfit()]);
  }

  // --- 計價與匯率 ---

  protected async savePricing(): Promise<void> {
    const gb = this.groupBuy();
    if (!gb?.settings || this.pricingSaving() || this.archived()) return;
    this.pricingTried.set(true);
    this.pricingOpen.set(true);
    const errs = this.rateErrors();
    if (errs.rate || errs.actualRate) return;
    const v = this.pricingForm.getRawValue();
    // The whole settings as read, with only these three fields replaced.
    const settings = create(GroupBuySettingsSchema, {
      ...gb.settings,
      pricingMode: v.mode,
      exchangeRate: parseRate(v.rate) ?? v.rate.trim(),
      actualExchangeRate: parseRate(v.actualRate) ?? v.actualRate.trim(),
    });
    this.pricingError.set('');
    this.pricingSaving.set(true);
    try {
      const saved = await this.groupBuys.updateGroupBuy(gb.id, settings);
      this.groupBuy.set({ ...gb, ...saved, orderCount: saved.orderCount || gb.orderCount });
      this.manager.showGroupBuy(saved);
      this.resetPricing();
      this.toast.show('已儲存計價與匯率');
      void this.afterCostChange();
    } catch (err) {
      // PR-12 lists the products with their own rate or rounding.
      this.pricingError.set(serverText(err));
    } finally {
      this.pricingSaving.set(false);
    }
  }

  protected openReprice(): void {
    const data: RepriceDialogData = {
      groupBuyTitle: this.groupBuy()?.settings?.title ?? '',
      rate: this.groupBuy()?.settings?.exchangeRate ?? '',
      preview: () => this.say(this.manager.repriceOrders(this.id, true)),
      apply: async () => {
        await this.say(this.manager.repriceOrders(this.id, false));
        this.toast.show('已重新計價');
        void this.afterCostChange();
      },
    };
    this.dialog.open(RepriceDialogComponent, { data, size: 'wide', fullOnPhone: true });
  }

  // --- 費用 ---

  protected openCost(cost?: Cost): void {
    const gb = this.groupBuy();
    if (!gb) return;
    const data: CostDialogData = {
      draft: cost ? costDraft(cost) : undefined,
      sourceCurrency: gb.settings?.sourceCurrency ?? 'TWD',
      run: async (draft) => {
        if (cost) await this.say(this.manager.updateCost(cost.id, costInput(draft)));
        else await this.say(this.manager.addCost({ groupBuyId: this.id, cost: costInput(draft) }));
        await this.afterCostChange();
      },
    };
    this.dialog
      .open<CostDialogComponent, CostDialogData, CostDialogResult>(CostDialogComponent, {
        data,
        size: 'form',
        sheetOnPhone: true,
      })
      .closed.subscribe((result) => {
        // 刪除這筆費用 in the dialog: it has closed, and the question comes next.
        if (result === 'delete' && cost) this.deleteCost(cost);
      });
  }

  protected deleteCost(cost: Cost): void {
    this.dialog.open(UiConfirmDialog, {
      data: {
        title: `刪除「${cost.name}」？`,
        body: `這筆 ${costAmount(cost)} 的費用會從費用與獲利試算拿掉。`,
        action: '刪除',
        run: async () => {
          await this.say(this.manager.deleteCost(cost.id));
          await this.afterCostChange();
        },
      },
    });
  }

  /** Whether and how a cost is shared: saved at once with UpdateCost. */
  protected async setSharing(
    cost: Cost,
    change: { shared?: boolean; split?: SplitMethod },
  ): Promise<boolean> {
    if (this.busy().has(cost.id) || costState(cost) === 'confirmed') return false;
    const draft: CostDraft = { ...costDraft(cost) };
    if (change.shared !== undefined) draft.shared = change.shared;
    if (change.split !== undefined) draft.split = change.split;
    this.costError.set('');
    this.busy.update((s) => new Set(s).add(cost.id));
    try {
      const res = await this.manager.updateCost(cost.id, costInput(draft));
      const saved = res.cost;
      if (saved) this.costs.update((list) => list.map((c) => (c.id === cost.id ? saved : c)));
      await Promise.all([this.refreshPreviews(), this.refreshProfit()]);
      return true;
    } catch (err) {
      this.costError.set(`「${cost.name}」：${serverText(err)}`);
      return false;
    } finally {
      this.busy.update((s) => {
        const next = new Set(s);
        next.delete(cost.id);
        return next;
      });
    }
  }

  /**
   * The choice of how to share, saved at once. Until the answer comes the
   * switch shows the choice; one that could not be saved goes back to what is saved.
   */
  protected async onHow(cost: Cost, how: string | undefined): Promise<void> {
    if (how === undefined) return;
    this.choosing.update((m) => new Map(m).set(cost.id, how));
    try {
      await this.setSharing(
        cost,
        how === NOT_SHARED
          ? { shared: false }
          : { shared: true, split: Number(how) as SplitMethod },
      );
    } finally {
      this.choosing.update((m) => {
        const next = new Map(m);
        next.delete(cost.id);
        return next;
      });
    }
  }

  protected confirmShare(cost: Cost): void {
    const data: ActionConfirmData = {
      title: `確定「${cost.name}」的分攤？`,
      body: '確定後每個人的分攤金額會定住，並算進他們的應付金額；之後訂單有變動也不會跟著改。已付清的人會出現「應補」。',
      action: '確定分攤',
      run: async () => {
        await this.say(this.manager.confirmCostShare(cost.id));
        this.toast.show(`已確定「${cost.name}」的分攤`);
        await this.afterCostChange();
      },
    };
    this.dialog.open(ActionConfirmDialogComponent, { data });
  }

  protected unconfirmShare(cost: Cost): void {
    this.dialog.open(UiConfirmDialog, {
      data: {
        title: `取消「${cost.name}」的分攤？`,
        body: '每個人的這筆分攤會從應付金額拿掉，回到預估。之後可以再編輯、刪除或重新確定。',
        action: '取消分攤',
        run: async () => {
          await this.say(this.manager.unconfirmCostShare(cost.id));
          await this.afterCostChange();
        },
      },
    });
  }

  /** Runs a call; a failure becomes an Error whose message the dialog shows. */
  private async say<T>(call: Promise<T>): Promise<T> {
    try {
      return await call;
    } catch (err) {
      throw new Error(serverText(err), { cause: err });
    }
  }
}
