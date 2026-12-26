import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  type OnInit,
  signal,
} from '@angular/core';
import { toSignal } from '@angular/core/rxjs-interop';
import { FormControl, FormGroup, ReactiveFormsModule } from '@angular/forms';
import { ActivatedRoute, Router } from '@angular/router';
import { Code, ConnectError } from '@connectrpc/connect';
import {
  ContactPlatform,
  LifecycleStatus,
  type UserRef,
} from '../../../../core/api/gen/buygo/v1/common_pb';
import {
  type GroupBuy,
  type Order,
  type OrderAdjustment,
  type TrackingNumber,
  type OrderItem,
  PricingMode,
  type Product,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { MAX_ITEM_QUANTITY } from '../../../../core/groupbuy/cart';
import { ITEM_UNORDERED } from '../../../../core/groupbuy/enum-values';
import { GroupBuyService } from '../../../../core/groupbuy/groupbuy.service';
import { formatTwd } from '../../../../core/groupbuy/money-format';
import { contactInit } from '../../../../core/groupbuy/order-draft';
import { orderErrorMessage } from '../../../../core/groupbuy/order-error';
import { inSubItemOrder } from '../../../../core/groupbuy/sub-item-order';
import { UiKeptTextComponent } from '../../../../shared/ui/kept-text/kept-text';
import { ManagerService } from '../../../../core/manager/manager.service';
import { FavoritesService } from '../../../../core/user/favorites.service';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiColumns } from '../../../../shared/ui/columns/columns';
import { UiConfirmDialog } from '../../../../shared/ui/dialog/confirm-dialog';
import { UiDialog } from '../../../../shared/ui/dialog/dialog.service';
import { UiField, UiInput } from '../../../../shared/ui/field/field';
import { UiPage, UiPageHeader } from '../../../../shared/ui/page/page';
import { UiSaveBar } from '../../../../shared/ui/save-bar/save-bar';
import { UiSheet } from '../../../../shared/ui/sheet/sheet';
import { isOpen } from '../../../groupbuy/shop';
import { TrackingNumbersComponent, type TrackingTarget } from '../tracking/tracking-numbers';
import { UiSkeleton } from '../../../../shared/ui/skeleton/skeleton';
import { UiLoadError, UiNotFound } from '../../../../shared/ui/state-card/state-card';
import { UiStepper } from '../../../../shared/ui/stepper/stepper';
import { UiTag } from '../../../../shared/ui/tag/tag';
import { UiToastService } from '../../../../shared/ui/toast/toast.service';
import { parseAmount } from '../../../../shared/utils/amount';
import { loadErrorReason, rpcErrorText } from '../../../../shared/utils/rpc-error';
import {
  CONTACT_PLATFORMS,
  contactErrors,
  platformLabel,
  type ContactField,
  RECIPIENT_CLEARED,
  recipientCleared,
} from '../../../groupbuy/checkout';
import { balance, ITEM_STATUS } from '../../../groupbuy/my-order';
import { groupBuyIdOf } from '../progress/group-buy-id';
import { AddProductsDialogComponent, type AddProductsData } from './add-products-dialog';
import { FailItemDialogComponent, type FailItemData } from './fail-item-dialog';
import {
  adjustmentErrors,
  amountLines,
  canFail,
  contactChanged,
  contactDraft,
  desiredItems,
  lockedBySpec,
  orderedItems,
  itemPriceLines,
  overLimitText,
  owesMoney,
  paymentBar,
  paymentRows,
  pickupCell,
  pickupHeadline,
  specIndex,
  specLabel,
  unorderedBySpec,
  bundleGroups,
  claimKey,
  claimsOf,
  desiredClaims,
  type PaymentRow,
} from './order-view';
import {
  PaymentDecisionDialogComponent,
  type PaymentDecisionData,
} from './payment-decision-dialog';
import { PickupDialogComponent, type PickupDialogData } from './pickup-dialog';
import { RecordPaymentDialogComponent, type RecordPaymentData } from './record-payment-dialog';

/** Orders read per page while looking for someone's order. */
const LOOKUP_PAGE = 100;

/**
 * /manage/g/:id/orders/:orderId and /orders/new:
 * the manager's view of one member's order. Ordered items stay as they are
 * (only 標為失敗); unordered pieces, the contact and new products are saved
 * together with AdjustOrder; the pickup, adjustments and payments save on
 * their own. On /new, a user ID is looked up first; someone who already has
 * an order is sent to it.
 */
/**
 * A row's unit price: what its lines are at, and for an increase what the
 * added pieces will be at where that differs. Without a line, the latter.
 */
function rowPrice(held: string, added: string, adding: boolean): string {
  if (!held) return added;
  return adding && added && added !== held ? `${held}，新增 ${added}` : held;
}

@Component({
  selector: 'app-adjust-order-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    UiKeptTextComponent,
    ReactiveFormsModule,
    UiButton,
    UiColumns,
    UiField,
    UiInput,
    UiLoadError,
    UiNotFound,
    UiPage,
    UiPageHeader,
    TrackingNumbersComponent,
    UiSaveBar,
    UiSheet,
    UiSkeleton,
    UiStepper,
    UiTag,
  ],
  templateUrl: './adjust-order-page.component.html',
  styleUrl: './adjust-order-page.component.css',
})
export class AdjustOrderPageComponent implements OnInit {
  private readonly manager = inject(ManagerService);
  private readonly groupBuys = inject(GroupBuyService);
  private readonly favorites = inject(FavoritesService);
  private readonly dialog = inject(UiDialog);
  private readonly toast = inject(UiToastService);
  private readonly router = inject(Router);
  private readonly route = inject(ActivatedRoute);

  protected readonly id = groupBuyIdOf(this.route);
  private readonly orderId = this.route.snapshot.paramMap.get('orderId');
  /** /orders/new: no order until the user is looked up and the first save. */
  protected readonly isNew = !this.orderId;
  protected readonly platforms = CONTACT_PLATFORMS;
  /** A line holds at most this many; stock and 每人限購 only warn here. */
  protected readonly maxQuantity = MAX_ITEM_QUANTITY;

  protected readonly loading = signal(true);
  protected readonly loadFailed = signal<{ reason: string } | null>(null);
  protected readonly notFound = signal(false);
  /** No such group buy: the head's 「我經營的」 is the only way back. */
  protected readonly groupMissing = computed(() => this.manager.frameFailure() === 'missing');
  protected readonly groupBuy = signal<GroupBuy | null>(null);
  private readonly listed = signal<readonly Product[]>([]);
  private readonly proposed = signal<readonly Product[]>([]);
  /** The group buy's VIPs, read only while it has a VIP rate (VP-07). */
  private readonly vipIds = signal<ReadonlySet<string>>(new Set());
  /** The order's member is one: the prices on screen are theirs, not mine. */
  private readonly memberIsVip = computed(() => this.vipIds().has(this.user()?.id ?? ''));
  protected readonly order = signal<Order | null>(null);
  /** The member: the order's user, or the one looked up on /new. */
  protected readonly user = signal<UserRef | null>(null);
  /**
   * What can be on this order: the listed products and the member's own
   * proposed ones, so that one taken off can be put back.
   */
  protected readonly products = computed<readonly Product[]>(() => [
    ...this.listed(),
    ...this.proposed().filter((p) => p.proposer?.id === this.user()?.id),
  ]);

  // --- /new: looking someone up. ---
  protected readonly userIdControl = new FormControl('', { nonNullable: true });
  protected readonly looking = signal(false);
  protected readonly lookupError = signal('');

  // --- The AdjustOrder draft. ---
  /** Unordered pieces per spec as they will be saved. */
  protected readonly draft = signal<ReadonlyMap<string, number>>(new Map());
  protected readonly contactForm = new FormGroup({
    platform: new FormControl(ContactPlatform.UNSPECIFIED, { nonNullable: true }),
    handle: new FormControl('', { nonNullable: true }),
    note: new FormControl('', { nonNullable: true }),
  });
  private readonly contactValue = toSignal(this.contactForm.valueChanges, {
    initialValue: this.contactForm.getRawValue(),
  });
  protected readonly saving = signal(false);
  protected readonly saveError = signal('');
  private readonly saveTried = signal(false);
  /** Specs past the per-person limit after the last save. */
  protected readonly overLimitNote = signal('');

  // --- Adjustments. ---
  protected readonly adjustmentForm = new FormGroup({
    label: new FormControl('', { nonNullable: true }),
    amount: new FormControl('', { nonNullable: true }),
  });
  private readonly adjustmentValue = toSignal(this.adjustmentForm.valueChanges, {
    initialValue: this.adjustmentForm.getRawValue(),
  });
  /** The adjustment being edited in the form; null adds a new one. */
  protected readonly editing = signal<OrderAdjustment | null>(null);
  protected readonly adjustmentTried = signal(false);
  protected readonly adjustmentSaving = signal(false);
  protected readonly adjustmentError = signal('');

  protected readonly archived = computed(
    () => this.groupBuy()?.effectiveStatus === LifecycleStatus.ARCHIVED,
  );
  private readonly index = computed(() => specIndex(this.products(), this.memberIsVip()));
  private readonly showPrice = computed(
    () => this.groupBuy()?.settings?.pricingMode !== PricingMode.WHOLE_ORDER,
  );
  /** The adjust screen shows once there is an order, or someone looked up on /new. */
  protected readonly ready = computed(() => !!this.order() || (this.isNew && !!this.user()));

  protected readonly title = computed(() => `調整${this.user()?.displayName ?? ''}的訂單`);
  /** The page's heading: the lookup step, then whose order it is; nothing while reading. */
  protected readonly heading = computed(() => {
    if (this.loading() || this.notFound() || this.loadFailed()) return null;
    if (!this.isNew) return this.ready() ? this.title() : null;
    const name = this.user()?.displayName;
    return this.user() ? `替${name ?? ''}建單` : '替別人建單';
  });
  /** 「LINE・ming・店到店・7-ELEVEN 松江門市」 under the title. */
  protected readonly headLine = computed(() => {
    const c = this.order()?.contact;
    const o = this.order();
    return [
      c ? `${platformLabel(c.platform)}・${c.handle}` : '',
      o ? pickupHeadline(this.groupBuy(), o) : '',
    ]
      .filter(Boolean)
      .join('・');
  });
  protected readonly pickup = computed(() => {
    const o = this.order();
    return o ? pickupCell(this.groupBuy(), o) : null;
  });
  /** Says so when the recipient was cleared (GB-22), else empty. */
  protected readonly cleared = computed(() =>
    recipientCleared(this.order()?.pickup) ? RECIPIENT_CLEARED : '',
  );
  protected readonly noNotice = computed(
    () => !!this.groupBuy()?.settings?.noticeText.trim() && !this.order()?.noticeAgreedAt,
  );

  protected readonly orderedRows = computed(() =>
    orderedItems(this.order())
      .filter((item) => !item.bundleId)
      .map((item) => ({
        item,
        name: this.itemName(item),
        ...(this.showPrice() ? itemPriceLines(item) : { unit: '', subtotal: '' }),
        status: ITEM_STATUS[item.status],
        canFail: canFail(item) && !this.archived(),
      })),
  );

  protected readonly unorderedRows = computed(() => {
    const before = unorderedBySpec(this.order());
    const locked = lockedBySpec(this.order());
    const draft = this.draft();
    const specs = [...new Set([...before.keys(), ...draft.keys()])];
    return specs.map((specId) => {
      const info = this.index().get(specId);
      const quantity = draft.get(specId) ?? 0;
      const was = before.get(specId) ?? 0;
      const added =
        info?.price === undefined ? '' : (info.vipPrice ? 'VIP 價 ' : '') + formatTwd(info.price);
      return {
        specId,
        name: specLabel(info, this.nameFromOrder(specId)),
        price: this.showPrice() ? rowPrice(this.heldPrices(specId), added, quantity > was) : '',
        quantity,
        changed: quantity !== was,
        warning: overLimitText(info, (locked.get(specId) ?? 0) + quantity),
      };
    });
  });

  /** Claims per bundle and sub-item as they will be saved. */
  protected readonly claimDraft = signal<ReadonlyMap<string, number>>(new Map());

  /**
   * The order's lines in bundles, one group per bundle. A claim can be changed
   * while its bundle is unsettled and the group buy takes orders (BD-40);
   * otherwise every line is listed as it is, the fallen ones marked.
   */
  protected readonly bundles = computed(() => {
    const gb = this.groupBuy();
    const open = !!gb && isOpen(gb, new Date()) && !this.archived();
    const draft = this.claimDraft();
    const before = claimsOf(this.order());
    return bundleGroups(this.order()).map((group) => {
      const product = this.listed().find((p) => p.id === group.productId);
      const count = product?.bundle?.bundles.find((b) => b.id === group.bundleId);
      const editable = open && !!count && !count.settled && !count.failed;
      const seen = new Set<string>();
      const rows = inSubItemOrder(group.lines, this.listed()).flatMap((item) => {
        const key = claimKey(item);
        const claim = editable && item.status === ITEM_UNORDERED && !item.bundleFallback;
        if (claim && seen.has(key)) return [];
        if (claim) seen.add(key);
        const spec = product?.specs.find((s) => s.id === item.specId);
        const taken = count?.pieces.find((p) => p.specId === item.specId)?.claimed ?? 0;
        const was = before.get(key) ?? 0;
        return [
          {
            item,
            key,
            name: this.itemName(item),
            // Shown on the row: the group's heading names the product and the set.
            piece: item.specName || this.itemName(item),
            ...(this.showPrice() ? itemPriceLines(item) : { unit: '', subtotal: '' }),
            status: ITEM_STATUS[item.status],
            claim,
            quantity: claim ? (draft.get(key) ?? 0) : item.quantity,
            max: was + Math.max((spec?.bundleQuantity ?? 0) - taken, 0),
            changed: claim && (draft.get(key) ?? 0) !== was,
          },
        ];
      });
      return {
        id: group.bundleId,
        title: `${group.productName} 第 ${group.number} 套`,
        rows,
        moveHint: !editable && group.lines.some((i) => i.status === ITEM_UNORDERED),
      };
    });
  });

  /** Follows the sentence of an empty block when the order has bundle lines. */
  protected readonly bundleHint = computed(() =>
    this.bundles().length > 0 ? '套組的在下面「套組的明細」。' : '',
  );

  protected setClaim(key: string, quantity: number): void {
    this.claimDraft.update((d) => new Map(d).set(key, Math.max(0, Math.trunc(quantity) || 0)));
  }

  private readonly changes = computed(() => [
    ...desiredItems(this.order(), this.draft()),
    ...desiredClaims(this.order(), this.claimDraft()),
  ]);
  private readonly contactErrors = computed(() => {
    this.contactValue();
    return contactErrors(this.contactForm.getRawValue());
  });
  private readonly contactDirty = computed(() => {
    this.contactValue();
    return !!this.order() && contactChanged(this.order(), this.contactForm.getRawValue());
  });
  /** Something to save: a quantity, the contact, or a new order at all. */
  protected readonly dirty = computed(
    () => this.isNew || this.changes().length > 0 || this.contactDirty(),
  );

  protected readonly amounts = computed(() => {
    const o = this.order();
    return o ? amountLines(o) : [];
  });
  protected readonly balance = computed(() => {
    const o = this.order();
    return o ? balance(o) : null;
  });
  protected readonly bar = computed(() => {
    const o = this.order();
    return o ? paymentBar(o) : null;
  });
  /** 「記一筆收款」 is the primary button while the person owes money. */
  protected readonly owes = computed(() => owesMoney(this.order()));
  protected readonly payments = computed(() => paymentRows(this.order()));
  private readonly adjustmentErrs = computed(() => {
    const v = this.adjustmentValue();
    return adjustmentErrors(v.label ?? '', v.amount ?? '');
  });

  ngOnInit(): void {
    void this.load();
  }

  protected contactError(field: ContactField): string {
    return this.saveTried() ? (this.contactErrors()[field] ?? '') : '';
  }

  protected adjustmentErrorOf(field: 'label' | 'amount'): string {
    return this.adjustmentTried() ? (this.adjustmentErrs()[field] ?? '') : '';
  }

  /** Reads the group buy (for its products) and, unless on /new, the order. */
  async load(): Promise<void> {
    this.loading.set(!this.groupBuy());
    this.loadFailed.set(null);
    this.manager.reopenFrame(this.id);
    try {
      const [gb, order] = await Promise.all([
        this.groupBuys.getGroupBuy(this.id),
        this.orderId ? this.manager.getOrder(this.orderId) : Promise.resolve(undefined),
      ]);
      const vips = gb.groupBuy?.vipExchangeRate ? await this.groupBuys.listVips(this.id) : [];
      this.vipIds.set(new Set(vips.map((u) => u.id)));
      this.groupBuy.set(gb.groupBuy ?? null);
      this.listed.set(gb.products);
      this.proposed.set(gb.proposedProducts ?? []);
      if (order) this.take(order.order ?? null, true);
    } catch (err) {
      if (err instanceof ConnectError && err.code === Code.NotFound) this.notFound.set(true);
      else this.loadFailed.set({ reason: loadErrorReason(err) });
    } finally {
      this.loading.set(false);
    }
  }

  protected readonly trackingTarget = computed<TrackingTarget>(() => ({
    case: 'orderId',
    value: this.order()?.id ?? '',
  }));

  /** The numbers after a change; they save on their own, so the draft is left as it is. */
  protected takeTrackingNumbers(list: TrackingNumber[]): void {
    this.order.update((o) => (o ? { ...o, trackingNumbers: list } : o));
  }

  /** Shows an order the server sent; `reset` also starts the draft from it. */
  private take(order: Order | null, reset: boolean): void {
    this.order.set(order);
    if (order?.user) this.user.set(order.user);
    if (reset) {
      this.draft.set(unorderedBySpec(order));
      this.claimDraft.set(claimsOf(order));
      this.contactForm.reset(contactDraft(order));
      this.saveTried.set(false);
    }
  }

  /** The unit prices of the spec's unordered lines, which keep them (VP-03). */
  private heldPrices(specId: string): string {
    const prices = (this.order()?.items ?? [])
      .filter((i) => i.specId === specId && i.status === ITEM_UNORDERED)
      .flatMap((i) => (i.unitPrice === undefined ? [] : [formatTwd(i.unitPrice)]));
    return [...new Set(prices)].join('、');
  }

  private itemName(item: OrderItem): string {
    const name = specLabel(
      this.index().get(item.specId),
      item.specName ? `${item.productName}・${item.specName}` : item.productName,
    );
    return item.bundleId ? `${name}・第 ${item.bundleNumber} 套` : name;
  }

  private nameFromOrder(specId: string): string {
    const item = this.order()?.items.find((i) => i.specId === specId);
    return item ? this.itemName(item) : specId;
  }

  // --- /new ---

  protected async lookup(event?: Event): Promise<void> {
    event?.preventDefault();
    const userId = this.userIdControl.value.trim().toLowerCase();
    if (!userId) {
      this.lookupError.set('請貼上使用者 ID');
      return;
    }
    if (this.looking()) return;
    this.lookupError.set('');
    this.looking.set(true);
    try {
      const user = await this.favorites.lookupUser(userId);
      if (!user) throw new ConnectError('', Code.NotFound);
      const existing = await this.findOrder(user.id);
      if (existing) {
        this.toast.show('他已經有訂單，已幫你打開');
        await this.router.navigate(['/manage/g', this.id, 'orders', existing.id], {
          replaceUrl: true,
        });
        return;
      }
      this.user.set(user);
      this.draft.set(new Map());
      this.contactForm.reset(contactDraft(null));
    } catch (err) {
      this.lookupError.set(
        rpcErrorText(err, {
          [Code.NotFound]: '找不到這位使用者，請確認 ID 是否完整',
          [Code.InvalidArgument]: '找不到這位使用者，請確認 ID 是否完整',
        }),
      );
    } finally {
      this.looking.set(false);
    }
  }

  /** Reads every order of the group buy, looking for this user's. */
  private async findOrder(userId: string): Promise<Order | undefined> {
    for (let offset = 0; ; offset += LOOKUP_PAGE) {
      const res = await this.manager.listGroupBuyOrders({
        groupBuyId: this.id,
        query: '',
        page: { limit: LOOKUP_PAGE, offset },
      });
      const hit = res.orders.find((o) => o.user?.id === userId);
      if (hit) return hit;
      const total = res.pageInfo?.total ?? 0;
      if (res.orders.length === 0 || offset + res.orders.length >= total) return undefined;
    }
  }

  protected restartLookup(): void {
    this.user.set(null);
    this.saveError.set('');
  }

  // --- The draft ---

  protected setQuantity(specId: string, quantity: number): void {
    this.draft.update((d) => new Map(d).set(specId, Math.max(0, Math.trunc(quantity) || 0)));
  }

  protected openAddProducts(): void {
    const held = lockedBySpec(this.order());
    for (const [specId, n] of this.draft()) held.set(specId, (held.get(specId) ?? 0) + n);
    const data: AddProductsData = {
      // A piece of a bundle is claimed in a named bundle, never added here.
      products: this.products().filter((p) => !p.bundle),
      vip: this.memberIsVip(),
      held,
      showPrice: this.showPrice(),
    };
    const ref = this.dialog.open<
      AddProductsDialogComponent,
      AddProductsData,
      ReadonlyMap<string, number>
    >(AddProductsDialogComponent, {
      data,
      sheetOnPhone: true,
    });
    ref.closed.subscribe((added) => {
      if (!added || added.size === 0) return;
      this.draft.update((d) => {
        const next = new Map(d);
        for (const [specId, n] of added) next.set(specId, (next.get(specId) ?? 0) + n);
        return next;
      });
    });
  }

  protected discard(): void {
    this.take(this.order(), true);
    this.saveError.set('');
  }

  protected async save(): Promise<void> {
    if (this.saving() || this.archived()) return;
    const user = this.user();
    if (!user) return;
    this.saveTried.set(true);
    this.saveError.set('');
    const sendContact = this.isNew || this.contactDirty();
    if (sendContact && Object.keys(this.contactErrors()).length > 0) {
      this.saveError.set('請先填好聯絡方式');
      return;
    }
    this.saving.set(true);
    try {
      const res = await this.manager.adjustOrder({
        groupBuyId: this.id,
        userId: user.id,
        items: this.changes(),
        contact: sendContact ? contactInit(this.contactForm.getRawValue()) : undefined,
      });
      const over = res.overLimitSpecIds.map((id) => specLabel(this.index().get(id), id));
      this.overLimitNote.set(over.length ? `已超過每人限購：${over.join('、')}` : '');
      if (this.isNew && res.order) {
        this.toast.show('已建立訂單');
        await this.router.navigate(['/manage/g', this.id, 'orders', res.order.id], {
          replaceUrl: true,
        });
        return;
      }
      this.take(res.order ?? null, true);
      this.toast.show('已儲存');
    } catch (err) {
      this.saveError.set(this.errorText(err));
    } finally {
      this.saving.set(false);
    }
  }

  // --- One-off changes, each saved on its own ---

  protected openFail(item: OrderItem): void {
    const data: FailItemData = {
      label: `${this.itemName(item)} ×${item.quantity}`,
      max: item.quantity,
      run: async (quantity) => {
        const res = await this.say(this.manager.failOrderItem(item.id, quantity));
        this.take(res.order ?? null, false);
      },
    };
    this.dialog.open(FailItemDialogComponent, { data, sheetOnPhone: true });
  }

  protected openPickup(): void {
    const gb = this.groupBuy();
    const order = this.order();
    if (!gb || !order) return;
    const data: PickupDialogData = {
      groupBuy: gb,
      order,
      run: async (change) => {
        const res = await this.say(
          this.manager.setOrderPickup({
            orderId: order.id,
            pickup: change.pickup,
            pickupExternalUrl: change.externalUrl,
          }),
        );
        this.take(res.order ?? null, false);
      },
    };
    this.dialog.open(PickupDialogComponent, { data, sheetOnPhone: true });
  }

  protected editAdjustment(a: OrderAdjustment): void {
    this.editing.set(a);
    this.adjustmentTried.set(false);
    this.adjustmentError.set('');
    this.adjustmentForm.setValue({ label: a.label, amount: a.amount.toString() });
  }

  protected cancelAdjustment(): void {
    this.editing.set(null);
    this.adjustmentTried.set(false);
    this.adjustmentError.set('');
    this.adjustmentForm.reset();
  }

  protected async saveAdjustment(): Promise<void> {
    const order = this.order();
    if (!order || this.adjustmentSaving()) return;
    this.adjustmentTried.set(true);
    if (Object.keys(this.adjustmentErrs()).length > 0) return;
    const label = this.adjustmentForm.getRawValue().label.trim();
    const amount = parseAmount(this.adjustmentForm.getRawValue().amount, { allowNegative: true });
    if (amount === null) return;
    const editing = this.editing();
    this.adjustmentError.set('');
    this.adjustmentSaving.set(true);
    try {
      const res = editing
        ? await this.manager.updateOrderAdjustment(editing.id, label, amount)
        : await this.manager.addOrderAdjustment({ orderId: order.id, label, amount });
      this.take(res.order ?? null, false);
      this.cancelAdjustment();
    } catch (err) {
      this.adjustmentError.set(orderErrorMessage(err));
    } finally {
      this.adjustmentSaving.set(false);
    }
  }

  protected deleteAdjustment(a: OrderAdjustment): void {
    this.dialog.open(UiConfirmDialog, {
      data: {
        title: '刪除這個加減項？',
        body: `「${a.label}」${formatTwd(a.amount)} 會從應付金額拿掉。`,
        action: '刪除',
        run: async () => {
          const res = await this.say(this.manager.deleteOrderAdjustment(a.id));
          if (this.editing()?.id === a.id) this.cancelAdjustment();
          this.take(res.order ?? null, false);
        },
      },
    });
  }

  protected adjustmentAmount(a: OrderAdjustment): string {
    return a.amount < 0n ? `-${formatTwd(-a.amount)}` : formatTwd(a.amount);
  }

  protected openRecordPayment(): void {
    const gb = this.groupBuy();
    const order = this.order();
    if (!gb || !order) return;
    const data: RecordPaymentData = {
      groupBuy: gb,
      order,
      now: () => new Date(),
      run: async (p) => {
        const res = await this.say(
          this.manager.addOrderPayment({
            orderId: order.id,
            payment: {
              method: p.method,
              accountLast5: p.accountLast5 ?? '',
              amount: p.amount,
              paidAt: { seconds: BigInt(Math.floor(p.paidAt.getTime() / 1000)), nanos: 0 },
            },
          }),
        );
        this.take(res.order ?? null, false);
      },
    };
    this.dialog.open(RecordPaymentDialogComponent, { data, sheetOnPhone: true });
  }

  protected decide(row: PaymentRow, mode: 'confirm' | 'reject'): void {
    const data: PaymentDecisionData = {
      mode,
      payment: `${row.title}・${row.detail}`,
      run: async (reason) => {
        const res = await this.say<{ order?: Order }>(
          mode === 'confirm'
            ? this.manager.confirmPayment(row.payment.id, row.payment.amount)
            : this.manager.rejectPayment(row.payment.id, reason),
        );
        this.take(res.order ?? null, false);
        void this.manager.refreshPendingPayments(this.id).catch(() => undefined);
      },
    };
    this.dialog.open(PaymentDecisionDialogComponent, { data, sheetOnPhone: mode === 'reject' });
  }

  /** Runs a call; a failure becomes an Error whose message the dialog shows. */
  private async say<T>(call: Promise<T>): Promise<T> {
    try {
      return await call;
    } catch (err) {
      throw new Error(orderErrorMessage(err), { cause: err });
    }
  }

  private errorText(err: unknown): string {
    if (err instanceof ConnectError && err.code === Code.FailedPrecondition && this.archived()) {
      return '團購已封存，不能再修改';
    }
    return orderErrorMessage(err);
  }
}
