import { ChangeDetectionStrategy, Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { describe, expect, it } from 'vitest';

import { UiFold } from './fold';

@Component({
  imports: [UiFold],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ui-fold heading="登入方式" [summary]="summary()" [(open)]="open">
      <button type="button">綁定</button>
    </ui-fold>
  `,
})
class Host {
  readonly summary = signal('已綁定 1 種');
  readonly open = signal(false);
}

function setup() {
  const fixture = TestBed.createComponent(Host);
  fixture.detectChanges();
  const el = fixture.nativeElement as HTMLElement;
  const details = el.querySelector('details') as HTMLDetailsElement;
  return { fixture, el, details };
}

describe('UiFold', () => {
  it('starts closed, with the name and how things stand in the row', () => {
    const { el, details } = setup();
    expect(details.open).toBe(false);
    expect(el.querySelector('summary .name')?.textContent).toBe('登入方式');
    expect(el.querySelector('summary .now')?.textContent).toBe('已綁定 1 種');
    // The content is in the page either way; the browser hides it while closed.
    expect(details.querySelector('.body button')?.textContent).toBe('綁定');
  });

  it('leaves the second line out when there is nothing to say', () => {
    const { fixture, el } = setup();
    fixture.componentInstance.summary.set('');
    fixture.detectChanges();
    expect(el.querySelector('summary .now')).toBeNull();
  });

  it('opens from the page, and tells the page when the reader opens or closes it', () => {
    const { fixture, details } = setup();
    fixture.componentInstance.open.set(true);
    fixture.detectChanges();
    expect(details.open).toBe(true);
    details.open = false;
    details.dispatchEvent(new Event('toggle'));
    fixture.detectChanges();
    expect(fixture.componentInstance.open()).toBe(false);
  });
});
