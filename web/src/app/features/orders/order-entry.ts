import { ChangeDetectionStrategy, Component, input } from '@angular/core';
import { RouterLink } from '@angular/router';

import { UiButton } from '../../shared/ui/button/button';
import { UiRow } from '../../shared/ui/row/row';
import { UiTag } from '../../shared/ui/tag/tag';
import { ProductImageComponent } from '../groupbuy/product-image';
import type { OrderCard } from './my-orders';

/**
 * One order or registration on /orders: the row opens it (cover, name, what
 * is on it, the amount, the group buy's or event's status at the right), and
 * the strip under the row says whose turn it is. What has to be done has its
 * own link in the strip, outside the row's link; anything else about the
 * same entry (取貨 QR, 報到 QR) is projected under it.
 */
@Component({
  selector: 'app-order-entry',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [RouterLink, ProductImageComponent, UiButton, UiRow, UiTag],
  template: `
    <a uiRow class="row" [routerLink]="card().link">
      <app-product-image
        uiRowCover
        class="cover"
        [itemId]="card().coverId"
        [url]="card().cover"
        [name]="card().title"
      />
      <strong class="name">{{ card().title }}</strong>
      <span class="line">{{ card().meta }}</span>
      <span class="pay">
        @if (card().payTag; as t) {
          <ui-tag [tone]="t.tone">{{ t.label }}</ui-tag>
        }
        <strong class="amount">{{ card().amount }}</strong>
      </span>
      @if (card().paid) {
        <span class="line">{{ card().paid }}</span>
      }
      <ui-tag uiRowEnd [tone]="card().groupBuyTag.tone">{{ card().groupBuyTag.label }}</ui-tag>
    </a>
    @if (card().actions.length > 0) {
      <div class="now now--warn" data-testid="todo-block">
        <span class="now__text">
          @for (a of card().actions; track a) {
            <span>{{ a }}</span>
          }
        </span>
        @if (card().go; as go) {
          <a uiButton="secondary" size="small" [routerLink]="go.link" [queryParams]="go.query">
            {{ go.label }}
          </a>
        }
      </div>
    } @else if (card().note) {
      <div class="now" data-testid="note-block">{{ card().note }}</div>
    }
    <ng-content />
  `,
  styles: `
    :host {
      display: block;
    }
    .row {
      align-items: flex-start;
    }
    .cover {
      flex: none;
      width: 56px;
      height: 56px;
      border-radius: var(--radius-tag);
    }
    .name {
      font-size: 16px;
    }
    .line {
      color: var(--text-muted);
      font-size: 13px;
    }
    .pay {
      display: flex;
      flex-wrap: wrap;
      align-items: center;
      gap: 2px 8px;
      margin-top: 2px;
    }
    .amount {
      font-size: 18px;
    }
    /* Whose turn it is: amber when it is the member's, tinted when they only wait. */
    .now {
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 12px;
      margin: 0 14px 14px;
      padding: 8px 12px;
      border-radius: var(--radius-tag);
      background: var(--selected);
      font-weight: 700;
      line-height: 1.4;
    }
    .now--warn {
      background: var(--warn-bg);
    }
    .now__text {
      display: grid;
      min-width: 0;
      overflow-wrap: anywhere;
    }
    .now a {
      flex: none;
    }
  `,
})
export class OrderEntryComponent {
  readonly card = input.required<OrderCard>();
}
