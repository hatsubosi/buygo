import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';
import { UiTag } from './tag';

describe('UiTag', () => {
  it('takes the look of its tone, and comes down only when it is fresh', () => {
    const fixture = TestBed.createComponent(UiTag);
    fixture.componentRef.setInput('tone', 'done');
    fixture.detectChanges();
    const el = fixture.nativeElement as HTMLElement;
    expect(el.classList.contains('tone-done')).toBe(true);
    expect(el.classList.contains('is-fresh')).toBe(false);
    fixture.componentRef.setInput('fresh', true);
    fixture.detectChanges();
    expect([...el.classList].sort()).toEqual(['is-fresh', 'tone-done']);
  });
});
