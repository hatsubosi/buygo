import { NgTemplateOutlet } from '@angular/common';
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
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import type { ImagePurpose } from '../../../../core/api/gen/buygo/v1/upload_pb';
import { GroupBuyService } from '../../../../core/groupbuy/groupbuy.service';
import { Busy } from '../../../../core/layout/busy';
import { ImageUploadService } from '../../../../core/upload/image-upload.service';
import { ImageError } from '../../../../core/upload/shrink-image';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiDialog } from '../../../../shared/ui/dialog/dialog.service';
import { UiFold } from '../../../../shared/ui/fold/fold';
import { UiPage, UiPageHeader } from '../../../../shared/ui/page/page';
import { UiReread } from '../../../../shared/ui/reread/reread';
import { UiSheet } from '../../../../shared/ui/sheet/sheet';
import { UiSkeleton } from '../../../../shared/ui/skeleton/skeleton';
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
import { productRows } from './product-rows';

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
    UiEmpty,
    UiFold,
    UiLoadError,
    UiNotFound,
    UiPage,
    UiPageHeader,
    UiReread,
    UiSheet,
    UiSkeleton,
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
  private readonly toast = inject(UiToastService);
  private readonly busy = inject(Busy);

  private readonly id = this.route.snapshot.paramMap.get('id') ?? '';

  protected readonly loading = signal(true);
  protected readonly loadFailed = signal<{ reason: string } | null>(null);
  protected readonly notFound = signal(false);
  protected readonly groupBuy = signal<GroupBuy | null>(null);
  protected readonly products = signal<Product[]>([]);

  protected readonly currency = computed(() => this.groupBuy()?.settings?.sourceCurrency ?? '');
  protected readonly rows = computed(() => productRows(this.products(), this.currency()));
  protected readonly note = computed(() => pricingNote(this.groupBuy()));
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
  }

  protected add(startWithTemplate = false): void {
    this.open(undefined, startWithTemplate);
  }

  /** Opens the editor; an archived group buy's products only show (GB-09). */
  protected edit(productId: string, focusSpecId?: string): void {
    if (this.archived()) return;
    const product = this.products().find((p) => p.id === productId);
    if (product) this.open(product, false, focusSpecId);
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
