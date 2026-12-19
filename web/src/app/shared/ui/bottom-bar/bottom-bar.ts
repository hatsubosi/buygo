import {
  afterNextRender,
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  inject,
  input,
  ViewEncapsulation,
} from '@angular/core';

/**
 * Put on a bar that is fixed to the bottom of the viewport (frontend.md
 * 「導覽」, 「提示訊息」). While the bar is shown it sets `has-bottom-bar` on
 * <body> and its height (padding and safe area included) in
 * `--bottom-bar-height`, so the toast host sits 12px above it and the page
 * can leave room for it. The height is measured, so a bar that is hidden by
 * CSS (display: none) or not fixed on this width counts as no bar. Both are removed on destroy.
 *
 * With `uiBottomBar="row"` or `"column"` it also draws the bar: `row` is an
 * amount at the left and the button at the right (下單, 結帳); `column` is a
 * full-width button with one line of explanation over or under it (儲存, 送出).
 * A bare `uiBottomBar` leaves the look to the page.
 */
@Component({
  selector: '[uiBottomBar]',
  changeDetection: ChangeDetectionStrategy.OnPush,
  encapsulation: ViewEncapsulation.None,
  host: {
    '[class.ui-bottom-bar]': 'layout() !== ""',
    '[class.ui-bottom-bar--column]': 'layout() === "column"',
  },
  template: `<ng-content />`,
  styles: `
    .ui-bottom-bar {
      position: fixed;
      inset: auto 0 0;
      z-index: 10;
      display: flex;
      align-items: center;
      justify-content: space-between;
      gap: 12px;
      box-sizing: border-box;
      padding: 10px var(--page-gutter) calc(12px + env(safe-area-inset-bottom));
      border-top: 1.5px solid var(--edge);
      background: var(--surface);
    }
    .ui-bottom-bar--column {
      flex-direction: column;
      align-items: stretch;
      gap: 4px;
    }
    .ui-bottom-bar--column > .ui-btn {
      height: 48px;
    }
  `,
})
export class UiBottomBar {
  readonly layout = input<'' | 'row' | 'column'>('', { alias: 'uiBottomBar' });
  private readonly el = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;

  constructor() {
    const body = document.body;
    // On the root, so the page's scroll-padding (styles/base.css) sees it too.
    const root = document.documentElement;
    const measure = () => {
      const fixed = getComputedStyle(this.el).position === 'fixed';
      const height = fixed ? this.el.offsetHeight : 0;
      body.classList.toggle('has-bottom-bar', height > 0);
      if (height > 0) root.style.setProperty('--bottom-bar-height', `${height}px`);
      else root.style.removeProperty('--bottom-bar-height');
    };
    const clear = () => {
      body.classList.remove('has-bottom-bar');
      root.style.removeProperty('--bottom-bar-height');
    };
    let observer: ResizeObserver | undefined;
    afterNextRender(() => {
      measure();
      if (typeof ResizeObserver !== 'undefined') {
        observer = new ResizeObserver(measure);
        observer.observe(this.el);
      }
    });
    inject(DestroyRef).onDestroy(() => {
      observer?.disconnect();
      clear();
    });
  }
}
