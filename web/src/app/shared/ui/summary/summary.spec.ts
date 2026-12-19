import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { UiSummary, UiSummaryLine } from './summary';

@Component({
  imports: [UiSummary, UiSummaryLine],
  template: `
    <ui-summary [heading]="heading()">
      <a uiSummaryAction href="#">改商品</a>
      <ui-summary-line label="東京香蕉蛋糕 ×1" value="264" />
      <ui-summary-line warn label="國內運費" value="60">宅配</ui-summary-line>
      <ui-summary-line sum label="商品小計（估計）" value="NT$1,139" />
      @if (action()) {
        <button uiSummaryFoot type="button">下一步：取貨與聯絡</button>
      }
    </ui-summary>
  `,
})
class Host {
  readonly heading = signal('已選 4 件');
  readonly action = signal(true);
}

describe('UiSummary', () => {
  function setup() {
    const fixture = TestBed.createComponent(Host);
    fixture.detectChanges();
    const el = (fixture.nativeElement as HTMLElement).querySelector('ui-summary') as HTMLElement;
    return { fixture, el };
  }

  it('names the sheet, lists each line as label and value, and marks the total', () => {
    const { el } = setup();
    expect(el.querySelector('h2')?.textContent).toBe('已選 4 件');
    const lines = [...el.querySelectorAll('ui-summary-line')];
    expect(lines.map((l) => l.querySelector('.value')?.textContent)).toEqual([
      '264',
      '60',
      'NT$1,139',
    ]);
    expect(lines[0].querySelector('.label')?.textContent).toBe('東京香蕉蛋糕 ×1');
    expect(lines[1].querySelector('.note')?.textContent).toBe('宅配');
    expect(lines.map((l) => l.className)).toEqual(['', 'is-warn', 'is-sum']);
  });

  it('puts the one thing to change beside the name', () => {
    const { el } = setup();
    expect(el.querySelector('header a')?.textContent).toBe('改商品');
  });

  it('puts what there is to press in the foot, and has no heading without a name', () => {
    const { fixture, el } = setup();
    expect(el.querySelector('.foot button')?.textContent).toBe('下一步：取貨與聯絡');
    fixture.componentInstance.heading.set('');
    fixture.componentInstance.action.set(false);
    fixture.detectChanges();
    expect(el.querySelector('h2')).toBeNull();
    expect(el.querySelector('.foot')?.childElementCount).toBe(0);
  });
});
