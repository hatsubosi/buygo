import { ChangeDetectionStrategy, Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';

import { UiRoute, type UiRouteStop } from './route';

@Component({
  imports: [UiRoute],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `<ui-route label="到貨進度" [stops]="stops()" />`,
})
class Host {
  readonly stops = signal<UiRouteStop[]>([
    { label: '下單完成', note: '2 件' },
    { label: '海外抵達', passed: true },
    { label: '海外發送', passed: true },
    { label: '國內抵達', note: '1 件' },
    { label: '發送完成' },
  ]);
}

function setup() {
  const fixture = TestBed.createComponent(Host);
  fixture.detectChanges();
  const el = fixture.nativeElement as HTMLElement;
  const items = () => [...el.querySelectorAll('li')];
  return { fixture, el, items };
}

describe('UiRoute', () => {
  it('lists the stops in order under the name of the route', () => {
    const { el, items } = setup();
    expect(el.querySelector('ol')?.getAttribute('aria-label')).toBe('到貨進度');
    expect(items().map((li) => li.firstChild?.textContent?.trim())).toEqual([
      '下單完成',
      '海外抵達',
      '海外發送',
      '國內抵達',
      '發送完成',
    ]);
  });

  it('lights the stops that hold something and says how much', () => {
    const { items } = setup();
    expect(items().map((li) => li.querySelector('b')?.textContent ?? '')).toEqual([
      '2 件',
      '',
      '',
      '1 件',
      '',
    ]);
    expect(items().map((li) => li.classList.contains('here'))).toEqual([
      true,
      false,
      false,
      true,
      false,
    ]);
  });

  it('marks what was passed, and a lit stop is never drawn as passed', () => {
    const { fixture, items } = setup();
    expect(items().map((li) => li.classList.contains('passed'))).toEqual([
      false,
      true,
      true,
      false,
      false,
    ]);
    fixture.componentInstance.stops.set([
      { label: '下單完成', note: '3 件', passed: true },
      { label: '海外抵達' },
    ]);
    fixture.detectChanges();
    expect(items().map((li) => li.className)).toEqual(['here', '']);
  });

  it('gives every stop the same width', () => {
    const { el } = setup();
    // jsdom writes the zero with its unit.
    expect(el.querySelector('ol')?.style.gridTemplateColumns).toBe('repeat(5, minmax(0px, 1fr))');
  });
});
