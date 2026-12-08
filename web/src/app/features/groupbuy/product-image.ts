import { ChangeDetectionStrategy, Component, input, signal } from '@angular/core';

/**
 * A product picture, loaded lazily and without a referrer (frontend.md
 * 外部內容); the gradient of 設計變數 when there is none or it fails.
 * Decorative: the link around it carries the name.
 */
@Component({
  selector: 'app-product-image',
  changeDetection: ChangeDetectionStrategy.OnPush,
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
      background: var(--cover-gradient);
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
  readonly url = input('');
  protected readonly failed = signal(false);
}
