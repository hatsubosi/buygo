import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { UiSaveBar } from './save-bar';

@Component({
  imports: [UiSaveBar],
  template: `
    <ui-save-bar label="儲存訂單" [message]="message()">
      @if (note()) {
        <span uiSaveNote>{{ note() }}</span>
      }
      <button type="button">還原</button>
      <button type="button">儲存</button>
    </ui-save-bar>
  `,
})
class Host {
  readonly message = signal('');
  readonly note = signal('');
}

const text = (n: Element | null | undefined) => n?.textContent?.replace(/\s+/g, ' ').trim() ?? '';

describe('UiSaveBar', () => {
  function setup() {
    const fixture = TestBed.createComponent(Host);
    fixture.detectChanges();
    const el = fixture.nativeElement as HTMLElement;
    const group = el.querySelector('[role="group"]') as HTMLElement;
    return { fixture, el, group };
  }

  it('is a named group holding the buttons', () => {
    const { group } = setup();
    expect(group.getAttribute('aria-label')).toBe('儲存訂單');
    expect(Array.from(group.querySelectorAll('button')).map(text)).toEqual(['還原', '儲存']);
    expect(group.querySelector('strong')).toBeNull();
  });

  it('says the message in bold with the notes under it, where a screen reader hears them', () => {
    const { fixture, group } = setup();
    fixture.componentInstance.message.set('有還沒儲存的變更');
    fixture.componentInstance.note.set('已超過每人限購：蒸氣眼罩');
    fixture.detectChanges();
    const live = group.querySelector('[aria-live="polite"]');
    expect(text(live?.querySelector('strong'))).toBe('有還沒儲存的變更');
    expect(text(live?.querySelector('[uiSaveNote]'))).toBe('已超過每人限購：蒸氣眼罩');
    // The buttons are not part of what is announced.
    expect(live?.querySelector('button')).toBeNull();
  });

  it('sticks to the bottom of its column on a wide screen instead of the viewport', () => {
    const { el, group } = setup();
    // The test window is 1024px wide.
    expect(getComputedStyle(group).position).toBe('static');
    expect(getComputedStyle(el.querySelector('ui-save-bar') as HTMLElement).position).toBe(
      'sticky',
    );
  });
});
