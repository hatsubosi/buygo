import { ChangeDetectionStrategy, Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';

import { UiPair, UiSheet } from './sheet';

@Component({
  imports: [UiPair, UiSheet],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ui-sheet [heading]="heading()" [note]="note()" [padded]="padded()">
      <a uiSheetAction href="#">修改</a>
      <p>自取</p>
      <dl>
        <div uiPair label="取貨方式"><strong>自取</strong><small>面交（限雙北）</small></div>
        <div uiPair label="聯絡方式">LINE</div>
      </dl>
    </ui-sheet>
  `,
})
class Host {
  readonly heading = signal('取貨與聯絡');
  readonly note = signal('');
  readonly padded = signal(false);
}

function setup() {
  const fixture = TestBed.createComponent(Host);
  fixture.detectChanges();
  return { fixture, el: fixture.nativeElement as HTMLElement };
}

describe('UiSheet', () => {
  it('names the sheet with a second-level heading and puts the action beside it', () => {
    const { el } = setup();
    const header = el.querySelector('ui-sheet header');
    expect(header?.querySelector('h2')?.textContent).toBe('取貨與聯絡');
    expect(header?.querySelector('a')?.textContent).toBe('修改');
    expect(el.querySelector('ui-sheet .body p')?.textContent).toBe('自取');
  });

  it('adds a few quiet words after the name, outside the heading', () => {
    const { fixture, el } = setup();
    expect(el.querySelector('ui-sheet header .note')).toBeNull();
    fixture.componentInstance.note.set('3 件');
    fixture.detectChanges();
    expect(el.querySelector('ui-sheet header h2')?.textContent).toBe('取貨與聯絡');
    expect(el.querySelector('ui-sheet header .note')?.textContent).toBe('3 件');
  });

  it('has no header without a name', () => {
    const { fixture, el } = setup();
    fixture.componentInstance.heading.set('');
    fixture.detectChanges();
    expect(el.querySelector('ui-sheet header')).toBeNull();
    expect(el.querySelector('ui-sheet .body p')).not.toBeNull();
  });

  it('pads the content only when asked', () => {
    const { fixture, el } = setup();
    const sheet = el.querySelector('ui-sheet');
    expect(sheet?.classList.contains('padded')).toBe(false);
    fixture.componentInstance.padded.set(true);
    fixture.detectChanges();
    expect(sheet?.classList.contains('padded')).toBe(true);
  });
});

describe('UiPair', () => {
  it('is a term and its value in a description list', () => {
    const { el } = setup();
    const pairs = [...el.querySelectorAll('dl > div')];
    expect(pairs.map((p) => p.querySelector('dt')?.textContent)).toEqual(['取貨方式', '聯絡方式']);
    expect(pairs[0].querySelector('dd strong')?.textContent).toBe('自取');
    expect(pairs[0].querySelector('dd small')?.textContent).toBe('面交（限雙北）');
    expect(pairs[1].querySelector('dd')?.textContent).toBe('LINE');
    // Nothing but the pairs sits between the list and its terms.
    expect([...(el.querySelector('dl')?.children ?? [])].map((c) => c.tagName)).toEqual([
      'DIV',
      'DIV',
    ]);
  });
});
