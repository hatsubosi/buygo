import { DestroyRef, Directive, effect, ElementRef, inject, input } from '@angular/core';

/** A duration token of tokens.css in milliseconds; 0 when it is not set (or the device asks for less motion). */
export function tokenMs(el: Element, name: string): number {
  const value = getComputedStyle(el).getPropertyValue(name).trim();
  const n = Number.parseFloat(value);
  if (!Number.isFinite(n)) return 0;
  return value.endsWith('ms') ? n : n * 1000;
}

/**
 * Folds an element away and back (frontend.md「動作」, the slow one): its
 * height goes to 0 while it fades, then it is hidden; opening is the same
 * backwards. Two of them with opposite values swap one thing for another in
 * place without the page jumping.
 * Nothing moves the first time (the page arrives as it is), nor when the
 * device asks for less motion: `--t-slow` is 0 then.
 * `<ul [uiCollapse]="!folded()"> … </ul>`
 */
@Directive({ selector: '[uiCollapse]' })
export class UiCollapse {
  /** Shown (true) or folded away. */
  readonly open = input.required<boolean>({ alias: 'uiCollapse' });

  private readonly el = inject<ElementRef<HTMLElement>>(ElementRef).nativeElement;
  private running: Animation | null = null;
  private shown: boolean | null = null;

  constructor() {
    effect(() => this.move(this.open()));
    inject(DestroyRef).onDestroy(() => this.running?.cancel());
  }

  private move(open: boolean): void {
    if (this.shown === open) return;
    const first = this.shown === null;
    this.shown = open;
    this.running?.cancel();
    this.running = null;
    const el = this.el;
    const ms = first || typeof el.animate !== 'function' ? 0 : tokenMs(el, '--t-slow');
    if (ms <= 0) {
      el.hidden = !open;
      return;
    }
    el.hidden = false;
    const style = getComputedStyle(el);
    const height = el.offsetHeight;
    // A box cannot be lower than its own border and padding. It shrinks to
    // that, and a negative margin takes that much back over the same time, so
    // what follows it moves evenly from start to end.
    const px = (value: string) => Number.parseFloat(value) || 0;
    const floor = height - el.clientHeight + px(style.paddingTop) + px(style.paddingBottom);
    const margin = px(style.marginBottom);
    const full = { height: `${height}px`, opacity: 1, marginBottom: `${margin}px` };
    const shut = { height: `${floor}px`, opacity: 0, marginBottom: `${margin - floor}px` };
    const frames = (open ? [shut, full] : [full, shut]).map((frame) => ({
      ...frame,
      minHeight: '0px',
      overflow: 'hidden',
    }));
    const animation = el.animate(frames, {
      duration: ms,
      easing: style.getPropertyValue('--ease').trim() || 'ease',
    });
    this.running = animation;
    animation.onfinish = () => {
      this.running = null;
      el.hidden = !open;
    };
  }
}
