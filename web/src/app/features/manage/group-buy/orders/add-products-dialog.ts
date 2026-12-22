import { DIALOG_DATA } from '@angular/cdk/dialog';
import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import type { Product, ProductSpec } from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { MAX_ITEM_QUANTITY, memberPrice } from '../../../../core/groupbuy/cart';
import { formatTwd } from '../../../../core/groupbuy/money-format';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiDialogCancel, UiDialogFrame } from '../../../../shared/ui/dialog/dialog-frame';
import { UiDialogRef } from '../../../../shared/ui/dialog/dialog.service';
import { UiStepper } from '../../../../shared/ui/stepper/stepper';
import { vipLead } from '../../../groupbuy/shop';
import { overLimitText, specIndex } from './order-view';

export interface AddProductsData {
  products: readonly Product[];
  /** Non-failed pieces the member already has per spec (ordered + unordered draft). */
  held: ReadonlyMap<string, number>;
  /** The order's member is on the VIP list: their prices are shown (VP-03). */
  vip?: boolean;
  /** Whole-order pricing shows no unit price. */
  showPrice: boolean;
}

/**
 * 加入其他商品: every product and spec of the group buy with a stepper, like
 * the member's group-buy page. Closes with spec ID → pieces to add, which the
 * page puts on the order's unordered items until 儲存.
 */
@Component({
  selector: 'app-add-products-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiButton, UiDialogCancel, UiDialogFrame, UiStepper],
  template: `
    <ui-dialog-frame title="加入其他商品">
      @for (p of data.products; track p.id) {
        <section class="product">
          <h3>{{ p.name }}</h3>
          @for (s of p.specs; track s.id) {
            <div class="spec" [attr.data-spec]="s.id">
              <span class="spec__name">
                @if (!s.isDefault) {
                  <span>{{ s.name }}</span>
                }
                <span class="sub">
                  @if (data.showPrice) {
                    {{ price(s) }}・
                  }
                  已有 {{ held(s.id) }}
                </span>
                @if (warning(s.id); as w) {
                  <span class="warn">{{ w }}</span>
                }
              </span>
              <ui-stepper
                [value]="added()[s.id] ?? 0"
                (valueChange)="set(s.id, $event)"
                [min]="0"
                [max]="room(s.id)"
                [label]="'加入 ' + p.name + (s.isDefault ? '' : ' ' + s.name)"
                [itemName]="p.name + (s.isDefault ? '' : ' ' + s.name)"
              />
            </div>
          }
        </section>
      } @empty {
        <p class="sub">這個團購還沒有商品。</p>
      }
      <ng-container uiDialogFooter>
        <button uiButton="secondary" type="button" uiDialogCancel>取消</button>
        <button uiButton="primary" type="button" [disabled]="count() === 0" (click)="confirm()">
          加入 {{ count() }} 件
        </button>
      </ng-container>
    </ui-dialog-frame>
  `,
  styles: `
    .product + .product {
      margin-top: 16px;
    }
    h3 {
      margin: 0 0 6px;
      font-size: 15px;
    }
    .spec {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 12px;
      padding: 8px 0;
      border-top: 1px solid var(--line);
    }
    .spec__name {
      display: flex;
      flex-direction: column;
      min-width: 0;
      overflow-wrap: anywhere;
    }
    .sub {
      color: var(--text-muted);
      font-size: 13px;
    }
    .warn {
      color: var(--warn);
      font-size: 13px;
    }
  `,
})
export class AddProductsDialogComponent {
  private readonly ref = inject<UiDialogRef<ReadonlyMap<string, number>>>(UiDialogRef);
  protected readonly data = inject<AddProductsData>(DIALOG_DATA);
  private readonly index = specIndex(this.data.products, this.data.vip);

  protected readonly added = signal<Record<string, number>>({});
  protected readonly count = computed(() => Object.values(this.added()).reduce((t, n) => t + n, 0));

  protected price(spec: ProductSpec): string {
    const vip = this.data.vip ?? false;
    return vipLead(spec, vip) + formatTwd(memberPrice(spec, vip));
  }

  protected held(specId: string): number {
    return this.data.held.get(specId) ?? 0;
  }

  /** What may still be added before the line holds MAX_ITEM_QUANTITY. */
  protected room(specId: string): number {
    return Math.max(0, MAX_ITEM_QUANTITY - this.held(specId));
  }

  protected warning(specId: string): string {
    return overLimitText(this.index.get(specId), this.held(specId) + (this.added()[specId] ?? 0));
  }

  protected set(specId: string, value: number): void {
    this.added.update((a) => ({ ...a, [specId]: Math.max(0, Math.trunc(value) || 0) }));
  }

  protected confirm(): void {
    const out = new Map(Object.entries(this.added()).filter(([, n]) => n > 0));
    this.ref.close(out);
  }
}
