import { ChangeDetectionStrategy, Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';

import { UiStationNames, UiStations, type UiStation } from './stations';

const NAMES = ['下單完成', '海外抵達', '海外發送', '國內抵達', '發送完成'];

function cells(...counts: number[]): UiStation[] {
  return NAMES.map((name, i) => ({ name, count: counts[i] ?? 0, ready: name === '國內抵達' }));
}

@Component({
  imports: [UiStations, UiStationNames],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `<ui-station-names [names]="names" /><ui-stations [cells]="cells()" />`,
})
class Host {
  readonly names = NAMES;
  readonly cells = signal(cells(2, 0, 0, 1, 0));
}

function setup() {
  const fixture = TestBed.createComponent(Host);
  fixture.detectChanges();
  const el = fixture.nativeElement as HTMLElement;
  return { fixture, row: el.querySelector('ui-stations') as HTMLElement, el };
}

describe('UiStations', () => {
  it('draws one cell per stop with the number of pieces, and nothing where there are none', () => {
    const { row } = setup();
    const drawn = Array.from(row.querySelectorAll('i'));
    expect(drawn.map((c) => c.textContent?.trim())).toEqual(['2', '', '', '1', '']);
    expect(drawn.map((c) => c.classList.contains('has'))).toEqual([
      true,
      false,
      false,
      true,
      false,
    ]);
  });

  it('marks only the stop that waits for the organizer, and only when pieces are there', () => {
    const { fixture, row } = setup();
    const ready = () => Array.from(row.querySelectorAll('i'), (c) => c.classList.contains('ready'));
    expect(ready()).toEqual([false, false, false, true, false]);
    fixture.componentInstance.cells.set(cells(3));
    fixture.detectChanges();
    expect(ready()).toEqual([false, false, false, false, false]);
  });

  it('reads as one picture that names every stop with pieces', () => {
    const { fixture, row } = setup();
    expect(row.getAttribute('role')).toBe('img');
    expect(row.getAttribute('aria-label')).toBe('下單完成 2、國內抵達 1');
    fixture.componentInstance.cells.set(cells());
    fixture.detectChanges();
    expect(row.getAttribute('aria-label')).toBe('沒有');
  });

  it('lists the names of the stops once, out of the way of a screen reader', () => {
    const { el } = setup();
    const names = el.querySelector('ui-station-names') as HTMLElement;
    expect(names.getAttribute('aria-hidden')).toBe('true');
    expect(Array.from(names.querySelectorAll('span'), (s) => s.textContent)).toEqual(NAMES);
  });
});
