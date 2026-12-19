import {
  ChangeDetectionStrategy,
  Component,
  booleanAttribute,
  computed,
  input,
  signal,
} from '@angular/core';

import { coverColour } from '../../shared/utils/cover-colour';

/**
 * A picture, loaded lazily and without a referrer (frontend.md 外部內容).
 * When there is none or it fails: the flat colour of the item's own (`itemId`),
 * or, where the caller sets `gradient` (only the home page), the gradient of
 * 設計變數.
 * Decorative: the link around it carries the name.
 */
@Component({
  selector: 'app-product-image',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '[style.background]': 'background()' },
  template: `
    @if (url() && !failed()) {
      <img
        [src]="url()"
        alt=""
        loading="lazy"
        decoding="async"
        referrerpolicy="no-referrer"
        (error)="failed.set(true)"
      />
    }
  `,
  styles: `
    :host {
      display: block;
      width: 100%;
      height: 100%;
      overflow: hidden;
    }
    img {
      display: block;
      width: 100%;
      height: 100%;
      object-fit: cover;
    }
  `,
})
export class ProductImageComponent {
  /** The ID of the product, group buy or event shown; '' while it has none yet. */
  readonly itemId = input.required<string>();
  readonly url = input('');
  /** The home page's gradient instead of the item's flat colour. */
  readonly gradient = input(false, { transform: booleanAttribute });
  protected readonly background = computed(() =>
    this.gradient() ? 'var(--cover-gradient)' : coverColour(this.itemId()),
  );
  protected readonly failed = signal(false);
}
