import { ChangeDetectionStrategy, Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { tokenMs, UiCollapse } from './collapse';

@Component({
  imports: [UiCollapse],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `<div id="box" [uiCollapse]="open()">內容</div>`,
})
class Host {
  readonly open = signal(true);
}

function setup(open: boolean) {
  const fixture = TestBed.createComponent(Host);
  fixture.componentInstance.open.set(open);
  fixture.detectChanges();
  const box = (fixture.nativeElement as HTMLElement).querySelector('#box') as HTMLElement;
  return { fixture, box };
}

/** What `animate` was given, and a way to end the animation. */
function fakeAnimate(box: HTMLElement) {
  const calls: { frames: Keyframe[]; options: KeyframeAnimationOptions }[] = [];
  const animations: { onfinish: (() => void) | null; cancel: ReturnType<typeof vi.fn> }[] = [];
  box.animate = ((frames: Keyframe[], options: KeyframeAnimationOptions) => {
    calls.push({ frames, options });
    const animation = { onfinish: null, cancel: vi.fn() };
    animations.push(animation);
    return animation as unknown as Animation;
  }) as HTMLElement['animate'];
  return { calls, animations };
}

describe('UiCollapse', () => {
  afterEach(() => {
    document.documentElement.style.removeProperty('--t-slow');
    document.documentElement.style.removeProperty('--ease');
  });

  it('reads a duration token in ms or s, and 0 when it is not set', () => {
    const el = document.documentElement;
    expect(tokenMs(el, '--t-slow')).toBe(0);
    el.style.setProperty('--t-slow', '320ms');
    expect(tokenMs(el, '--t-slow')).toBe(320);
    el.style.setProperty('--t-slow', '0.32s');
    expect(tokenMs(el, '--t-slow')).toBe(320);
  });

  it('arrives as it is: shown or hidden, with no motion', () => {
    expect(setup(true).box.hidden).toBe(false);
    const { box } = setup(false);
    expect(box.hidden).toBe(true);
  });

  it('just hides and shows when the durations are 0 (less motion)', () => {
    const { fixture, box } = setup(true);
    const { calls } = fakeAnimate(box);
    fixture.componentInstance.open.set(false);
    fixture.detectChanges();
    expect(box.hidden).toBe(true);
    fixture.componentInstance.open.set(true);
    fixture.detectChanges();
    expect(box.hidden).toBe(false);
    expect(calls).toEqual([]);
  });

  it('shrinks to nothing and is hidden only once that is over', () => {
    document.documentElement.style.setProperty('--t-slow', '320ms');
    document.documentElement.style.setProperty('--ease', 'cubic-bezier(0.3, 0, 0.2, 1)');
    const { fixture, box } = setup(true);
    const { calls, animations } = fakeAnimate(box);
    fixture.componentInstance.open.set(false);
    fixture.detectChanges();
    expect(box.hidden).toBe(false);
    expect(calls[0].options).toEqual({ duration: 320, easing: 'cubic-bezier(0.3, 0, 0.2, 1)' });
    expect(calls[0].frames.map((f) => f['opacity'])).toEqual([1, 0]);
    expect(calls[0].frames[1]['height']).toBe('0px');
    expect(calls[0].frames.every((f) => f['overflow'] === 'hidden')).toBe(true);
    animations[0].onfinish?.();
    expect(box.hidden).toBe(true);
  });

  it('opens by the same motion backwards, and drops a motion that is cut short', () => {
    document.documentElement.style.setProperty('--t-slow', '320ms');
    const { fixture, box } = setup(false);
    const { calls, animations } = fakeAnimate(box);
    fixture.componentInstance.open.set(true);
    fixture.detectChanges();
    expect(box.hidden).toBe(false);
    expect(calls[0].frames.map((f) => f['opacity'])).toEqual([0, 1]);
    expect(calls[0].options.easing).toBe('ease');
    // Folded again before it finished: the first motion is cancelled, the second decides.
    fixture.componentInstance.open.set(false);
    fixture.detectChanges();
    expect(animations[0].cancel).toHaveBeenCalled();
    animations[1].onfinish?.();
    expect(box.hidden).toBe(true);
  });
});
