import { ChangeDetectionStrategy, Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Busy } from '../../../core/layout/busy';
import { UiReread } from './reread';

@Component({
  imports: [UiReread],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `<ul uiReread>
    <li>冬季東京藥妝</li>
  </ul>`,
})
class HostComponent {}

describe('UiReread', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it('fades and says it is busy once a read has taken more than 300 ms, and comes back after', async () => {
    const fixture = TestBed.createComponent(HostComponent);
    fixture.detectChanges();
    const list = (fixture.nativeElement as HTMLElement).querySelector('ul') as HTMLElement;
    expect(list.classList).toContain('ui-reread');
    expect(list.classList).not.toContain('ui-stale');

    let finish!: () => void;
    const read = TestBed.inject(Busy).reread(new Promise<void>((resolve) => (finish = resolve)));
    TestBed.tick();
    vi.advanceTimersByTime(299);
    fixture.detectChanges();
    expect(list.classList).not.toContain('ui-stale');
    vi.advanceTimersByTime(1);
    fixture.detectChanges();
    expect(list.classList).toContain('ui-stale');
    expect(list.getAttribute('aria-busy')).toBe('true');

    finish();
    await read;
    fixture.detectChanges();
    expect(list.classList).not.toContain('ui-stale');
    expect(list.hasAttribute('aria-busy')).toBe(false);
  });
});
