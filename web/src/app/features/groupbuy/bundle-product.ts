import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  Injector,
  afterNextRender,
  computed,
  effect,
  inject,
  input,
  signal,
  untracked,
} from '@angular/core';
import { Router } from '@angular/router';

import {
  BundleOpening,
  type Bundle,
  type BundleCount,
  OrderItemStatus,
  type GroupBuy,
  type Order,
  type OwnedBundle,
  type Product,
  type ProductSpec,
} from '../../core/api/gen/buygo/v1/groupbuy_pb';
import { AuthService } from '../../core/auth/auth.service';
import {
  GroupBuyCart,
  claimedQuantity,
  memberPrice,
  type PendingOpening,
} from '../../core/groupbuy/cart';
import { GroupBuyService } from '../../core/groupbuy/groupbuy.service';
import { formatTwd } from '../../core/groupbuy/money-format';
import { contactInit } from '../../core/groupbuy/order-draft';
import {
  bundleErrorMessage,
  orderErrorDetail,
  refusesOpening,
  type BundleNames,
} from '../../core/groupbuy/order-error';
import { UiAlert } from '../../shared/ui/alert/alert';
import { UiButton } from '../../shared/ui/button/button';
import { UiConfirmDialog } from '../../shared/ui/dialog/confirm-dialog';
import { UiDialog } from '../../shared/ui/dialog/dialog.service';
import { UiStepper } from '../../shared/ui/stepper/stepper';
import { UiTag } from '../../shared/ui/tag/tag';
import { UiToastService } from '../../shared/ui/toast/toast.service';
import {
  BUNDLE_TICK_MS,
  SETTLE_REREAD_MS,
  bundleStateText,
  cannotCancelText,
  needsCheckout,
} from './bundle';
import { confirmCancelBundle, type CancelledBundle } from './cancel-bundle-dialog';
import { CANCEL_ORDER_CONFIRM } from './cancel-order-dialog';
import { OpenBundleDialog, type OpenBundleData } from './open-bundle-dialog';
import { isOpen, openBundleCount, vipLead } from './shop';
import { GroupBuyShop } from './shop.store';

/** One holder of a piece as the row writes it. */
interface Holder {
  name: string;
  /** It fell to them as the owner. */
  fallen: boolean;
}

interface PieceRow {
  specId: string;
  name: string;
  price: string;
  total: number;
  taken: number;
  /** What the member has claimed of it here, a waiting claim included. */
  own: number;
  /** The member's claim of it waits for the ordering steps. */
  waiting: boolean;
  /** What a stepper or a button may take it to. */
  min: number;
  max: number;
  holders: Holder[];
  /** Names could not be read for pieces others hold. */
  namesMissing: boolean;
  /** 每人限購 N, once it stops the member. */
  limit: string;
  /** Claimed with a stepper, which writes the limit itself. */
  stepper: boolean;
  /** The self-opened bundle's last claim stays (BD-20). */
  keptAsOwner: boolean;
  /** 第 1 套的 A 款 */
  label: string;
}

interface BundleRow {
  id: string;
  number: number;
  /** 已認領 9 / 12, while claims are taken. */
  tally: string;
  /** 小美, 名稱讀不到, or empty for a guest. */
  owner: string;
  state: string;
  claimable: boolean;
  pieces: PieceRow[];
  owned?: OwnedBundle;
  /** The owner's lines: unclaimed pieces and the three server amounts. */
  ownerLines: string[];
  cannotCancel: string;
}

/**
 * The page of a bundle product under its name: every opened bundle with its
 * pieces, claiming and dropping claims on a named bundle, opening a new one,
 * and the owner's own view of theirs. Counts are public (GetGroupBuy); names
 * are read only for a signed-in reader (ListBundles).
 */
@Component({
  selector: 'app-bundle-product',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiAlert, UiButton, UiStepper, UiTag],
  templateUrl: './bundle-product.html',
  styleUrl: './bundle-product.css',
})
export class BundleProductComponent {
  private readonly auth = inject(AuthService);
  private readonly groupBuys = inject(GroupBuyService);
  private readonly dialogs = inject(UiDialog);
  private readonly toast = inject(UiToastService);
  private readonly router = inject(Router);
  private readonly shop = inject(GroupBuyShop);
  private readonly cart = inject(GroupBuyCart);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private readonly injector = inject(Injector);

  readonly groupBuy = input.required<GroupBuy>();
  readonly product = input.required<Product>();

  private readonly now = signal(new Date());
  protected readonly signedIn = computed(() => this.auth.isAuthenticated());
  protected readonly open = computed(() => isOpen(this.groupBuy(), this.now()));
  private readonly productId = computed(() => this.product().id);

  /** ListBundles; null until read (and always for a guest). */
  private readonly list = signal<readonly Bundle[] | null>(null);
  protected readonly listFailed = signal(false);
  private listGeneration = 0;

  /** The piece being saved, and the quantity its stepper shows meanwhile. */
  protected readonly busy = signal<{ key: string; quantity: number } | null>(null);
  protected readonly failure = signal<{ bundleId: string; text: string } | null>(null);
  private settleTimer: ReturnType<typeof setTimeout> | undefined;
  private rereadAfterDeadline = false;
  /** An unknown opening is being looked up before its dialog is shown. */
  private lookingUp = false;
  private destroyed = false;

  /** The member's order; nothing of it is shown once signed out on this page. */
  private readonly order = computed(() => (this.signedIn() ? this.shop.order() : undefined));
  /** A claim goes through the ordering steps instead of being saved at once. */
  private readonly checkout = computed(() => needsCheckout(this.groupBuy(), this.order()));
  protected readonly openings = computed(() =>
    (this.signedIn() ? this.cart.openings() : [])
      .filter((o) => o.productId === this.productId())
      .map((o) => ({
        id: o.id,
        pieces: o.pieces.map((p) => `${this.specName(p.specId)} ×${p.quantity}`).join('、'),
      })),
  );
  /** Something of this product waits for the ordering steps. */
  protected readonly waiting = computed(
    () =>
      this.signedIn() &&
      (this.openings().length > 0 ||
        this.cart.pendingClaims().some((c) => this.product().specs.some((s) => s.id === c.specId))),
  );

  /** Nothing claimed and nothing owned here yet: the name has not been shown to anyone. */
  private readonly firstTime = computed(() => {
    const order = this.order();
    return !order?.items.some((i) => i.bundleId) && !order?.bundles.length;
  });
  protected readonly bundles = computed(() => this.product().bundle?.bundles ?? []);
  protected readonly rows = computed(() => this.bundles().map((b) => this.row(b)));
  protected readonly canOpen = computed(() => {
    const bundle = this.product().bundle;
    return (
      this.open() &&
      bundle?.opening === BundleOpening.MEMBERS &&
      openBundleCount(this.product()) < bundle.maxBundles &&
      this.openings().length === 0
    );
  });
  /** A member who could open one finds the product full. */
  protected readonly full = computed(() => {
    const bundle = this.product().bundle;
    return this.open() &&
      bundle?.opening === BundleOpening.MEMBERS &&
      openBundleCount(this.product()) >= bundle.maxBundles
      ? `已經開滿 ${bundle.maxBundles} 套了。`
      : '';
  });
  protected readonly emptyWords = computed(() => {
    if (!this.open()) return '還沒有人開套';
    const members = this.product().bundle?.opening === BundleOpening.MEMBERS;
    return `還沒有人開套，${members ? '你可以開第一套' : '等主辦人開'}`;
  });
  protected readonly showNameNote = computed(
    () =>
      this.signedIn() &&
      this.open() &&
      this.firstTime() &&
      (this.canOpen() || this.rows().some((r) => r.claimable)),
  );

  constructor() {
    effect(() => {
      this.productId();
      if (this.signedIn()) untracked(() => void this.readList());
    });
    // Between the deadline and the settlement: look once more in a minute.
    effect(() => {
      const unsettled = !this.open() && this.bundles().some((b) => !b.settled && !b.failed);
      if (!unsettled || this.rereadAfterDeadline) return;
      this.rereadAfterDeadline = true;
      this.settleTimer = setTimeout(() => void this.reread(), SETTLE_REREAD_MS);
    });
    // The list brings a bundle opened with the kept ID: the next one needs another.
    effect(() => {
      for (const b of this.bundles()) {
        untracked(() => this.cart.openingOpened(this.productId(), b.id));
      }
    });
    // An opening sent from an earlier visit was answered: show what became of it.
    let waited: string | undefined;
    effect(() => {
      const sent = this.cart.sentOpening(this.productId())?.id;
      const answered = waited !== undefined && sent === undefined;
      waited = sent;
      if (answered && !this.dialogs.isOpen && !this.lookingUp) untracked(() => void this.reread());
    });
    const clock = setInterval(() => this.now.set(new Date()), BUNDLE_TICK_MS);
    inject(DestroyRef).onDestroy(() => {
      this.destroyed = true;
      clearInterval(clock);
      clearTimeout(this.settleTimer);
    });
  }

  private async readList(): Promise<void> {
    const generation = ++this.listGeneration;
    try {
      const list = await this.groupBuys.listBundles(this.groupBuy().id, this.productId());
      if (generation !== this.listGeneration) return;
      this.list.set(list);
      this.listFailed.set(false);
    } catch {
      if (generation === this.listGeneration) this.listFailed.set(true);
    }
  }

  /** The counts, the member's order and the names, as they are now. */
  protected async reread(): Promise<void> {
    await Promise.all([
      this.shop.load(this.groupBuy().id),
      this.signedIn() ? this.readList() : undefined,
    ]);
  }

  protected retryNames(): void {
    this.listFailed.set(false);
    void this.readList();
  }

  private specName(specId: string): string {
    return this.product().specs.find((s) => s.id === specId)?.name ?? '';
  }

  private names(): BundleNames {
    return {
      piece: (id) => this.specName(id),
      number: (id) => this.bundles().find((b) => b.id === id)?.number,
      max: this.product().bundle?.maxBundles,
    };
  }

  private row(count: BundleCount): BundleRow {
    // Names are for the signed in (BD-43), also after signing out on this page.
    const listed = this.signedIn() ? this.list()?.find((b) => b.id === count.id) : undefined;
    const open = this.open();
    const claimable = open && !count.settled && !count.failed;
    const owned = this.order()?.bundles.find((b) => b.bundleId === count.id);
    const specs = this.product().specs;
    const pieces = specs.map((spec) => this.piece(count, spec, listed, owned, claimable));
    const taken = pieces.reduce((n, p) => n + p.taken, 0);
    const total = pieces.reduce((n, p) => n + p.total, 0);
    let owner = '';
    if (this.signedIn()) {
      owner = listed?.owner?.displayName ?? (this.listFailed() ? '名稱讀不到' : '');
    }
    return {
      id: count.id,
      number: count.number,
      tally: count.settled || count.failed ? '' : `已認領 ${taken} / ${total}`,
      owner,
      state: bundleStateText(count, open),
      claimable,
      pieces,
      owned,
      ownerLines: owned ? this.ownerLines(owned, open) : [],
      cannotCancel: owned ? cannotCancelText(owned, open) : '',
    };
  }

  private piece(
    count: BundleCount,
    spec: ProductSpec,
    listed: Bundle | undefined,
    owned: OwnedBundle | undefined,
    claimable: boolean,
  ): PieceRow {
    const total = spec.bundleQuantity ?? 0;
    const onServer = count.pieces.find((p) => p.specId === spec.id)?.claimed ?? 0;
    const held = claimedQuantity(this.order(), spec.id, count.id);
    const mine = claimable && this.signedIn();
    const own = mine ? this.cart.claimed(spec.id, count.id) : held;
    const taken = onServer + own - held;
    const vip = this.cart.vip();
    const shares = listed?.pieces.find((p) => p.specId === spec.id)?.shares ?? [];
    // While claims are taken the member's own is said by 你認領了, not by name.
    const holders = shares
      .filter((s) => !claimable || !s.person?.me || s.fallback)
      .map((s) => ({
        name: `${s.person?.displayName ?? ''}${s.quantity > 1 ? ` ×${s.quantity}` : ''}`,
        fallen: s.fallback,
      }));
    const limit = spec.perPersonLimit;
    const spare =
      limit === undefined
        ? total
        : Math.max(limit - (this.signedIn() ? this.cart.claimedOfSpec(spec.id) : 0), 0);
    const max = own + Math.max(Math.min(total - taken, spare), 0);
    const ownHere = this.product().specs.reduce(
      (n, s) => n + (mine ? this.cart.claimed(s.id, count.id) : 0),
      0,
    );
    const lastAsOwner = !!owned?.selfOpened && own > 0 && ownHere === own;
    const many = this.signedIn() && total > 1;
    return {
      specId: spec.id,
      name: spec.name,
      price: `${vipLead(spec, vip)}${formatTwd(memberPrice(spec, vip))}`,
      total,
      taken,
      own,
      waiting: own !== held,
      min: lastAsOwner ? 1 : 0,
      max,
      holders,
      namesMissing: this.signedIn() && this.listFailed() && onServer - held > 0,
      limit: spare === 0 && taken < total ? `每人限購 ${limit}` : '',
      stepper: many && (own > 0 || max > 0),
      keptAsOwner: lastAsOwner && (total === 1 || own === 1),
      label: `第 ${count.number} 套的 ${spec.name}`,
    };
  }

  private ownerLines(owned: OwnedBundle, open: boolean): string[] {
    const fall = formatTwd(owned.fallAmount);
    const claimed = formatTwd(owned.claimedAmount);
    const total = formatTwd(owned.ownerTotal);
    let first: string;
    if (owned.settled) {
      const fallen = (this.order()?.items ?? [])
        .filter((i) => i.bundleId === owned.bundleId && i.bundleFallback)
        .reduce((n, i) => n + i.quantity, 0);
      first = `沒人認領、歸你的：${fallen} 個，${fall}。`;
    } else if (open) {
      first = `截止時沒人認領的會歸你：${owned.unclaimed} 個，${fall}。`;
    } else {
      first = `正在結算，會歸你 ${owned.unclaimed} 個，${fall}`;
    }
    const basis = owned.settled ? '' : '照現在的認領，';
    return [first, `你認領的 ${claimed}，加上歸你的，${basis}這一套你要付 ${total}。`];
  }

  private login(): void {
    this.cart.stash('');
    const redirect = `/g/${this.groupBuy().id}/p/${this.productId()}`;
    void this.router.navigate(['/login'], { queryParams: { redirect } });
  }

  /**
   * Takes the member's claim of a piece in a bundle to `quantity`. Where the
   * claim lives decides: what only waits in the cart is changed there; what
   * the server holds is dropped there at once. More of it is saved at once,
   * or kept when it has to go through the ordering steps.
   */
  protected async claim(bundle: BundleRow, piece: PieceRow, quantity: number): Promise<void> {
    if (!this.signedIn()) {
      this.login();
      return;
    }
    if (quantity === piece.own || this.busy()) return;
    this.failure.set(null);
    const order = this.order();
    const held = claimedQuantity(order, piece.specId, bundle.id);
    const onlyWaiting = quantity === held || (quantity > held && quantity < piece.own);
    if (!order || onlyWaiting || (quantity > held && this.checkout())) {
      const focused = this.focusedControl();
      this.cart.setClaim(piece.specId, bundle.id, quantity);
      this.refocus(focused, bundle.id, piece.specId);
      return;
    }
    if (quantity === 0 && this.isAllOfTheOrder(order, piece.specId, bundle.id)) {
      this.cancelByDropping(bundle, piece);
      return;
    }
    const focused = this.focusedControl();
    this.busy.set({ key: `${bundle.id}|${piece.specId}`, quantity });
    try {
      await this.saveClaim(bundle.id, piece.specId, quantity);
      this.toast.show(`${quantity > piece.own ? '已認領' : '已取消認領'} ${piece.name}`);
    } catch (err) {
      const text = bundleErrorMessage(err, this.names());
      this.failure.set({ bundleId: bundle.id, text });
      // The row changes under the member: said aloud as well.
      if (orderErrorDetail(err)?.reason === 'QUANTITY_EXCEEDED') this.toast.error(text);
    }
    // Also after a refusal or a lost answer: what is shown has to be the server's.
    await this.reread();
    this.busy.set(null);
    this.refocus(focused, bundle.id, piece.specId);
  }

  /** Saves that one line; whether the order went with it. */
  private async saveClaim(bundleId: string, specId: string, quantity: number): Promise<boolean> {
    const res = await this.groupBuys.saveMyOrder({
      groupBuyId: this.groupBuy().id,
      items: [{ specId, bundleId, quantity }],
      contact: this.contact(),
    });
    this.saved(res.order);
    // Nothing of this line waits any more.
    this.cart.setClaim(specId, bundleId, claimedQuantity(res.order, specId, bundleId));
    return res.cancelled;
  }

  /** Whether dropping the claim leaves the order without a line, which cancels it (OR-13). */
  private isAllOfTheOrder(order: Order, specId: string, bundleId: string): boolean {
    return (
      order.bundles.length === 0 &&
      order.items.every(
        (i) =>
          i.specId === specId && i.bundleId === bundleId && i.status !== OrderItemStatus.FAILED,
      )
    );
  }

  /** Asked as cancelling the order is, and done by the same one-line save. */
  private cancelByDropping(bundle: BundleRow, piece: PieceRow): void {
    if (this.dialogs.isOpen) return;
    let cancelled: boolean | undefined;
    const data = {
      ...CANCEL_ORDER_CONFIRM,
      run: async () => {
        try {
          cancelled = await this.saveClaim(bundle.id, piece.specId, 0);
        } catch (err) {
          void this.reread();
          throw new Error(bundleErrorMessage(err, this.names()), { cause: err });
        }
      },
    };
    const focused = this.focusedControl();
    this.dialogs.open(UiConfirmDialog, { data }).closed.subscribe(async () => {
      if (cancelled === undefined) return;
      this.toast.show(cancelled ? '已取消訂單' : `已取消認領 ${piece.name}`);
      // The dialog gives focus back to a button that is gone by now.
      await this.reread();
      this.refocus(focused, bundle.id, piece.specId);
    });
  }

  /**
   * Which control of a piece's row has keyboard focus and may be about to
   * lose it: its place in the stepper, or -1 for the row's one button.
   */
  private focusedControl(): number | undefined {
    const now = document.activeElement;
    const row = now?.closest<HTMLElement>('[data-piece]');
    return row ? stepperControls(row).findIndex((c) => c === now) : undefined;
  }

  /**
   * Puts focus back on the pressed control. Where that is off, the stepper's
   * number stands in, never the opposite button; where it is gone, the button
   * that took its place, or the row.
   */
  private refocus(wanted: number | undefined, bundleId: string, specId: string): void {
    if (wanted === undefined || this.destroyed) return;
    afterNextRender(
      () => {
        const now = document.activeElement;
        const row = this.host.querySelector<HTMLElement>(
          `[data-bundle="${bundleId}"] [data-piece="${specId}"]`,
        );
        // Not if the member moved elsewhere meanwhile.
        if (!row || (now && now !== document.body && !row.contains(now))) return;
        const controls = stepperControls(row);
        const target =
          [controls[wanted], controls[1]].find((c) => c && !c.disabled) ??
          row.querySelector<HTMLElement>('button:not([disabled])') ??
          row;
        target.focus();
      },
      { injector: this.injector },
    );
  }

  private contact() {
    const c = this.order()?.contact;
    return contactInit({
      platform: c?.platform ?? 0,
      handle: c?.handle ?? '',
      note: c?.note ?? '',
    });
  }

  private saved(order: Parameters<GroupBuyShop['setOrder']>[0]): void {
    // A late answer may find another group buy on screen.
    if (this.shop.groupBuy()?.id !== this.groupBuy().id) return;
    this.shop.setOrder(order);
    this.cart.updateOrder(order, this.open());
  }

  /** The member's order, when the bundle with that ID is there and theirs. Rejects unread. */
  private async findOpened(opening: PendingOpening): Promise<{ order?: Order } | undefined> {
    const groupBuyId = this.groupBuy().id;
    const [list, order] = await Promise.all([
      this.groupBuys.listBundles(groupBuyId, opening.productId),
      this.groupBuys.getMyGroupBuyOrder(groupBuyId),
    ]);
    return list.some((b) => b.id === opening.id && b.owner?.me) ? { order } : undefined;
  }

  private opened(opening: PendingOpening, order: Order | undefined): void {
    this.saved(order);
    this.cart.openingOpened(opening.productId, opening.id);
  }

  /**
   * Reads what became of an opening that was sent. Whether it is open; when
   * the read shows it is not, and no try is still out, the choice is free.
   */
  private async lookUp(opening: PendingOpening): Promise<boolean> {
    const mark = this.cart.readMark(opening.id);
    try {
      const found = await this.findOpened(opening);
      if (found) this.opened(opening, found.order);
      else this.cart.openingAbsent(opening.id, mark);
    } catch {
      // Unread: as unknown as before.
    }
    return this.cart.isOpened(opening.id);
  }

  protected async openNew(): Promise<void> {
    if (!this.signedIn()) {
      this.login();
      return;
    }
    if (this.dialogs.isOpen || this.lookingUp) return;
    const product = this.product();
    const earlier = this.cart.sentOpening(product.id);
    if (earlier) {
      this.lookingUp = true;
      const open = await this.lookUp(earlier);
      this.lookingUp = false;
      if (this.destroyed || this.dialogs.isOpen) return;
      if (open) {
        this.toast.show('已開新的一套');
        void this.reread();
        return;
      }
    }
    const vip = this.cart.vip();
    // The same ID for every try from here, so a lost answer opens nothing twice (BD-10).
    const id = this.cart.sentOpening(product.id)?.id ?? this.cart.openingId(product.id);
    const checkout = this.checkout();
    const data: OpenBundleData = {
      pieces: product.specs.map((s) => {
        const total = s.bundleQuantity ?? 0;
        const limit = s.perPersonLimit;
        const spare =
          limit === undefined ? total : Math.max(limit - this.cart.claimedOfSpec(s.id), 0);
        return {
          specId: s.id,
          name: s.name,
          price: memberPrice(s, vip),
          max: Math.min(total, spare),
          maxReason: spare < total ? `每人限購 ${limit}` : '',
        };
      }),
      bundlePrice: memberPrice(
        {
          priceFinal: product.bundle?.priceTotal ?? 0n,
          vipPriceFinal: product.bundle?.vipPriceTotal,
        },
        vip,
      ),
      firstTime: this.firstTime(),
      sent: computed(() => this.cart.sentOpening(product.id)?.pieces),
      opened: computed(() => this.cart.isOpened(id)),
      run: async (pieces) => {
        // An earlier try's answer came, or the order shows the bundle: nothing is left to open.
        this.cart.settleStanding();
        if (this.cart.isOpened(id)) return;
        // While an earlier try is unknown, only that very request goes again.
        const opening = this.cart.sentOpening(product.id) ?? {
          id,
          productId: product.id,
          pieces: pieces.map((p) => ({ ...p })),
        };
        if (checkout) {
          this.cart.addOpening(opening);
          this.cart.forgetOpeningId(product.id, id);
          return;
        }
        const sending = this.cart.sendOpening(opening);
        try {
          const res = await this.groupBuys.saveMyOrder({
            groupBuyId: this.groupBuy().id,
            items: [],
            openBundles: [sending],
            contact: this.contact(),
          });
          this.opened(opening, res.order);
        } catch (err) {
          this.cart.openingSettled(opening.id, refusesOpening(err));
          const free = !this.cart.sentOpening(product.id);
          if (this.cart.isOpened(id) || (!free && (await this.lookUp(opening)))) return;
          throw new Error(bundleErrorMessage(err, this.names()), { cause: err });
        }
      },
    };
    this.failure.set(null);
    const options = { data, size: 'form' as const, sheetOnPhone: true };
    this.dialogs.open(OpenBundleDialog, options).closed.subscribe(() => {
      // Closed by leaving the page: the next one reads for itself.
      if (this.destroyed) return;
      if (this.cart.isOpened(id)) this.toast.show('已開新的一套');
      void this.reread();
    });
  }

  protected removeOpening(id: string): void {
    this.cart.removeOpening(id);
  }

  protected cancel(owned: OwnedBundle): void {
    const order = this.order();
    if (!order || this.dialogs.isOpen) return;
    let result: CancelledBundle | undefined;
    confirmCancelBundle(
      this.dialogs,
      this.groupBuys,
      order,
      owned,
      (r) => (result = r),
      () => void this.reread(),
    ).subscribe(() => {
      if (!result) return;
      this.saved(result.order);
      this.toast.show(result.cancelled ? '已取消這一套與訂單' : '已取消這一套');
      void this.reread();
    });
  }
}

/** 減少, the number and 增加 of a row's stepper; empty without one. */
function stepperControls(row: HTMLElement): (HTMLButtonElement | HTMLInputElement)[] {
  return [
    ...row.querySelectorAll<HTMLButtonElement | HTMLInputElement>('ui-stepper :is(button, input)'),
  ];
}
