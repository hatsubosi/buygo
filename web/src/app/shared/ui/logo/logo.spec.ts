import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';

import { UiLogo } from './logo';

describe('UiLogo', () => {
  it('says the name once, with the mark hidden from a screen reader', () => {
    const fixture = TestBed.createComponent(UiLogo);
    fixture.detectChanges();
    const el = fixture.nativeElement as HTMLElement;
    expect(el.textContent?.trim()).toBe('BuyGo');
    expect(el.querySelector('svg')?.getAttribute('aria-hidden')).toBe('true');
  });
});
