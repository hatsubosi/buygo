import { ChangeDetectionStrategy, Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it, vi } from 'vitest';

import { UiFilters, type UiFilterOption } from './filters';

@Component({
  imports: [UiFilters],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `<ui-filters
    label="篩選訂單"
    [options]="options()"
    [value]="value()"
    (valueChange)="picked($event)"
    (pressed)="pressed($event)"
  />`,
})
class Host {
  readonly options = signal<UiFilterOption<string>[]>([
    { value: 'all', label: '全部', count: 3 },
    { value: 'ready', label: '有貨可出', count: 2 },
    { value: 'store', label: '待填超商資料', count: 0 },
  ]);
  readonly value = signal('all');
  readonly seen = vi.fn();
  readonly pressed = vi.fn();
  picked(value: string): void {
    this.seen(value);
    this.value.set(value);
  }
}

const text = (n: Element) => n.textContent?.replace(/\s+/g, ' ').trim();

function setup() {
  const fixture = TestBed.createComponent(Host);
  fixture.detectChanges();
  const group = (fixture.nativeElement as HTMLElement).querySelector('ui-filters') as HTMLElement;
  const buttons = () => Array.from(group.querySelectorAll('button'));
  return { fixture, group, buttons, host: fixture.componentInstance };
}

describe('UiFilters', () => {
  it('is a named group of buttons, each with its count, the chosen one pressed', () => {
    const { group, buttons } = setup();
    expect(group.getAttribute('role')).toBe('group');
    expect(group.getAttribute('aria-label')).toBe('篩選訂單');
    expect(buttons().map(text)).toEqual(['全部 3', '有貨可出 2', '待填超商資料 0']);
    expect(buttons().map((b) => b.getAttribute('aria-pressed'))).toEqual([
      'true',
      'false',
      'false',
    ]);
  });

  it('tells the page which one was picked, and nothing when it is already chosen', () => {
    const { fixture, buttons, host } = setup();
    buttons()[1].click();
    fixture.detectChanges();
    expect(host.seen).toHaveBeenCalledExactlyOnceWith('ready');
    expect(buttons().map((b) => b.getAttribute('aria-pressed'))).toEqual([
      'false',
      'true',
      'false',
    ]);
    buttons()[1].click();
    expect(host.seen).toHaveBeenCalledTimes(1);
  });

  it('dims one that would show nothing, yet lets it be pressed and then lights it', () => {
    const { fixture, buttons, host } = setup();
    const dim = () => buttons().map((b) => b.classList.contains('zero'));
    expect(dim()).toEqual([false, false, true]);
    expect(buttons()[2].disabled).toBe(false);
    buttons()[2].click();
    fixture.detectChanges();
    expect(host.seen).toHaveBeenLastCalledWith('store');
    expect(dim()).toEqual([false, false, false]);
  });

  it('leaves the number out while it is not known', () => {
    const { fixture, buttons, host } = setup();
    host.options.update((list) => list.map(({ value, label }) => ({ value, label })));
    fixture.detectChanges();
    expect(buttons().map(text)).toEqual(['全部', '有貨可出', '待填超商資料']);
    expect(buttons().every((b) => b.querySelector('b') === null)).toBe(true);
  });

  it('tells of every press, the chosen one included', () => {
    const { fixture, buttons, host } = setup();
    buttons()[0].click();
    buttons()[1].click();
    fixture.detectChanges();
    expect(host.pressed.mock.calls).toEqual([['all'], ['ready']]);
  });

  it('brings the chosen one into view on entry and when it changes', async () => {
    const fixture = TestBed.createComponent(Host);
    fixture.componentInstance.value.set('store');
    const rect = (left: number, right: number) => ({ left, right }) as DOMRect;
    // A row 200 wide whose third button sits at 260–340: 140 further than the row shows.
    const spy = vi
      .spyOn(HTMLElement.prototype, 'getBoundingClientRect')
      .mockImplementation(function (this: HTMLElement) {
        if (this.tagName === 'UI-FILTERS') return rect(0, 200);
        if (this.getAttribute('aria-pressed') === 'true') {
          return this.textContent?.includes('待填超商資料') ? rect(260, 340) : rect(-90, -30);
        }
        return rect(0, 0);
      });
    fixture.detectChanges();
    await fixture.whenStable();
    const row = (fixture.nativeElement as HTMLElement).querySelector('ui-filters') as HTMLElement;
    expect(row.scrollLeft).toBe(140);

    // Another one, off the left edge: the row moves back by how far it is out.
    fixture.componentInstance.value.set('ready');
    fixture.detectChanges();
    await fixture.whenStable();
    expect(row.scrollLeft).toBe(50);
    spy.mockRestore();
  });
});
