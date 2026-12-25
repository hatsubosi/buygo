import {
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  computed,
  ElementRef,
  inject,
  Injector,
  input,
  type OnInit,
  output,
  signal,
} from '@angular/core';

import type { Bundle, Product } from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { OrderItemStatus as S } from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { GroupBuyService } from '../../../../core/groupbuy/groupbuy.service';
import { formatTwd } from '../../../../core/groupbuy/money-format';
import { ManagerService } from '../../../../core/manager/manager.service';
import { FavoritesService } from '../../../../core/user/favorites.service';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiDialog } from '../../../../shared/ui/dialog/dialog.service';
import { UiSheet } from '../../../../shared/ui/sheet/sheet';
import { UiSkeleton } from '../../../../shared/ui/skeleton/skeleton';
import {
  UiStationNames,
  UiStations,
  type UiStation,
} from '../../../../shared/ui/stations/stations';
import { UiEmpty, UiLoadError } from '../../../../shared/ui/state-card/state-card';
import { UiTag, type UiTagTone } from '../../../../shared/ui/tag/tag';
import { UiToastService } from '../../../../shared/ui/toast/toast.service';
import { loadErrorReason } from '../../../../shared/utils/rpc-error';
import { STATUS_LABELS, STOP_NAMES, stationsOf } from '../progress/progress.store';
import { AdvanceDialogComponent, type AdvanceDialogData } from './advance-dialog';
import {
  type BundleData,
  type BundleState,
  canFailBundle,
  pieceCount,
  pieceName,
  piecesAt,
  readBundles,
  STATE_LABELS,
  stateOf,
  tally,
  named,
} from './bundle-view';
import { FailDialogComponent, type FailDialogData } from './fail-dialog';
import { MoveDialogComponent, type MoveDialogData } from './move-dialog';
import { OwnerDialogComponent, type OwnerDialogData } from './owner-dialog';

const TONES: Record<BundleState, UiTagTone> = {
  failed: 'danger',
  ordered: 'done',
  settled: 'closed',
  open: 'selected',
  settling: 'warn',
};

interface Row {
  key: string;
  piece: string;
  quantity: number;
  amount: string;
  who: string;
  fallen: boolean;
  status: string;
  /** The line's ID when it can be moved to somebody else. */
  move: string;
}

interface Card {
  bundle: Bundle;
  title: string;
  /** 「公仔盒 第 1 套」: names the card and its buttons apart from another product's. */
  name: string;
  summary: string;
  state: BundleState;
  stations: UiStation[];
  none: string;
  rows: Row[];
  total: string;
  canChange: boolean;
  canOrder: boolean;
  canAdvance: boolean;
  canFail: boolean;
}

function cardOf(b: Bundle, product: Product | undefined, open: boolean): Card {
  const state = stateOf(b, open);
  const { claimed, total } = tally(b);
  const owner = b.owner?.displayName ?? '';
  const settled = !!b.settledAt;
  const fallen = b.pieces.reduce(
    (n, p) => n + p.shares.reduce((m, s) => m + (s.fallback ? s.quantity : 0), 0),
    0,
  );
  const rest =
    state === 'failed'
      ? ''
      : settled
        ? fallen > 0
          ? ` · 歸主人 ${fallen} 個`
          : ''
        : b.unclaimed > 0
          ? ` · 沒人認領 ${b.unclaimed} 個歸主人`
          : '';
  const rows: Row[] = [];
  for (const p of b.pieces) {
    const piece = pieceName(product, p.specId);
    for (const s of p.shares) {
      rows.push({
        key: s.orderItemId,
        piece,
        quantity: s.quantity,
        amount: s.amount === undefined ? '整單結算' : formatTwd(s.amount),
        who: s.person?.displayName ?? '',
        fallen: s.fallback,
        status: STATUS_LABELS[b.failedAt ? S.FAILED : s.status],
        move:
          settled && !b.orderedAt && !b.failedAt && s.status === S.UNORDERED ? s.orderItemId : '',
      });
    }
    if (p.unclaimed > 0) {
      rows.push({
        key: `unclaimed-${p.specId}`,
        piece,
        quantity: p.unclaimed,
        amount: '—',
        who: '還沒有人認領',
        fallen: false,
        status: '',
        move: '',
      });
    }
  }
  const live = state !== 'failed';
  return {
    bundle: b,
    title: `第 ${b.number} 套`,
    name: `${product?.name ?? ''} 第 ${b.number} 套`,
    summary: `主人 ${owner} · 認領 ${claimed} / ${total}${rest}`,
    state,
    stations: stationsOf((status) => pieceCount(piecesAt(b, status))),
    // What a screen reader says of a bundle with no piece at any stop.
    none: state === 'failed' ? '失敗' : '未下單',
    rows,
    total:
      b.ownerTotal === undefined
        ? ''
        : `主人${named(owner)}在這一套：自己認領 ${formatTwd(b.claimedAmount ?? 0n)}，沒人認領的 ${formatTwd(
            b.fallAmount ?? 0n,
          )}，共 ${formatTwd(b.ownerTotal)}`,
    canChange: live && !b.orderedAt,
    canOrder: live && !b.orderedAt,
    canAdvance: live && !!b.orderedAt,
    canFail: canFailBundle(b),
  };
}

/**
 * The bundle products on 到貨進度: one block per product, one card per opened
 * bundle, and what is done to a whole bundle (BD-33 to BD-39).
 */
@Component({
  selector: 'app-bundle-section',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiButton, UiEmpty, UiLoadError, UiSheet, UiSkeleton, UiStationNames, UiStations, UiTag],
  templateUrl: './bundle-section.html',
  styleUrl: './bundle-section.css',
})
export class BundleSectionComponent implements OnInit {
  private readonly manager = inject(ManagerService);
  private readonly groupBuys = inject(GroupBuyService);
  private readonly favorites = inject(FavoritesService);
  private readonly dialog = inject(UiDialog);
  private readonly toast = inject(UiToastService);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly injector = inject(Injector);

  readonly groupBuyId = input.required<string>();
  /** An archived group buy: everything is read only. */
  readonly archived = input(false);
  /** A write was made: the page reads its own figures again. */
  readonly changed = output<void>();

  protected readonly stationNames = STOP_NAMES;
  protected readonly data = signal<BundleData | null>(null);
  protected readonly loadFailed = signal('');
  protected readonly expanded = signal(new Set<string>());

  protected readonly blocks = computed(() => {
    const data = this.data();
    if (!data) return [];
    return data.products.map((product) => {
      const cards = data.bundles
        .filter((b) => b.productId === product.id)
        .map((b) => cardOf(b, product, data.open));
      const live = cards.filter((c) => c.state !== 'failed').length;
      const max = product.bundle?.maxBundles ?? 0;
      return {
        product,
        cards,
        count: `已開 ${live} / 最多 ${max} 套`,
        canOpen: data.open && live < max,
        /** A bundle still to be ordered or moved on. */
        movable: cards.filter((c) => c.canOrder || c.canAdvance).map((c) => c.bundle.id),
      };
    });
  });

  ngOnInit(): void {
    void this.load();
  }

  /** Reads again; the cards on screen stay until the answer arrives. */
  protected async load(): Promise<void> {
    this.loadFailed.set('');
    try {
      this.data.set(await this.read());
    } catch (err) {
      this.data.set(null);
      this.loadFailed.set(loadErrorReason(err));
    }
  }

  protected tone(state: BundleState): UiTagTone {
    return TONES[state];
  }

  protected label(state: BundleState): string {
    return STATE_LABELS[state];
  }

  protected toggle(id: string): void {
    this.expanded.update((set) => {
      const next = new Set(set);
      if (!next.delete(id)) next.add(id);
      return next;
    });
  }

  private readonly read = () => readBundles(this.groupBuys, this.groupBuyId());

  private numbers(): ReadonlyMap<string, number> {
    return new Map((this.data()?.bundles ?? []).map((b) => [b.id, b.number]));
  }

  private readonly lookupUser = (id: string) => this.favorites.lookupUser(id);
  private readonly preview: OwnerDialogData['preview'] = (req) =>
    this.manager.previewBundleChange(req);

  protected appoint(product: Product): void {
    const taken = (this.data()?.bundles ?? []).filter((b) => b.productId === product.id);
    this.owner({
      mode: 'appoint',
      productId: product.id,
      bundleId: '',
      number: Math.max(0, ...taken.map((b) => b.number)) + 1,
    });
  }

  protected changeOwner(b: Bundle): void {
    this.owner({
      mode: 'change',
      productId: b.productId,
      bundleId: b.id,
      number: b.number,
      bundle: b,
    });
  }

  private owner(
    of: Pick<OwnerDialogData, 'mode' | 'productId' | 'bundleId' | 'number' | 'bundle'>,
  ): void {
    const data: OwnerDialogData = {
      ...of,
      read: this.read,
      lookupUser: this.lookupUser,
      preview: this.preview,
      open: (req) => this.manager.openBundle(req),
      change: (req) => this.manager.changeBundleOwner(req),
    };
    this.show(
      OwnerDialogComponent,
      data,
      of.bundleId,
      of.mode === 'appoint' ? '已開新的一套' : '已換主人',
    );
  }

  protected move(b: Bundle, orderItemId: string): void {
    const data: MoveDialogData = {
      bundleId: b.id,
      number: b.number,
      orderItemId,
      read: this.read,
      lookupUser: this.lookupUser,
      preview: this.preview,
      move: (req) => this.manager.moveBundleItem(req),
    };
    this.show(MoveDialogComponent, data, b.id, '已移過去');
  }

  protected advance(bundleIds: readonly string[], order: boolean): void {
    const data: AdvanceDialogData = {
      groupBuyId: this.groupBuyId(),
      bundleIds,
      order,
      numbers: this.numbers(),
      read: this.read,
      advance: (req) => this.manager.advanceBundles(req),
    };
    this.show(AdvanceDialogComponent, data, bundleIds[0] ?? '', order ? '已下單' : '已推進');
  }

  protected fail(b: Bundle): void {
    const data: FailDialogData = {
      bundleId: b.id,
      number: b.number,
      read: async () => {
        const [bundles, costs] = await Promise.all([
          this.read(),
          this.manager.listCosts(this.groupBuyId()),
        ]);
        return { ...bundles, confirmedShare: costs.costs.some((c) => !!c.shareConfirmedAt) };
      },
      fail: (req) => this.manager.failBundle(req),
    };
    this.show(FailDialogComponent, data, b.id, '已標成失敗');
  }

  /**
   * Opens a dialog; after it closes the cards are read again, whether or not
   * it wrote (a refused write means they are stale). The dialog gives focus
   * back to the button that opened it; when that button is gone, the bundle's
   * card takes it.
   */
  private show<C, D>(
    component: new (...args: never[]) => C,
    data: D,
    bundleId: string,
    done: string,
  ): void {
    this.dialog
      .open<C, D, boolean>(component as never, { data, size: 'form', fullOnPhone: true })
      .closed.subscribe(async (saved) => {
        if (saved) this.toast.show(done);
        await this.load();
        if (saved) this.changed.emit();
        afterNextRender(
          () => {
            if (document.activeElement && document.activeElement !== document.body) return;
            const root = this.host.nativeElement;
            (
              root.querySelector<HTMLElement>(`[data-bundle="${bundleId}"] button`) ??
              root.querySelector<HTMLElement>('button')
            )?.focus();
          },
          { injector: this.injector },
        );
      });
  }
}
