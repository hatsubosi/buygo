import { Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { UiRow } from './row';

@Component({
  imports: [UiRow],
  template: `
    <ul class="ui-rows">
      <li>
        <a uiRow href="/g/1" id="open">
          <span uiRowCover id="cover">冬</span>
          <strong>冬季東京藥妝</strong>
          <span>organizer1 主辦，2 項商品</span>
          <span uiRowEnd>已截止</span>
        </a>
      </li>
      <li><a uiRow arrow href="/orders" id="plain">我的訂單</a></li>
    </ul>
  `,
})
class Host {}

describe('UiRow', () => {
  function setup() {
    const fixture = TestBed.createComponent(Host);
    fixture.detectChanges();
    return fixture.nativeElement as HTMLElement;
  }

  it('lays out the cover, the lines and the status, in that order', () => {
    const row = setup().querySelector('#open') as HTMLElement;
    expect([...row.children].map((c) => c.id || c.className)).toEqual(['cover', 'body', 'end']);
    expect(row.querySelector('.body')?.textContent).toBe('冬季東京藥妝organizer1 主辦，2 項商品');
    expect(row.querySelector('.end')?.textContent).toBe('已截止');
  });

  it('has an arrow only where asked, and an empty status cell otherwise', () => {
    const el = setup();
    expect(el.querySelector('#open')?.classList.contains('arrow')).toBe(false);
    const plain = el.querySelector('#plain') as HTMLElement;
    expect(plain.classList.contains('arrow')).toBe(true);
    expect(plain.querySelector('.end')?.childElementCount).toBe(0);
  });
});
