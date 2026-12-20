import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { provideRouter } from '@angular/router';
import { UiPage, UiPageHeader } from './page';

@Component({
  imports: [UiPage, UiPageHeader],
  template: `
    <ui-page>
      <ui-page-header backLabel="首頁" backLink="/" [heading]="name()" [big]="big()" [sub]="sub()">
        @if (state()) {
          <span id="state">開放中</span>
        }
        <a uiPageActions href="/x">管理</a>
      </ui-page-header>
    </ui-page>
  `,
})
class Host {
  readonly name = signal<string | undefined>('日本零食團購');
  readonly big = signal(false);
  readonly sub = signal(false);
  readonly state = signal(true);
}

describe('UiPageHeader', () => {
  function setup() {
    TestBed.configureTestingModule({ providers: [provideRouter([])] });
    const fixture = TestBed.createComponent(Host);
    fixture.detectChanges();
    return { fixture, el: fixture.nativeElement as HTMLElement };
  }

  it('shows a link back, the one heading, the state line and the actions', () => {
    const { el } = setup();
    const back = el.querySelector('a.back') as HTMLAnchorElement;
    expect(back.textContent?.trim()).toBe('首頁');
    expect(back.getAttribute('href')).toBe('/');
    const headings = el.querySelectorAll('h1');
    expect(headings.length).toBe(1);
    expect(headings[0].textContent).toBe('日本零食團購');
    expect(headings[0].hasAttribute('data-page-heading')).toBe(true);
    expect(el.querySelector('.state #state')?.textContent).toBe('開放中');
    expect(el.querySelector('.acts a')?.textContent).toBe('管理');
  });

  it('has the larger heading for a page that is one sheet', () => {
    const { fixture, el } = setup();
    expect(el.querySelector('h1')?.classList.contains('big')).toBe(false);
    fixture.componentInstance.big.set(true);
    fixture.detectChanges();
    expect(el.querySelector('h1')?.classList.contains('big')).toBe(true);
  });

  it('heads a page inside a frame with an h2, which is still where focus lands', () => {
    const { fixture, el } = setup();
    fixture.componentInstance.sub.set(true);
    fixture.detectChanges();
    expect(el.querySelector('h1')).toBeNull();
    const heading = el.querySelector('h2');
    expect(heading?.textContent).toBe('日本零食團購');
    expect(heading?.hasAttribute('data-page-heading')).toBe(true);
    expect(el.querySelector('.acts a')?.textContent).toBe('管理');
    expect(el.querySelector('a.back')?.textContent?.trim()).toBe('首頁');
  });

  it('draws no heading until there is a name, and leaves the state line empty when nothing is projected', () => {
    const { fixture, el } = setup();
    fixture.componentInstance.name.set(undefined);
    fixture.componentInstance.state.set(false);
    fixture.detectChanges();
    expect(el.querySelector('h1')).toBeNull();
    expect(el.querySelector('a.back')).not.toBeNull();
    expect(el.querySelector('.state')?.childElementCount).toBe(0);
  });

  it('leaves no room on top for a page under a frame', () => {
    @Component({ imports: [UiPage], template: `<ui-page [sub]="sub()">內容</ui-page>` })
    class Under {
      readonly sub = signal(true);
    }
    const fixture = TestBed.createComponent(Under);
    fixture.detectChanges();
    const page = (fixture.nativeElement as HTMLElement).querySelector('ui-page') as HTMLElement;
    expect(getComputedStyle(page).paddingTop).toBe('0px');
    fixture.componentInstance.sub.set(false);
    fixture.detectChanges();
    // 14px on a phone, 24px from 768px: either way there is room again.
    expect(getComputedStyle(page).paddingTop).not.toBe('0px');
  });
});
