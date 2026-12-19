import { ChangeDetectionStrategy, Component, booleanAttribute, input } from '@angular/core';

/**
 * A page in two columns from 900px: the content at the left and a 360px
 * column at the right, for a summary or what there is to press. Below 900px
 * they stack in the order they are in the page, which is also the order the
 * keyboard follows: `[uiSide]` comes after the content (an order summary),
 * `[uiSideFirst]` before it (the home page's announcements). A page uses one
 * of the two. `sticky` keeps the right column in view while the content
 * scrolls. With nothing in either, the content takes the whole width.
 */
@Component({
  selector: 'ui-columns',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '[class.sticky]': 'sticky()' },
  template: `<div class="side"><ng-content select="[uiSideFirst]" /></div>
    <div class="main"><ng-content /></div>
    <div class="side"><ng-content select="[uiSide]" /></div>`,
  styles: `
    :host {
      display: grid;
      grid-template-columns: minmax(0, 1fr);
      gap: 16px;
    }
    .main,
    .side {
      min-width: 0;
    }
    .side:empty {
      display: none;
    }
    @media (min-width: 900px) {
      :host {
        grid-template-columns: minmax(0, 1fr) 360px;
        gap: 32px;
        align-items: start;
      }
      :host:not(:has(> .side:not(:empty))) {
        grid-template-columns: minmax(0, 1fr);
      }
      .main {
        grid-row: 1;
        grid-column: 1;
      }
      .side {
        grid-row: 1;
        grid-column: 2;
      }
      :host(.sticky) .side {
        position: sticky;
        top: 20px;
      }
    }
  `,
})
export class UiColumns {
  readonly sticky = input(false, { transform: booleanAttribute });
}
