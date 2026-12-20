import { ChangeDetectionStrategy, Component, input, output } from '@angular/core';
import { RouterLink } from '@angular/router';

import { UiButton } from '../../shared/ui/button/button';
import { UiTag } from '../../shared/ui/tag/tag';
import type { PaymentRow } from './my-order';

/**
 * A member's own payment records, one under the other, inside the 付款紀錄
 * sheet of an order or a registration: how it was paid and the amount, when
 * and where it stands, why it came back. A record that still waits can be
 * changed (on the pay page, `payLink` with `?edit=`) or deleted (`remove`).
 */
@Component({
  selector: 'app-my-payments',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, UiButton, UiTag],
  template: `
    @if (rows().length === 0) {
      <p class="none">還沒有付款紀錄。</p>
    } @else {
      <ul>
        @for (p of rows(); track p.id) {
          <li data-testid="payment">
            <span class="line">
              <strong>{{ p.title }}</strong>
              <span>{{ p.amount }}</span>
            </span>
            <span class="line">
              <span class="when">{{ p.when }}</span>
              <ui-tag [tone]="p.tag.tone">{{ p.tag.label }}</ui-tag>
            </span>
            @if (p.rejectReason) {
              <p class="reject">退回原因：{{ p.rejectReason }}</p>
            }
            @if (p.editable) {
              <span class="actions">
                <a
                  uiButton="text"
                  [routerLink]="payLink()"
                  [queryParams]="{ edit: p.id }"
                  [attr.aria-label]="'修改 ' + p.title + ' ' + p.amount"
                  >修改</a
                >
                <button
                  uiButton="text-danger"
                  type="button"
                  [attr.aria-label]="'刪除 ' + p.title + ' ' + p.amount"
                  (click)="remove.emit(p.id)"
                >
                  刪除
                </button>
              </span>
            }
          </li>
        }
      </ul>
    }
  `,
  styles: `
    :host {
      display: block;
    }
    ul {
      margin: 0;
      padding: 0;
      list-style: none;
    }
    .none {
      margin: 0;
      padding: 12px 14px;
      color: var(--text-muted);
    }
    li {
      display: grid;
      gap: 4px;
      padding: 12px 14px;
    }
    li + li {
      border-top: 1px solid var(--line);
    }
    .line {
      display: flex;
      align-items: baseline;
      justify-content: space-between;
      gap: 12px;
    }
    .line strong {
      min-width: 0;
      overflow-wrap: anywhere;
    }
    .when {
      color: var(--text-muted);
      font-size: 13px;
    }
    .actions {
      display: flex;
      gap: 4px;
      margin-left: -6px;
    }
    .reject {
      margin: 0;
      color: var(--danger);
      font-size: 14px;
      overflow-wrap: anywhere;
    }
  `,
})
export class MyPaymentsComponent {
  readonly rows = input.required<readonly PaymentRow[]>();
  /** The pay page of this order or registration. */
  readonly payLink = input.required<string | readonly unknown[]>();
  readonly remove = output<string>();
}
