import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { UiSegmented, type UiSegment } from './segmented';

@Component({
  imports: [UiSegmented],
  template: `
    <ui-segmented
      label="分攤方式"
      [options]="options"
      [(value)]="value"
      [disabled]="disabled()"
      [wrap]="wrap()"
    />
  `,
})
class Host {
  readonly options: UiSegment<string>[] = [
    { value: 'none', label: '不分攤' },
    { value: 'amount', label: '按商品金額比例' },
    { value: 'head', label: '按人頭平分' },
    { value: 'quantity', label: '按件數' },
  ];
  readonly value = signal('none');
  readonly disabled = signal(false);
  readonly wrap = signal(false);
}

const text = (n: Element | null | undefined) => n?.textContent?.replace(/\s+/g, ' ').trim() ?? '';

describe('UiSegmented', () => {
  function setup() {
    const fixture = TestBed.createComponent(Host);
    fixture.detectChanges();
    const host = (fixture.nativeElement as HTMLElement).querySelector(
      'ui-segmented',
    ) as HTMLElement;
    const buttons = () => Array.from(host.querySelectorAll('button'));
    const pressed = () =>
      buttons()
        .filter((b) => b.getAttribute('aria-pressed') === 'true')
        .map(text);
    return { fixture, host, buttons, pressed };
  }

  it('is a named group of buttons, one of them pressed', () => {
    const { host, buttons, pressed } = setup();
    expect(host.getAttribute('role')).toBe('group');
    expect(host.getAttribute('aria-label')).toBe('分攤方式');
    expect(buttons().map(text)).toEqual(['不分攤', '按商品金額比例', '按人頭平分', '按件數']);
    expect(buttons().every((b) => b.type === 'button')).toBe(true);
    expect(pressed()).toEqual(['不分攤']);
  });

  it('sets the value to the segment pressed', () => {
    const { fixture, buttons, pressed } = setup();
    buttons()[2].click();
    fixture.detectChanges();
    expect(fixture.componentInstance.value()).toBe('head');
    expect(pressed()).toEqual(['按人頭平分']);
  });

  it('cannot be changed while disabled, and still shows what is chosen', () => {
    const { fixture, buttons, pressed } = setup();
    fixture.componentInstance.disabled.set(true);
    fixture.detectChanges();
    expect(buttons().every((b) => b.disabled)).toBe(true);
    buttons()[1].click();
    fixture.detectChanges();
    expect(fixture.componentInstance.value()).toBe('none');
    expect(pressed()).toEqual(['不分攤']);
  });

  it('takes the whole width with wrap, where long names get two rows of two', () => {
    const { fixture, host } = setup();
    expect(host.classList.contains('wrap')).toBe(false);
    expect(getComputedStyle(host).display).toBe('inline-flex');
    fixture.componentInstance.wrap.set(true);
    fixture.detectChanges();
    expect(host.classList.contains('wrap')).toBe(true);
    // The test window is 1024px wide, below the 1100px where one row has the room.
    expect(window.innerWidth).toBeLessThan(1100);
    expect(getComputedStyle(host).display).toBe('grid');
  });
});
