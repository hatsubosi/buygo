import { TestBed } from '@angular/core/testing';

import { UiKeptTextComponent } from './kept-text';

describe('UiKeptTextComponent', () => {
  it.each([
    ['公仔盒・A 款・第 1 套 ×1', '第 1 套 ×1'],
    ['公仔盒・第 12 套', '第 12 套'],
    ['HEATTECH・黑 M ×2', ''],
    ['已訂的 2 件照下單時的單價', '下單時的單價'],
    ['黑 S：已訂的 2 件照下單時的單價', '下單時的單價'],
  ])('keeps the tail of %s together', async (text, kept) => {
    const fixture = TestBed.createComponent(UiKeptTextComponent);
    fixture.componentRef.setInput('text', text);
    await fixture.whenStable();
    const el = fixture.nativeElement as HTMLElement;
    expect(el.textContent).toBe(text);
    const tail = el.querySelector<HTMLElement>('.kept');
    expect(tail?.textContent).toBe(kept);
    expect(tail && getComputedStyle(tail).whiteSpace).toBe('nowrap');
  });
});
