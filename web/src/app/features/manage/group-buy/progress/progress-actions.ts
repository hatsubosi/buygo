import { ChangeDetectionStrategy, Component, computed, input } from '@angular/core';
import { Code } from '@connectrpc/connect';
import {
  type Allocation,
  OrderItemStatus as S,
  type SpecSummaryRow,
} from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { orderErrorDetail } from '../../../../core/groupbuy/order-error';
import type { ManagerService } from '../../../../core/manager/manager.service';
import { rpcServerText } from '../../../../shared/utils/rpc-error';
import { allocationNote, rowName, STATUS_LABELS } from './progress.store';

export interface Line {
  specId: string;
  quantity: number;
}

/** 失敗 goes to FailSpecItems (A-8); everything else to AdvanceStatus (A-7). */
export async function sendLines(
  manager: ManagerService,
  groupBuyId: string,
  from: S,
  to: S,
  lines: Line[],
): Promise<void> {
  if (to === S.FAILED) {
    await manager.failSpecItems({ groupBuyId, fromStatus: from, lines });
  } else {
    await manager.advanceStatus({ groupBuyId, fromStatus: from, toStatus: to, lines });
  }
}

/** 「確認：4 件改為海外抵達」, or 「確認：2 件標記為失敗」. */
export function confirmLabel(to: S, count: number): string {
  return to === S.FAILED
    ? `確認：${count} 件標記為失敗`
    : `確認：${count} 件改為${STATUS_LABELS[to]}`;
}

/** The spec's display name: 「HEATTECH 圓領長袖・黑 M」, or the product alone. */
export function fullName(row: SpecSummaryRow | undefined): string {
  if (!row) return '';
  const n = rowName(row);
  return n.spec ? `${n.product}・${n.spec}` : n.product;
}

/**
 * One sentence for a failed preview or move. QUANTITY_EXCEEDED names the spec
 * and how many it really has, since the overview was out of date.
 */
export function moveErrorText(err: unknown, rows: readonly SpecSummaryRow[]): string {
  const d = orderErrorDetail(err);
  if (d?.reason === 'QUANTITY_EXCEEDED') {
    const name = fullName(rows.find((r) => r.specId === d.specId)) || '這個規格';
    return `「${name}」的數量已經變了，現在只有 ${d.remaining} 件，請重新確認數量`;
  }
  return rpcServerText(err, [Code.FailedPrecondition, Code.InvalidArgument]);
}

/** 會分給誰: the preview's rows in allocation order (A-7). */
@Component({
  selector: 'app-allocation-list',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '[class.is-old]': '!!note()' },
  template: `
    <p class="head">
      {{ heading() }}
      @if (note()) {
        <span class="wait" data-testid="allocation-note">{{ note() }}</span>
      }
    </p>
    @if (lines().length === 0) {
      <p class="none">{{ emptyText() }}</p>
    } @else {
      <ol class="list">
        @for (l of lines(); track $index) {
          <li [class]="'tone-' + l.note.tone">
            <span class="idx" aria-hidden="true">{{ $index + 1 }}</span>
            <span class="who">
              <span class="name">{{ l.name }}</span>
              <span class="note">{{ l.note.text }}</span>
            </span>
            <span class="qty">{{ l.quantity }} 件</span>
          </li>
        }
      </ol>
    }
  `,
  styles: `
    :host {
      display: block;
    }
    .head {
      margin: 0 0 6px;
      color: var(--text-muted);
      font-size: 13px;
    }
    .wait {
      float: right;
      color: var(--text);
    }
    .none {
      margin: 0;
      color: var(--text-muted);
      font-size: 13px;
    }
    .list {
      display: flex;
      flex-direction: column;
      gap: 8px;
      margin: 0;
      padding: 0;
      list-style: none;
    }
    li {
      display: grid;
      grid-template-columns: 20px 1fr auto;
      align-items: center;
      gap: 10px;
    }
    .idx {
      color: var(--text-muted);
    }
    .who {
      display: flex;
      flex-direction: column;
      min-width: 0;
    }
    .note {
      color: var(--text-muted);
      font-size: 13px;
    }
    .tone-warn .note {
      color: var(--warn);
    }
    .tone-muted .name,
    .tone-muted .qty {
      color: var(--text-muted);
    }
    .qty {
      font-weight: 700;
      white-space: nowrap;
    }
    /* Dimmed with the muted color: opacity would fall below the AA contrast. */
    :host(.is-old) :is(.name, .qty, .note) {
      color: var(--text-muted);
      font-weight: 400;
    }
  `,
})
export class AllocationListComponent {
  readonly allocations = input.required<readonly Allocation[]>();
  readonly failing = input(false);
  readonly emptyText = input('沒有人在這個狀態');
  /** The rows are from before the last change: dimmed, with this beside the heading. */
  readonly note = input('');

  protected readonly heading = computed(() =>
    this.failing() ? '會標記失敗的（從最晚下單的開始）' : '會分給誰（依下單時間先後）',
  );
  protected readonly lines = computed(() =>
    this.allocations().map((a) => ({
      name: a.user?.displayName ?? '',
      quantity: a.quantity,
      note: allocationNote(a, this.failing()),
    })),
  );
}
