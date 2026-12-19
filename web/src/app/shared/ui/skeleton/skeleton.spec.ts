import { Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { SKELETON_DELAY_MS, UiSkeleton } from './skeleton';

@Component({
  imports: [UiSkeleton],
  template: `<ui-skeleton id="sheet" shape="sheet" [rows]="4" /><ui-skeleton
      id="form"
      shape="form"
      [rows]="2"
    />`,
})
class Host {}

describe('UiSkeleton', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it('shows nothing for the first 300 ms, then the rows', () => {
    const fixture = TestBed.createComponent(UiSkeleton);
    fixture.detectChanges();
    const el = fixture.nativeElement as HTMLElement;
    expect(el.getAttribute('role')).toBe('status');
    expect(el.querySelectorAll('.row').length).toBe(0);

    vi.advanceTimersByTime(SKELETON_DELAY_MS - 1);
    fixture.detectChanges();
    expect(el.querySelectorAll('.row').length).toBe(0);

    vi.advanceTimersByTime(1);
    fixture.detectChanges();
    expect(el.querySelectorAll('.row').length).toBe(3);
    expect(el.classList).toContain('list');
    expect(el.querySelector('.head')).toBeNull();
    expect(SKELETON_DELAY_MS).toBe(300);
  });

  it('takes the shape of one sheet or of a form', () => {
    const fixture = TestBed.createComponent(Host);
    fixture.detectChanges();
    vi.advanceTimersByTime(SKELETON_DELAY_MS);
    fixture.detectChanges();
    const sheet = fixture.nativeElement.querySelector('#sheet') as HTMLElement;
    const form = fixture.nativeElement.querySelector('#form') as HTMLElement;
    expect(sheet.classList).toContain('sheet');
    expect(sheet.querySelectorAll('.head').length).toBe(1);
    expect(sheet.querySelectorAll('.row').length).toBe(4);
    expect(form.classList).toContain('form');
    expect(form.querySelector('.head')).toBeNull();
    expect(form.querySelectorAll('.row').length).toBe(2);
  });
});
