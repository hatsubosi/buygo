import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { UiAdd, UiAdds } from './add';

@Component({
  imports: [UiAdd, UiAdds],
  template: `
    <div uiAdds>
      @if (!shown()) {
        <button uiAdd (click)="shown.set(true)">來源連結 <small>選填</small></button>
      }
    </div>
  `,
})
class Host {
  readonly shown = signal(false);
}

describe('UiAdd', () => {
  it('is a button that never submits a form, named 加上 and the field', () => {
    const fixture = TestBed.createComponent(Host);
    fixture.detectChanges();
    const el = fixture.nativeElement as HTMLElement;
    const button = el.querySelector('button') as HTMLButtonElement;
    expect(button.type).toBe('button');
    expect(button.textContent?.replace(/\s+/g, ' ').trim()).toBe('+加上來源連結 選填');
    // The plus is drawn, not read.
    expect(button.querySelector('[aria-hidden="true"]')?.textContent).toBe('+');
    expect(getComputedStyle(button).borderTopStyle).toBe('dashed');
    expect(parseFloat(getComputedStyle(button).minHeight)).toBeGreaterThanOrEqual(44);
  });

  it('leaves no gap behind once every field is shown', () => {
    const fixture = TestBed.createComponent(Host);
    fixture.detectChanges();
    const el = fixture.nativeElement as HTMLElement;
    const row = el.querySelector('[uiAdds]') as HTMLElement;
    expect(getComputedStyle(row).display).toBe('flex');
    (el.querySelector('button') as HTMLButtonElement).click();
    fixture.detectChanges();
    expect(row.querySelector('button')).toBeNull();
    expect(row.childElementCount).toBe(0);
  });
});
