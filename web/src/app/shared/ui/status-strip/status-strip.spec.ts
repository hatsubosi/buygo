import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';

import { UiStatusStrip, type UiStripState } from './status-strip';

function render(state: UiStripState, label?: string): HTMLElement {
  const fixture = TestBed.createComponent(UiStatusStrip);
  fixture.componentRef.setInput('state', state);
  fixture.componentRef.setInput('headline', '無法再下單');
  fixture.componentRef.setInput('deadline', '10/31（六）23:59');
  if (label !== undefined) fixture.componentRef.setInput('label', label);
  fixture.detectChanges();
  return fixture.nativeElement as HTMLElement;
}

describe('UiStatusStrip', () => {
  it('labels each state', () => {
    expect(render('open').querySelector('.label')?.textContent).toBe('開放中');
    expect(render('closing').querySelector('.label')?.textContent).toBe('最後 24 小時');
    expect(render('closed').querySelector('.label')?.textContent).toBe('已截止');
  });

  it('takes a label that names the status instead', () => {
    const el = render('closed', '草稿');
    expect(el.querySelector('.label')?.textContent).toBe('草稿');
    expect(el.classList).toContain('state-closed');
  });
});
