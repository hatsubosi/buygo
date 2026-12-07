import { TestBed } from '@angular/core/testing';
import { SKELETON_DELAY_MS, UiSkeleton } from './skeleton';

describe('UiSkeleton', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it('shows nothing for the first 300 ms, then the rows', () => {
    const fixture = TestBed.createComponent(UiSkeleton);
    fixture.detectChanges();
    const el = fixture.nativeElement as HTMLElement;
    expect(el.getAttribute('role')).toBe('status');
    expect(el.querySelectorAll('.card').length).toBe(0);

    vi.advanceTimersByTime(SKELETON_DELAY_MS - 1);
    fixture.detectChanges();
    expect(el.querySelectorAll('.card').length).toBe(0);

    vi.advanceTimersByTime(1);
    fixture.detectChanges();
    expect(el.querySelectorAll('.card').length).toBe(3);
    expect(SKELETON_DELAY_MS).toBe(300);
  });
});
