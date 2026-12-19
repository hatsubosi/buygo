import { Component } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { UiFact, UiFacts } from './facts';

@Component({
  imports: [UiFacts, UiFact],
  template: `
    <ui-facts [columns]="4" open>
      <ui-fact label="截止">1/18（一）13:00</ui-fact>
      <ui-fact label="主辦">organizer1</ui-fact>
    </ui-facts>
  `,
})
class Host {}

describe('UiFacts', () => {
  it('shows each fact as its name over its value', () => {
    const fixture = TestBed.createComponent(Host);
    fixture.detectChanges();
    const el = (fixture.nativeElement as HTMLElement).querySelector('ui-facts') as HTMLElement;
    expect(el.classList.contains('cols-4')).toBe(true);
    expect(el.classList.contains('open')).toBe(true);
    const cells = [...el.querySelectorAll('ui-fact')];
    expect(cells.map((c) => c.querySelector('.k')?.textContent)).toEqual(['截止', '主辦']);
    expect(cells.map((c) => c.querySelector('.v')?.textContent)).toEqual([
      '1/18（一）13:00',
      'organizer1',
    ]);
  });
});
