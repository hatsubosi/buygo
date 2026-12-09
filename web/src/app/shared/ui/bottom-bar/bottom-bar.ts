import { afterNextRender, DestroyRef, Directive, ElementRef, inject } from '@angular/core';

/**
 * Put on a bar that is fixed to the bottom of the viewport (frontend.md
 * 「導覽」, 「提示訊息」). While the bar is shown it sets `has-bottom-bar` on
 * <body> and its height (padding and safe area included) in
 * `--bottom-bar-height`, so the toast host sits 12px above it and the page
 * can leave room for it. The height is measured, so a bar that is hidden by
 * CSS (display: none) counts as no bar. Both are removed on destroy.
 */
@Directive({ selector: '[uiBottomBar]' })
export class UiBottomBar {
  private readonly el = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;

  constructor() {
    const body = document.body;
    const measure = () => {
      const height = this.el.offsetHeight;
      body.classList.toggle('has-bottom-bar', height > 0);
      if (height > 0) body.style.setProperty('--bottom-bar-height', `${height}px`);
      else body.style.removeProperty('--bottom-bar-height');
    };
    const clear = () => {
      body.classList.remove('has-bottom-bar');
      body.style.removeProperty('--bottom-bar-height');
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
