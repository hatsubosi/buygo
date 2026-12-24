import { DIALOG_DATA } from '@angular/cdk/dialog';
import { ChangeDetectionStrategy, Component, computed, inject, signal } from '@angular/core';
import type { MessageInitShape } from '@bufbuild/protobuf';

import {
  type AdvanceBundlesRequestSchema,
  type Bundle,
  OrderItemStatus as S,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiChoice } from '../../../../shared/ui/choice/choice';
import { UiDialogCancel, UiDialogFrame } from '../../../../shared/ui/dialog/dialog-frame';
import { UiDialogRef } from '../../../../shared/ui/dialog/dialog.service';
import { MovePickComponent } from '../progress/move-pick';
import { moveStops, nextAfter, STATUS_LABELS } from '../progress/progress.store';
import {
  advanceRequest,
  type BundleData,
  fallenPieces,
  orderLine,
  named,
  ownerName,
  pieceCount,
  pieceName,
  piecesAt,
} from './bundle-view';
import { ChangeFlow } from './change-flow';
import { FlowStatusComponent } from './flow-status';

export interface AdvanceDialogData {
  groupBuyId: string;
  /** The bundles ticked at first. */
  bundleIds: readonly string[];
  /** Opened by 提前下單: straight to the confirmation of ordering them. */
  order: boolean;
  numbers: ReadonlyMap<string, number>;
  read: () => Promise<BundleData>;
  advance: (req: MessageInitShape<typeof AdvanceBundlesRequestSchema>) => Promise<unknown>;
}

interface Row {
  bundle: Bundle;
  name: string;
  checked: boolean;
  pieces: { specId: string; name: string; quantity: number; checked: boolean }[];
}

/**
 * 推進 and 提前下單 by whole bundles: which bundles, from which status to
 * which, and after they left 未下單 which sub-items. Ordering an unordered
 * bundle has a confirmation of its own, listing what falls to each owner.
 */
@Component({
  selector: 'app-advance-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    FlowStatusComponent,
    MovePickComponent,
    UiButton,
    UiChoice,
    UiDialogCancel,
    UiDialogFrame,
  ],
  template: `
    <ui-dialog-frame [title]="title()" [error]="flow.error()">
      <div class="body">
        <app-flow-status [flow]="flow" [numbers]="data.numbers" (retry)="flow.load()" />
        @if (flow.drawn()) {
          @if (confirming()) {
            <p>{{ intro() }}</p>
            <ul class="list">
              @for (line of lines(); track $index) {
                <li data-testid="order-line">{{ line }}</li>
              }
            </ul>
          } @else {
            <app-move-pick
              [stops]="stops()"
              [from]="from()"
              [to]="to()"
              [moved]="moved()"
              [noFail]="true"
              (fromPicked)="pickFrom($event)"
              (toPicked)="to.set($event)"
            />
            @if (from() !== none) {
              <ul class="list" aria-label="要推進哪幾套">
                @for (r of rows(); track r.bundle.id) {
                  <li>
                    <ui-choice
                      ><input
                        type="checkbox"
                        [checked]="r.checked"
                        (change)="toggle(r.bundle.id)"
                      />{{ r.name }}</ui-choice
                    >
                    @if (r.checked && from() !== unordered) {
                      <ul class="list pieces" [attr.aria-label]="r.name + '的子項目'">
                        @for (p of r.pieces; track p.specId) {
                          <li>
                            <ui-choice
                              ><input
                                type="checkbox"
                                [checked]="p.checked"
                                (change)="togglePiece(r.bundle.id, p.specId)"
                              />{{ p.name }} ×{{ p.quantity }}</ui-choice
                            >
                          </li>
                        }
                      </ul>
                    }
                  </li>
                }
              </ul>
            }
          }
          @if (!selected().length) {
            <p class="muted">{{ confirming() ? '沒有可以下單的套' : '請勾選要推進的套' }}</p>
          }
        }
      </div>
      <ng-container uiDialogFooter>
        <button uiButton="secondary" type="button" uiDialogCancel>取消</button>
        <button
          uiButton="primary"
          type="button"
          [submitting]="flow.sending()"
          [disabled]="!flow.ready() || !selected().length || to() === none"
          (click)="next()"
        >
          {{ action() }}
        </button>
      </ng-container>
    </ui-dialog-frame>
  `,
  styleUrl: './dialog.css',
})
export class AdvanceDialogComponent {
  private readonly ref = inject<UiDialogRef<boolean>>(UiDialogRef);
  protected readonly data = inject<AdvanceDialogData>(DIALOG_DATA);

  protected readonly none = S.UNSPECIFIED;
  protected readonly unordered = S.UNORDERED;

  protected readonly from = signal(this.data.order ? S.UNORDERED : S.UNSPECIFIED);
  protected readonly to = signal(this.data.order ? S.ORDERED : S.UNSPECIFIED);
  protected readonly confirming = signal(this.data.order);
  private readonly picked = signal(new Set(this.data.bundleIds));
  /** Unticked sub-items, as `bundleId:specId`. */
  private readonly skipped = signal(new Set<string>());

  protected readonly flow = new ChangeFlow<BundleData>({
    read: async () => {
      const data = await this.data.read();
      this.preselect(data);
      return data;
    },
    done: (d) => this.choices(d).every((c) => !this.picked().has(c.bundle.id)),
  });

  constructor() {
    void this.flow.load();
  }

  private preselected = false;

  /**
   * Opened from one bundle's button: starts from the first stop that holds its
   * goods and has a next one, so that one press moves that bundle.
   */
  private preselect(data: BundleData): void {
    if (this.preselected) return;
    this.preselected = true;
    if (this.data.order || this.data.bundleIds.length !== 1) return;
    const bundle = data.bundles.find((b) => b.id === this.data.bundleIds[0]);
    if (!bundle) return;
    const from = [S.ORDERED, S.ARRIVED_OVERSEAS, S.SHIPPED_OVERSEAS].find(
      (status) => piecesAt(bundle, status).length > 0,
    );
    if (from !== undefined) this.pickFrom(from);
  }

  private choices(data: BundleData) {
    return data.bundles
      .map((bundle) => ({ bundle, at: piecesAt(bundle, this.from()) }))
      .filter((c) => c.at.length > 0);
  }

  protected readonly rows = computed<Row[]>(() => {
    const data = this.flow.drawn();
    if (!data) return [];
    return this.choices(data).map(({ bundle, at }) => {
      const product = data.products.find((p) => p.id === bundle.productId);
      return {
        bundle,
        name: `${product?.name ?? ''} 第 ${bundle.number} 套（主人${named(ownerName(bundle))}）`,
        checked: this.picked().has(bundle.id),
        pieces: at.map((p) => ({
          ...p,
          name: pieceName(product, p.specId),
          checked: !this.skipped().has(`${bundle.id}:${p.specId}`),
        })),
      };
    });
  });

  /** The ticked bundles with at least one sub-item ticked. */
  protected readonly selected = computed(() =>
    this.rows().filter((r) => r.checked && r.pieces.some((p) => p.checked)),
  );

  protected readonly moved = computed(() =>
    this.selected().reduce(
      (n, r) => n + r.pieces.reduce((m, p) => m + (p.checked ? p.quantity : 0), 0),
      0,
    ),
  );

  protected readonly stops = computed(() => {
    const data = this.flow.drawn();
    return moveStops((status) =>
      (data?.bundles ?? []).reduce((n, b) => n + pieceCount(piecesAt(b, status)), 0),
    );
  });

  private readonly fallen = computed(() =>
    this.selected().reduce((n, r) => n + pieceCount(fallenPieces(r.bundle)), 0),
  );

  private readonly early = computed(() => !!this.flow.drawn()?.open);

  protected readonly title = computed(() => {
    if (!this.confirming()) return '整套推進';
    return this.early() ? '現在就下單？' : '下單？';
  });

  protected readonly intro = computed(() =>
    this.early()
      ? '團購還沒截止。下單之後，這幾套不能再認領、不能取消認領、也不能換主人。'
      : '下單之後，這幾套不能再換主人。',
  );

  protected readonly lines = computed(() => {
    const data = this.flow.drawn();
    return this.selected().map((r) =>
      orderLine(
        r.bundle,
        data?.products.find((p) => p.id === r.bundle.productId),
      ),
    );
  });

  protected readonly action = computed(() => {
    const to = this.to();
    if (to === S.UNSPECIFIED) return '推進';
    const verb = to === S.ORDERED ? '下單' : `改成${STATUS_LABELS[to]}`;
    const n = this.fallen();
    if (this.confirming()) return n ? `${verb}，${n} 個歸主人` : verb;
    return this.from() === S.UNORDERED ? '下一步' : `改成${STATUS_LABELS[to]}`;
  });

  protected pickFrom(from: S): void {
    this.from.set(from);
    this.to.set(nextAfter(from));
    this.skipped.set(new Set());
  }

  protected toggle(id: string): void {
    this.picked.update((set) => flip(set, id));
  }

  protected togglePiece(bundleId: string, specId: string): void {
    this.skipped.update((set) => flip(set, `${bundleId}:${specId}`));
  }

  protected async next(): Promise<void> {
    if (!this.confirming() && this.from() === S.UNORDERED) {
      this.confirming.set(true);
      return;
    }
    const from = this.from();
    const to = this.to();
    // The bundles as drawn: rows() is built from them.
    const choices = this.selected().map((r) => ({
      bundle: r.bundle,
      skip: new Set(r.pieces.filter((p) => !p.checked).map((p) => p.specId)),
    }));
    this.ref.submitting.set(true);
    const sent = await this.flow.send(() =>
      this.data.advance(advanceRequest(this.data.groupBuyId, from, to, choices)),
    );
    this.ref.submitting.set(false);
    if (sent) this.ref.close(true);
  }
}

function flip(set: ReadonlySet<string>, key: string): Set<string> {
  const next = new Set(set);
  if (!next.delete(key)) next.add(key);
  return next;
}
