import { ChangeDetectionStrategy, Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { IDLE_FALLBACK_MS, preloadWhenIdle } from './idle-preload';

const load = vi.fn<() => Promise<unknown>>();
/** Fake timers would otherwise bring an idle callback of their own. */
const ONLY_TIMEOUTS = {
  toFake: ['setTimeout', 'clearTimeout'] as ('setTimeout' | 'clearTimeout')[],
};

@Component({ changeDetection: ChangeDetectionStrategy.OnPush, template: '' })
class PageComponent {
  constructor() {
    preloadWhenIdle(load);
  }
}

function render() {
  const fixture = TestBed.createComponent(PageComponent);
  fixture.detectChanges();
  return fixture;
}

describe('preloadWhenIdle', () => {
  afterEach(() => {
    vi.useRealTimers();
    vi.unstubAllGlobals();
    Reflect.deleteProperty(navigator, 'connection');
    load.mockReset();
  });

  it('fetches once the browser says it is idle, not before', () => {
    load.mockResolvedValue(undefined);
    let idle: (() => void) | undefined;
    vi.stubGlobal('requestIdleCallback', (run: () => void) => ((idle = run), 7));
    vi.stubGlobal('cancelIdleCallback', vi.fn());
    const fixture = render();
    expect(load).not.toHaveBeenCalled();
    idle?.();
    expect(load).toHaveBeenCalledTimes(1);
    fixture.destroy();
  });

  it('waits two seconds where the browser has no idle callback', () => {
    load.mockResolvedValue(undefined);
    vi.stubGlobal('requestIdleCallback', undefined);
    vi.useFakeTimers(ONLY_TIMEOUTS);
    const fixture = render();
    vi.advanceTimersByTime(IDLE_FALLBACK_MS - 1);
    expect(load).not.toHaveBeenCalled();
    vi.advanceTimersByTime(1);
    expect(load).toHaveBeenCalledTimes(1);
    fixture.destroy();
  });

  it('fetches nothing when the device asks to save data', () => {
    Object.defineProperty(navigator, 'connection', {
      value: { saveData: true },
      configurable: true,
    });
    vi.stubGlobal('requestIdleCallback', undefined);
    vi.useFakeTimers(ONLY_TIMEOUTS);
    const fixture = render();
    vi.advanceTimersByTime(60_000);
    expect(load).not.toHaveBeenCalled();
    fixture.destroy();
  });

  it('fetches nothing once the page has been left', () => {
    const cancel = vi.fn();
    vi.stubGlobal('requestIdleCallback', () => 7);
    vi.stubGlobal('cancelIdleCallback', cancel);
    render().destroy();
    expect(cancel).toHaveBeenCalledWith(7);

    vi.stubGlobal('requestIdleCallback', undefined);
    vi.useFakeTimers(ONLY_TIMEOUTS);
    render().destroy();
    vi.advanceTimersByTime(60_000);
    expect(load).not.toHaveBeenCalled();
  });

  it('lets a failed fetch pass: the route fetches again when it is opened', async () => {
    load.mockRejectedValue(new Error('offline'));
    let idle: (() => void) | undefined;
    vi.stubGlobal('requestIdleCallback', (run: () => void) => ((idle = run), 7));
    vi.stubGlobal('cancelIdleCallback', vi.fn());
    const fixture = render();
    idle?.();
    await Promise.resolve();
    expect(load).toHaveBeenCalledTimes(1);
    fixture.destroy();
  });
});
