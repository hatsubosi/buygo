import { DOCUMENT, NgTemplateOutlet } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  OnInit,
  signal,
} from '@angular/core';
import { ActivatedRoute, RouterLink } from '@angular/router';
import { Code, ConnectError } from '@connectrpc/connect';
import { LifecycleStatus } from '../../../../core/api/gen/buygo/v1/common_pb';
import {
  type GroupBuy,
  PricingMode,
  type Product,
  type ProductInput,
  type ProductSpec,
  type Order,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import type { ImagePurpose } from '../../../../core/api/gen/buygo/v1/upload_pb';
import { GroupBuyService } from '../../../../core/groupbuy/groupbuy.service';
import { formatPrice, formatTwd, groupDigits } from '../../../../core/groupbuy/money-format';
import { Busy } from '../../../../core/layout/busy';
import { ImageUploadService } from '../../../../core/upload/image-upload.service';
import { ImageError } from '../../../../core/upload/shrink-image';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiCopy } from '../../../../shared/ui/copy/copy';
import { UiConfirmDialog, type UiConfirmData } from '../../../../shared/ui/dialog/confirm-dialog';
import { UiDialog } from '../../../../shared/ui/dialog/dialog.service';
import { UiFold } from '../../../../shared/ui/fold/fold';
import { UiIcon } from '../../../../shared/ui/icon/icon';
import { UiPage, UiPageHeader } from '../../../../shared/ui/page/page';
import { UiReread } from '../../../../shared/ui/reread/reread';
import { UiSheet } from '../../../../shared/ui/sheet/sheet';
import { UiSkeleton } from '../../../../shared/ui/skeleton/skeleton';
import { UiTag } from '../../../../shared/ui/tag/tag';
import { UiEmpty, UiLoadError, UiNotFound } from '../../../../shared/ui/state-card/state-card';
import { UiToastService } from '../../../../shared/ui/toast/toast.service';
import { loadErrorReason, rpcServerText } from '../../../../shared/utils/rpc-error';
import { ROUNDING_DIGITS, ROUNDING_METHODS } from '../settings/settings-form';
import { ManagerService } from '../../../../core/manager/manager.service';
import { ProductImageComponent } from '../../../groupbuy/product-image';
import {
  type EditorResult,
  ProductEditorComponent,
  type ProductEditorData,
} from './product-editor';
import { agentPrompt } from './agent-prompt';
import { productRows } from './product-rows';
import { pricerOf } from '../../../../core/groupbuy/proposal-price';
import { feeDropped } from '../proposals/review-view';

/** Orders read per page while looking for the proposer's. */
const LOOKUP_PAGE = 100;

/** One product a member proposed, not listed yet. */
interface ProposedRow {
  id: string;
  name: string;
  who: string;
  /** ¥12,800 · NT$2,752 */
  price: string;
  ordered: number;
  /** No order line, not even a failed one: it can be deleted (PR-05). */
  deletable: boolean;
}

/** What converting `name` does; `fee` is what `who` stops paying, 0 for nothing. */
export function convertText(name: string, who: string, fee: bigint): string {
  const dropped =
    fee > 0n ? `「${who}」這一筆的代購費 ${formatTwd(fee)} 會拿掉；他已經付清的話會變成應退。` : '';
  return `轉成之後大家都看得到「${name}」與來源連結，也都能訂。${dropped}不能轉回來。`;
}

/** Server messages written for the organizer (PR-05, PR-07, field limits). */
const SAY = [Code.FailedPrecondition, Code.InvalidArgument];

/** 台幣單價 = 原始價格 × 報價匯率 0.215，四捨五入到十位。 */
export function pricingNote(gb: GroupBuy | null): string {
  const s = gb?.settings;
  if (!s) return '';
  if (s.pricingMode === PricingMode.WHOLE_ORDER) {
    const vip = gb.vipExchangeRate ? `，VIP 的訂單用 VIP 匯率 ${gb.vipExchangeRate}` : '';
    return `整單計價：整張訂單的外幣小計 × 報價匯率 ${s.exchangeRate} 換算一次${vip}；表格裡的台幣單價只是參考。`;
  }
  const method = ROUNDING_METHODS.find((m) => m.value === s.rounding?.method)?.label ?? '';
  const digit = ROUNDING_DIGITS.find((d) => d.value === (s.rounding?.digit ?? 0))?.label ?? '';
  const rounding = method ? `，${method}到${digit}` : '';
  return `台幣單價 = 原始價格 × 報價匯率 ${s.exchangeRate}${rounding}。`;
}

/**
 * /manage/g/:id/products: the products and their specs, a table from 900px
 * and blocks below it. A line opens ProductEditorComponent on that product
 * (a spec line, at that spec); 新增商品 opens it empty. Under the list: how
 * the price in TWD is made, and the note for AI agents, folded.
 */
@Component({
  selector: 'app-products-page',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    NgTemplateOutlet,
    ProductImageComponent,
    RouterLink,
    UiButton,
    UiCopy,
    UiEmpty,
    UiFold,
    UiIcon,
    UiLoadError,
    UiNotFound,
    UiPage,
    UiPageHeader,
    UiReread,
    UiSheet,
    UiSkeleton,
    UiTag,
  ],
  templateUrl: './products-page.component.html',
  styleUrl: './products-page.component.css',
})
export class ProductsPageComponent implements OnInit {
  private readonly route = inject(ActivatedRoute);
  private readonly groupBuys = inject(GroupBuyService);
  private readonly manager = inject(ManagerService);
  private readonly uploads = inject(ImageUploadService);
  private readonly dialog = inject(UiDialog);
  private readonly origin = inject(DOCUMENT).location.origin;
  private readonly toast = inject(UiToastService);
  private readonly busy = inject(Busy);

  private readonly id = this.route.snapshot.paramMap.get('id') ?? '';

  protected readonly loading = signal(true);
  protected readonly loadFailed = signal<{ reason: string } | null>(null);
  protected readonly notFound = signal(false);
  protected readonly groupBuy = signal<GroupBuy | null>(null);
  protected readonly products = signal<Product[]>([]);
  protected readonly proposed = signal<Product[]>([]);
  /** Specs with no line at all; null while that cannot be told. */
  private readonly unlined = signal<ReadonlySet<string> | null>(null);
  protected readonly converting = signal('');

  protected readonly currency = computed(() => this.groupBuy()?.settings?.sourceCurrency ?? '');
  protected readonly rows = computed(() => productRows(this.products(), this.currency()));
  protected readonly proposedRows = computed<ProposedRow[]>(() => {
    const currency = this.currency();
    const unlined = this.unlined();
    return this.proposed().map((p) => {
      const spec: ProductSpec | undefined = p.specs[0];
      const name = spec?.name ? `${p.name}・${spec.name}` : p.name;
      return {
        id: p.id,
        name,
        who: p.proposer?.displayName ?? '',
        price: `${formatPrice(currency, p.priceOriginal)} · ${formatTwd(p.priceFinal)}`,
        ordered: p.specs.reduce((n, s) => n + s.orderedQuantity, 0),
        deletable: !!unlined && p.specs.every((s) => unlined.has(s.id)),
      };
    });
  });
  /** 「3 筆待審核」 on the row that leads to the review page; null hides the row. */
  protected readonly reviewRow = computed(() => {
    const waiting = this.manager.pendingProposalCount() ?? 0;
    const open = this.groupBuy()?.settings?.proxy?.proposalsOpen;
    if (waiting > 0) return `${groupDigits(String(waiting))} 筆待審核`;
    return open || this.proposed().length > 0 ? '沒有待審核的' : null;
  });
  protected readonly note = computed(() => pricingNote(this.groupBuy()));
  /** What the organizer pastes to their AI agent, with this group buy filled in. */
  protected readonly agentPrompt = computed(() =>
    agentPrompt({
      origin: this.origin,
      title: this.groupBuy()?.settings?.title ?? '',
      id: this.groupBuy()?.id ?? '',
      currency: this.currency(),
    }),
  );
  /** An archived group buy is read-only (GB-09). */
  protected readonly archived = computed(
    () => this.groupBuy()?.effectiveStatus === LifecycleStatus.ARCHIVED,
  );

  ngOnInit(): void {
    void this.load();
  }

  protected async load(): Promise<void> {
    this.loadFailed.set(null);
    this.manager.reopenFrame(this.id);
    this.loading.set(true);
    try {
      await this.read();
    } catch (err) {
      if (err instanceof ConnectError && err.code === Code.NotFound) this.notFound.set(true);
      else this.loadFailed.set({ reason: loadErrorReason(err) });
    } finally {
      this.loading.set(false);
    }
  }

  private async read(): Promise<void> {
    const res = await this.groupBuys.getGroupBuy(this.id);
    if (!res.groupBuy?.canManage) {
      this.notFound.set(true);
      return;
    }
    this.groupBuy.set(res.groupBuy);
    this.manager.showGroupBuy(res.groupBuy);
    this.products.set(res.products);
    const proposed = res.proposedProducts ?? [];
    this.proposed.set(proposed);
    this.unlined.set(proposed.length > 0 ? await this.readUnlined() : null);
  }

  private async readUnlined(): Promise<ReadonlySet<string> | null> {
    try {
      const { rows } = await this.manager.getSpecSummary(this.id);
      return new Set(rows.filter((r) => r.quantities.length === 0).map((r) => r.specId));
    } catch {
      // Without it no 刪除 is offered; the editor still asks the server.
      return null;
    }
  }

  protected add(startWithTemplate = false): void {
    this.open(undefined, startWithTemplate);
  }

  /** Opens the editor; an archived group buy's products only show (GB-09). */
  protected edit(productId: string, focusSpecId?: string): void {
    if (this.archived()) return;
    const product = this.find(productId);
    if (product) this.open(product, false, focusSpecId);
  }

  private find(productId: string): Product | undefined {
    return [...this.products(), ...this.proposed()].find((p) => p.id === productId);
  }

  protected remove(row: ProposedRow): void {
    const data: UiConfirmData = {
      title: '刪除這項商品？',
      body: `「${row.name}」會刪掉，無法復原。`,
      action: '刪除',
      run: () => this.guard(() => this.groupBuys.deleteProduct(row.id)),
    };
    this.dialog.open(UiConfirmDialog, { data }).closed.subscribe((done) => {
      if (!done) return;
      this.toast.show('已刪除');
      void this.reload();
    });
  }

  /**
   * 轉成上架商品: the confirmation names the proxy fee that goes (PX-32). The
   * figure comes from reads made now, not from what the page loaded with.
   */
  protected async convert(row: ProposedRow): Promise<void> {
    const product = this.find(row.id);
    if (!product || this.converting()) return;
    this.converting.set(row.id);
    let fee = 0n;
    try {
      const proposer = product.proposer?.id ?? '';
      const order = await this.findOrder(proposer);
      if (order) {
        // Read after the order: whatever was accepted onto it is then listed,
        // with the price the whole-order figure needs.
        const now = await this.groupBuys.getGroupBuy(this.id);
        const gb = now.groupBuy;
        const listed = now.proposedProducts?.find((p) => p.id === row.id);
        // Gone from the list: the server refuses the conversion anyway.
        if (gb && listed) {
          const vips = gb.vipExchangeRate ? await this.groupBuys.listVips(this.id) : [];
          fee = feeDropped(
            pricerOf(gb),
            order,
            listed,
            now.proposedProducts,
            vips.some((u) => u.id === proposer),
          );
        }
      }
    } catch (err) {
      this.toast.error(rpcServerText(err, SAY));
      return;
    } finally {
      this.converting.set('');
    }
    const data: UiConfirmData = {
      title: '轉成上架商品？',
      body: convertText(row.name, row.who, fee),
      action: '轉成上架商品',
      run: () => this.guard(() => this.groupBuys.convertProposedProduct(row.id)),
    };
    this.dialog.open(UiConfirmDialog, { data }).closed.subscribe((done) => {
      if (!done) return;
      this.toast.show('已轉成上架商品');
      void this.reload();
    });
  }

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

  private open(
    product: Product | undefined,
    startWithTemplate = false,
    focusSpecId?: string,
  ): void {
    const data: ProductEditorData = {
      product,
      currency: this.currency(),
      wholeOrder: this.groupBuy()?.settings?.pricingMode === PricingMode.WHOLE_ORDER,
      startWithTemplate,
      focusSpecId,
      rate: this.groupBuy()?.settings?.exchangeRate ?? '',
      rounding: this.groupBuy()?.settings?.rounding,
      loadPast: (name) => this.groupBuys.listPastBundles(name, this.id),
      save: (input) => this.guard(() => this.saveProduct(product, input)),
      remove: () => this.guard(() => this.groupBuys.deleteProduct(product?.id ?? '')),
      loadTemplates: () => this.groupBuys.listSpecTemplates(),
      upload: (file, purpose) => this.upload(file, purpose),
    };
    this.dialog
      .open<ProductEditorComponent, ProductEditorData, EditorResult>(ProductEditorComponent, {
        data,
        size: 'form',
        fullOnPhone: true,
      })
      .closed.subscribe((result) => {
        if (!result) return;
        this.toast.show(result === 'deleted' ? '已刪除' : '已儲存');
        void this.reload();
      });
  }

  private async saveProduct(product: Product | undefined, input: ProductInput): Promise<void> {
    if (product) await this.groupBuys.updateProduct(product.id, input);
    else await this.groupBuys.addProduct(this.id, input);
  }

  /** Reads the list again after a change; a failure keeps the old list on screen. */
  private async reload(): Promise<void> {
    try {
      await this.busy.reread(this.read());
    } catch {
      // The table stays as it was; the next action reports a real problem.
    }
  }

  private async guard(work: () => Promise<unknown>): Promise<void> {
    try {
      await work();
    } catch (err) {
      throw new Error(rpcServerText(err, SAY, { [Code.NotFound]: '這項商品已經不在了' }), {
        cause: err,
      });
    }
  }

  private async upload(file: File, purpose: ImagePurpose) {
    try {
      return await this.uploads.upload(file, purpose);
    } catch (err) {
      const text =
        err instanceof ImageError
          ? err.message
          : rpcServerText(err, [...SAY, Code.ResourceExhausted]);
      throw new Error(text, { cause: err });
    }
  }
}
