import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { UiDue, type UiDueFigure } from './due';

@Component({
  imports: [UiDue],
  template: `
    <ui-due [figures]="figures()" [note]="note()" [quiet]="quiet()">
      <div uiDueActions><button type="button">確認</button></div>
    </ui-due>
  `,
})
class Host {
  readonly figures = signal<UiDueFigure[]>([
    { label: '待確認・轉帳', value: 'NT$924' },
    { label: '後五碼', value: '40217', spaced: true },
  ]);
  readonly note = signal('2026/12/19 10:30 回報');
  readonly quiet = signal(false);
}

const text = (n: Element | null | undefined) => n?.textContent?.replace(/\s+/g, ' ').trim() ?? '';

describe('UiDue', () => {
  function setup() {
    const fixture = TestBed.createComponent(Host);
    fixture.detectChanges();
    const due = (fixture.nativeElement as HTMLElement).querySelector('ui-due') as HTMLElement;
    return { fixture, due };
  }

  it('names each number, and keeps the numbers larger than anything else in it', () => {
    const { due } = setup();
    const pairs = Array.from(due.querySelectorAll('dl > div')).map((d) => [
      text(d.querySelector('dt')),
      text(d.querySelector('dd')),
    ]);
    expect(pairs).toEqual([
      ['待確認・轉帳', 'NT$924'],
      ['後五碼', '40217'],
    ]);
    const size = (sel: string) =>
      parseFloat(getComputedStyle(due.querySelector(sel) as Element).fontSize);
    expect(size('dd')).toBeGreaterThan(size('dt'));
    expect(size('dd')).toBeGreaterThan(size('p'));
    expect(size('dt')).toBeGreaterThanOrEqual(13);
    expect(size('p')).toBeGreaterThanOrEqual(13);
  });

  it('keeps two numbers apart with a line between them', () => {
    const { due } = setup();
    const [first, second] = Array.from(due.querySelectorAll<HTMLElement>('dl > div')).map((d) =>
      getComputedStyle(d),
    );
    expect(first.borderLeftStyle).not.toBe('solid');
    expect(second.borderLeftStyle).toBe('solid');
    expect(parseFloat(second.marginLeft) + parseFloat(second.paddingLeft)).toBe(36);
    expect(getComputedStyle(due.querySelectorAll('dd')[1]).letterSpacing).not.toBe('normal');
  });

  it('shows the note and what to do, and leaves the note out when there is none', () => {
    const { fixture, due } = setup();
    expect(text(due.querySelector('p'))).toBe('2026/12/19 10:30 回報');
    expect(text(due.querySelector('button'))).toBe('確認');
    fixture.componentInstance.note.set('');
    fixture.detectChanges();
    expect(due.querySelector('p')).toBeNull();
  });

  it('is amber until it is dealt with', () => {
    const { fixture, due } = setup();
    expect(due.classList).not.toContain('quiet');
    fixture.componentInstance.quiet.set(true);
    fixture.detectChanges();
    expect(due.classList).toContain('quiet');
  });

  it('keeps what to do under the numbers in a narrow column with stacked', () => {
    @Component({
      imports: [UiDue],
      template: `<ui-due stacked [figures]="[{ label: '應補', value: 'NT$85' }]">
        <div uiDueActions><button type="button">確認</button></div>
      </ui-due>`,
    })
    class Narrow {}
    const fixture = TestBed.createComponent(Narrow);
    fixture.detectChanges();
    const due = (fixture.nativeElement as HTMLElement).querySelector('ui-due') as HTMLElement;
    expect(due.classList).toContain('stacked');
    // The test window is 1024px wide: without stacked there would be two columns.
    expect(getComputedStyle(due).gridTemplateColumns).toBe('minmax(0px, 1fr)');
  });
});
