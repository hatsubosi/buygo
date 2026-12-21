import { TestBed } from '@angular/core/testing';
import {
  NavigationCancel,
  NavigationCancellationCode,
  NavigationEnd,
  NavigationStart,
  Router,
  type Event,
} from '@angular/router';
import { Subject } from 'rxjs';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { Busy } from './busy';
import { BusyLineComponent } from './busy-line';

describe('Busy', () => {
  let events: Subject<Event>;
  let busy: Busy;

  const start = (id: number) => events.next(new NavigationStart(id, '/x'));
  const end = (id: number) => events.next(new NavigationEnd(id, '/x', '/x'));
  const cancel = (id: number) =>
    events.next(
      new NavigationCancel(id, '/x', '', NavigationCancellationCode.SupersededByNewNavigation),
    );
  /** Lets the effects run, then moves the clock. */
  const pass = (ms: number) => {
    TestBed.tick();
    vi.advanceTimersByTime(ms);
    TestBed.tick();
  };

  beforeEach(() => {
    vi.useFakeTimers();
    events = new Subject<Event>();
    TestBed.configureTestingModule({ providers: [{ provide: Router, useValue: { events } }] });
    busy = TestBed.inject(Busy);
  });

  afterEach(() => vi.useRealTimers());

  it('leaves the first navigation to the boot screen: no line however long it takes', () => {
    start(1);
    expect(busy.navigating()).toBe(true);
    pass(5000);
    expect(busy.line()).toBe(false);
    end(1);
    expect(busy.navigating()).toBe(false);
  });

  it('runs the line once a later navigation has taken more than 300 ms, and stops it when the page is in', () => {
    start(1);
    end(1);
    start(2);
    pass(299);
    expect(busy.line()).toBe(false);
    pass(1);
    expect(busy.line()).toBe(true);
    expect(busy.stale()).toBe(false);
    end(2);
    pass(0);
    expect(busy.line()).toBe(false);
  });

  it('shows nothing for a navigation that is in within 300 ms', () => {
    start(1);
    end(1);
    start(2);
    pass(200);
    end(2);
    pass(1000);
    expect(busy.line()).toBe(false);
  });

  it('keeps waiting for the newest navigation when the one it replaced is called off', () => {
    start(1);
    end(1);
    start(2);
    start(3);
    cancel(2);
    expect(busy.navigating()).toBe(true);
    end(3);
    expect(busy.navigating()).toBe(false);
  });

  it('fades what is read again and runs the line after 300 ms, until every read has settled', async () => {
    let finish!: () => void;
    let fail!: (reason: Error) => void;
    const first = busy.reread(new Promise<void>((resolve) => (finish = resolve)));
    const second = busy.reread(new Promise<void>((_, reject) => (fail = reject)));
    second.catch(() => undefined);
    pass(299);
    expect(busy.stale()).toBe(false);
    pass(1);
    expect(busy.stale()).toBe(true);
    expect(busy.line()).toBe(true);

    finish();
    await first;
    pass(0);
    expect(busy.stale()).toBe(true);
    fail(new Error('讀不到'));
    await second.catch(() => undefined);
    pass(0);
    expect(busy.stale()).toBe(false);
    expect(busy.line()).toBe(false);
  });

  it('hands back what the read gave, and its failure', async () => {
    await expect(busy.reread(Promise.resolve(7))).resolves.toBe(7);
    await expect(busy.reread(Promise.reject(new Error('讀不到')))).rejects.toThrow('讀不到');
  });

  it('draws the line as a progress bar named 載入中 only while it is on', async () => {
    const fixture = TestBed.createComponent(BusyLineComponent);
    fixture.detectChanges();
    const line = () => (fixture.nativeElement as HTMLElement).querySelector('.line');
    expect(line()).toBeNull();
    let finish!: () => void;
    const read = busy.reread(new Promise<void>((resolve) => (finish = resolve)));
    pass(300);
    fixture.detectChanges();
    expect(line()?.getAttribute('role')).toBe('progressbar');
    expect(line()?.getAttribute('aria-label')).toBe('載入中');
    finish();
    await read;
    pass(0);
    fixture.detectChanges();
    expect(line()).toBeNull();
  });
});
