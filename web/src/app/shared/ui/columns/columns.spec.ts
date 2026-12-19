import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { UiColumns } from './columns';

@Component({
  imports: [UiColumns],
  template: `
    <ui-columns sticky>
      @if (news()) {
        <aside uiSideFirst id="news">公告</aside>
      }
      <p id="content">商品</p>
      @if (summary()) {
        <aside uiSide id="summary">你選了 4 件</aside>
      }
    </ui-columns>
  `,
})
class Host {
  readonly news = signal(false);
  readonly summary = signal(true);
}

describe('UiColumns', () => {
  function setup() {
    const fixture = TestBed.createComponent(Host);
    fixture.detectChanges();
    const el = (fixture.nativeElement as HTMLElement).querySelector('ui-columns') as HTMLElement;
    const order = () =>
      [...el.querySelectorAll('#news, #content, #summary')].map(
        (e) => `${e.parentElement?.className}>${e.id}`,
      );
    return { fixture, el, order };
  }

  it('puts [uiSide] in the side column, after the content', () => {
    const { el, order } = setup();
    expect(order()).toEqual(['main>content', 'side>summary']);
    expect(el.classList.contains('sticky')).toBe(true);
  });

  it('puts [uiSideFirst] in the side column, before the content', () => {
    const { fixture, order } = setup();
    fixture.componentInstance.news.set(true);
    fixture.componentInstance.summary.set(false);
    fixture.detectChanges();
    expect(order()).toEqual(['side>news', 'main>content']);
  });

  it('leaves both side columns empty when nothing goes there', () => {
    const { fixture, el } = setup();
    fixture.componentInstance.summary.set(false);
    fixture.detectChanges();
    expect([...el.querySelectorAll('.side')].map((s) => s.childElementCount)).toEqual([0, 0]);
  });
});
