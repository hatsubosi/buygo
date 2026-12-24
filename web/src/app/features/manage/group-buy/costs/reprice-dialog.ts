import { DIALOG_DATA } from '@angular/cdk/dialog';
import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  type OnInit,
  signal,
} from '@angular/core';
import type { RepriceOrdersResponse } from '../../../../core/api/gen/buygo/v1/groupbuy_pb';
import { UiButton } from '../../../../shared/ui/button/button';
import { UiDialogCancel, UiDialogFrame } from '../../../../shared/ui/dialog/dialog-frame';
import { UiDialogRef } from '../../../../shared/ui/dialog/dialog.service';
import { UiSkeleton } from '../../../../shared/ui/skeleton/skeleton';
import { repriceLines, repriceSummary } from './costs-view';

export interface RepriceDialogData {
  /** The group buy's title, for the heading 「{團購名}・重新計價預覽」. */
  groupBuyTitle: string;
  /** The quote rate now in the settings (the one the new prices use). */
  rate: string;
  /** RepriceOrders with dry_run; rejects with an Error whose message is shown. */
  preview: () => Promise<RepriceOrdersResponse>;
  /** RepriceOrders without dry_run. */
  apply: () => Promise<void>;
}

/**
 * 以目前匯率重新計價所有訂單 (A-10, CO-07): a dry run first, showing every
 * order's change; nothing is written until 確認. It says only what the
 * contract gives: orders keep no record of the rate they were priced at.
 */
@Component({
  selector: 'app-reprice-dialog',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [UiButton, UiDialogCancel, UiDialogFrame, UiSkeleton],
  template: `
    <ui-dialog-frame
      [title]="'把所有訂單改用報價匯率 ' + data.rate"
      [eyebrow]="data.groupBuyTitle + '・重新計價預覽'"
      [error]="error()"
    >
      <p class="lead">
        現有訂單的單價是下單當時定住的，可能不是依目前的匯率算的。運費與已確定的分攤不變。按確認前不會改任何東西。
      </p>
      @if (loading()) {
        <ui-skeleton [rows]="4" />
      } @else if (summary(); as s) {
        <div class="stats">
          <div class="stat">
            <span>受影響</span><strong data-testid="reprice-people">{{ s.people }} 人</strong>
          </div>
          <div class="stat">
            <span>商品金額合計</span>
            <strong data-testid="reprice-totals">{{ s.oldTotal }} → {{ s.newTotal }}</strong>
          </div>
          @if (s.fee; as fee) {
            <div class="stat">
              <span>代購費合計</span>
              <strong data-testid="reprice-fees">{{ fee.before }} → {{ fee.after }}</strong>
            </div>
          }
          <div class="stat">
            <span>會變成應退</span><strong>{{ s.refunds }} 人</strong>
          </div>
          <div class="stat">
            <span>仍需補款</span><strong>{{ s.due }} 人</strong>
          </div>
        </div>
        @if (lines().length > 0) {
          <!-- A scrolling region must take keyboard focus (axe scrollable-region-focusable). -->
          <div class="table-wrap" tabindex="0" role="region" aria-label="每個人的變化">
            <table class="table" data-testid="reprice-table">
              <thead>
                <tr>
                  <th scope="col">成員</th>
                  <th scope="col" class="num">原應付</th>
                  <th scope="col" class="num">應付變動</th>
                  <th scope="col" class="num">新應付</th>
                  <th scope="col" class="num">已確認的付款</th>
                  <th scope="col" class="num">新的差額</th>
                </tr>
              </thead>
              <tbody>
                @for (l of lines(); track l.orderId) {
                  <tr>
                    <th scope="row">{{ l.name }}</th>
                    <td class="num muted" data-label="原應付">{{ l.oldPayable }}</td>
                    <td class="num" data-label="應付變動">{{ l.change }}</td>
                    <td class="num strong" data-label="新應付">{{ l.newPayable }}</td>
                    <td class="num" data-label="已確認的付款">
                      {{ l.confirmed }}
                      @if (l.pending) {
                        <span class="sub">{{ l.pending }}</span>
                      }
                    </td>
                    <td
                      class="num strong"
                      [class]="'diff--' + l.difference.tone"
                      data-label="新的差額"
                    >
                      {{ l.difference.label }}
                    </td>
                  </tr>
                }
              </tbody>
            </table>
          </div>
        } @else {
          <p class="muted">沒有需要重新計價的訂單。</p>
        }
        <p class="muted small">套用後，每個人的訂單頁會顯示新的應付金額與差額。</p>
      }
      <ng-container uiDialogFooter>
        <button uiButton="secondary" type="button" uiDialogCancel>取消</button>
        <button
          uiButton="primary"
          type="button"
          [disabled]="loading() || lines().length === 0"
          [submitting]="ref.submitting()"
          (click)="confirm()"
          data-testid="reprice-apply"
        >
          確認：套用到 {{ lines().length }} 張訂單
        </button>
      </ng-container>
    </ui-dialog-frame>
  `,
  styles: `
    .lead {
      margin: 0 0 12px;
      color: var(--text-muted);
    }
    .stats {
      display: grid;
      grid-template-columns: repeat(auto-fit, minmax(140px, 1fr));
      gap: 8px;
      margin-bottom: 12px;
    }
    .stat {
      display: flex;
      flex-direction: column;
      gap: 4px;
      padding: 10px 12px;
      border-radius: var(--radius-card);
      background: var(--surface-sunken);
    }
    .stat span {
      color: var(--text-muted);
      font-size: 13px;
    }
    .stat strong {
      font-size: 18px;
      white-space: nowrap;
    }
    .table-wrap {
      overflow-x: auto;
      border: 1px solid var(--line);
      border-radius: var(--radius-card);
    }
    .table-wrap:focus-visible {
      outline: 2px solid var(--accent);
      outline-offset: 2px;
    }
    .table {
      width: 100%;
      border-collapse: collapse;
      font-size: 14px;
    }
    .table th,
    .table td {
      padding: 8px 10px;
      border-bottom: 1px solid var(--line);
      text-align: left;
      white-space: nowrap;
    }
    .table thead th {
      color: var(--text-muted);
      font-size: 13px;
      font-weight: 500;
    }
    .table tbody tr:last-child > * {
      border-bottom: 0;
    }
    .num {
      text-align: right !important;
      font-variant-numeric: tabular-nums;
    }
    .sub {
      display: block;
      color: var(--text-muted);
      font-size: 13px;
    }
    .muted {
      color: var(--text-muted);
    }
    .small {
      font-size: 13px;
    }
    .strong {
      font-weight: 700;
    }
    .diff--warn {
      color: var(--warn);
    }
    .diff--info {
      color: var(--accent-hover);
    }
    /* Below 768 a person is a block: the name, then each figure on a line of
       its own with its column's name at the left. The header row stays for a
       screen reader only. */
    @media (max-width: 767px) {
      .table-wrap {
        overflow: visible;
        border: 0;
      }
      .table,
      .table tbody,
      .table tr,
      .table th {
        display: block;
      }
      .table thead {
        position: absolute;
        width: 1px;
        height: 1px;
        overflow: hidden;
        clip-path: inset(50%);
      }
      .table tbody tr {
        padding: 10px 0;
        border-bottom: 1px solid var(--line);
      }
      .table tbody tr:last-child {
        border-bottom: 0;
      }
      .table tbody th,
      .table tbody td {
        padding: 2px 0;
        border: 0;
        white-space: normal;
      }
      .table tbody th {
        padding-bottom: 4px;
        font-size: 15px;
      }
      .table tbody td {
        display: grid;
        grid-template-columns: auto minmax(0, 1fr);
        gap: 0 12px;
      }
      .table tbody td::before {
        content: attr(data-label);
        color: var(--text-muted);
        font-weight: 400;
        text-align: left;
      }
      .sub {
        grid-column: 2;
      }
    }
  `,
})
export class RepriceDialogComponent implements OnInit {
  protected readonly ref = inject<UiDialogRef<boolean>>(UiDialogRef);
  protected readonly data = inject<RepriceDialogData>(DIALOG_DATA);
  protected readonly loading = signal(true);
  protected readonly error = signal('');
  private readonly result = signal<RepriceOrdersResponse | null>(null);
  protected readonly summary = computed(() => {
    const r = this.result();
    return r ? repriceSummary(r) : null;
  });
  protected readonly lines = computed(() => repriceLines(this.result()?.rows ?? []));

  ngOnInit(): void {
    void this.load();
  }

  private async load(): Promise<void> {
    try {
      this.result.set(await this.data.preview());
    } catch (err) {
      this.error.set(err instanceof Error ? err.message : '讀取失敗，請再試一次');
    } finally {
      this.loading.set(false);
    }
  }

  protected async confirm(): Promise<void> {
    if (this.ref.submitting() || this.loading()) return;
    this.error.set('');
    this.ref.submitting.set(true);
    try {
      await this.data.apply();
      this.ref.submitting.set(false);
      this.ref.close(true);
    } catch (err) {
      this.ref.submitting.set(false);
      this.error.set(err instanceof Error ? err.message : '操作失敗，請再試一次');
    }
  }
}
