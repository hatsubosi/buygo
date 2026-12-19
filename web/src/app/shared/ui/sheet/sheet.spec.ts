import { ChangeDetectionStrategy, Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';

import { UiSheet } from './sheet';

@Component({
  imports: [UiSheet],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ui-sheet [heading]="heading()" [padded]="padded()">
      <a uiSheetAction href="#">修改</a>
      <p>自取</p>
    </ui-sheet>
  `,
})
class Host {
  readonly heading = signal('取貨與聯絡');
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
