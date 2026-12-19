import { ChangeDetectionStrategy, Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';

import { UiSteps } from './steps';

@Component({
  imports: [UiSteps],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `<ui-steps label="下單步驟" [steps]="steps()" [current]="current()" />`,
})
class Host {
  readonly steps = signal(['選商品', '取貨與聯絡', '確認送出']);
  readonly current = signal(1);
}

function setup() {
  const fixture = TestBed.createComponent(Host);
  fixture.detectChanges();
  const el = fixture.nativeElement as HTMLElement;
  const items = () => [...el.querySelectorAll('li')];
  return { fixture, el, items };
}

describe('UiSteps', () => {
  it('numbers the steps in a named list', () => {
    const { el, items } = setup();
    expect(el.querySelector('ol')?.getAttribute('aria-label')).toBe('下單步驟');
    expect(items().map((li) => li.textContent?.trim())).toEqual([
      '1 選商品',
      '2 取貨與聯絡',
      '3 確認送出',
    ]);
  });

  it('marks the current step for a screen reader and the ones before it as done', () => {
    const { fixture, items } = setup();
    expect(items().map((li) => li.getAttribute('aria-current'))).toEqual([null, 'step', null]);
    expect(items().map((li) => li.classList.contains('done'))).toEqual([true, false, false]);
    fixture.componentInstance.current.set(2);
    fixture.detectChanges();
    expect(items().map((li) => li.getAttribute('aria-current'))).toEqual([null, null, 'step']);
    expect(items().map((li) => li.classList.contains('done'))).toEqual([true, true, false]);
  });

  it('shares the width evenly up to three steps, and by the length of the names beyond', () => {
    const { fixture, el } = setup();
    const columns = () => el.querySelector<HTMLElement>('ol')?.style.gridTemplateColumns;
    // jsdom writes the zero with its unit.
    expect(columns()).toBe('repeat(3, minmax(0px, 1fr))');
    fixture.componentInstance.steps.set(['選商品', '注意事項', '取貨與聯絡', '確認送出']);
    fixture.detectChanges();
    expect(columns()).toBe('minmax(0px, 5fr) minmax(0px, 6fr) minmax(0px, 7fr) minmax(0px, 6fr)');
  });
});
