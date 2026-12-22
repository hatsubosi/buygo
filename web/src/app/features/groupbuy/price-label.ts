import { ChangeDetectionStrategy, Component, input } from '@angular/core';

/**
 * A price on the group-buy and product pages: the amount, after 「VIP 價」 when
 * it is the viewer's own (VP-08). The two sit on one line where there is room;
 * where there is not, the label takes its own line above. Neither one breaks.
 */
@Component({
  selector: 'app-price-label',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `@if (price().lead) {
      <span class="lead">{{ price().lead }}</span>&ngsp;
    }
    <span>{{ price().amount }}</span>`,
  styles: `
    :host {
      display: inline-flex;
      flex-wrap: wrap;
      align-items: baseline;
      column-gap: 4px;
      line-height: 1.3;
    }

    span {
      white-space: nowrap;
    }

    .lead {
      font-size: 13px;
    }
  `,
})
export class PriceLabelComponent {
  readonly price = input.required<{ lead: string; amount: string }>();
}
