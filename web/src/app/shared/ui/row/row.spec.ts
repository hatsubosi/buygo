import { Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { NavigationEnd, NavigationStart, Router, type Event } from '@angular/router';
import { Subject } from 'rxjs';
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
    // The arrow itself is the one drawing every list shares (styles/lit.css).
    expect(plain.classList.contains('ui-go')).toBe(true);
    expect(el.querySelector('#open')?.classList.contains('ui-go')).toBe(false);
    expect(plain.querySelector('.end')?.childElementCount).toBe(0);
  });

  describe('pressed', () => {
    let events: Subject<Event>;

    function press() {
      events = new Subject<Event>();
      TestBed.configureTestingModule({ providers: [{ provide: Router, useValue: { events } }] });
      const fixture = TestBed.createComponent(Host);
      fixture.detectChanges();
      const row = (fixture.nativeElement as HTMLElement).querySelector('#open') as HTMLElement;
      // jsdom cannot follow a link; the press is what is under test.
      row.addEventListener('click', (event) => event.preventDefault());
      row.click();
      fixture.detectChanges();
      return { fixture, row };
    }

    beforeEach(() => vi.useFakeTimers());
    afterEach(() => vi.useRealTimers());

    it('tints the pressed row at once and keeps it tinted until the page is in', () => {
      const { fixture, row } = press();
      expect(row.classList).toContain('pressed');
      events.next(new NavigationStart(1, '/g/1'));
      vi.advanceTimersByTime(5000);
      fixture.detectChanges();
      expect(row.classList).toContain('pressed');
      events.next(new NavigationEnd(1, '/g/1', '/g/1'));
      fixture.detectChanges();
      expect(row.classList).not.toContain('pressed');
    });

    it('drops the tint when the press started no navigation (opened in a new tab)', () => {
      const { fixture, row } = press();
      vi.advanceTimersByTime(0);
      fixture.detectChanges();
      expect(row.classList).not.toContain('pressed');
    });
  });
});
