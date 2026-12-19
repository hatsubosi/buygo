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
 * When there is none or it fails: the flat colour of the item's own (`itemId`)
 * with the first character of `name` on it, the way an unprinted cover carries
 * only its title. `muted` draws that placeholder grey, for something closed.
 * Decorative: the link around it carries the name.
 */
@Component({
  selector: 'app-product-image',
  changeDetection: ChangeDetectionStrategy.OnPush,
  host: { '[style.background]': 'background()', '[class.muted]': 'muted()' },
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
    } @else if (letter()) {
      <span class="letter" aria-hidden="true">{{ letter() }}</span>
    }
  `,
  styles: `
    :host {
      display: grid;
      place-items: center;
      width: 100%;
      height: 100%;
      overflow: hidden;
      color: var(--on-cover);
    }
    :host(.muted) {
      color: var(--text-muted);
    }
    img {
      display: block;
      width: 100%;
      height: 100%;
      object-fit: cover;
    }
    .letter {
      font-size: var(--cover-letter-size, 26px);
      font-weight: 900;
      line-height: 1;
    }
  `,
})
export class ProductImageComponent {
  /** The ID of the product, group buy or event shown; '' while it has none yet. */
  readonly itemId = input.required<string>();
  readonly url = input('');
  /** What the item is called; its first character stands in for a missing picture. */
  readonly name = input('');
  readonly muted = input(false, { transform: booleanAttribute });
  protected readonly failed = signal(false);
  protected readonly background = computed(() =>
    this.muted() && !(this.url() && !this.failed())
      ? 'var(--surface-sunken)'
      : coverColour(this.itemId()),
  );
  protected readonly letter = computed(() => [...this.name().trim()][0] ?? '');
}
