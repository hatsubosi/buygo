import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { UiStepper } from './stepper';

@Component({
  imports: [UiStepper],
  template: `<ui-stepper [(value)]="qty" [min]="0" [max]="max()" maxReason="每人限購 2" />`,
})
class Host {
  readonly qty = signal(1);
  readonly max = signal<number | null>(2);
}

describe('UiStepper', () => {
  function setup(initial: number) {
    const fixture = TestBed.createComponent(Host);
    fixture.componentInstance.qty.set(initial);
    fixture.detectChanges();
    const el = fixture.nativeElement as HTMLElement;
    return {
      fixture,
      host: fixture.componentInstance,
      el,
      minus: el.querySelector<HTMLButtonElement>('button[aria-label="減少"]')!,
      plus: el.querySelector<HTMLButtonElement>('button[aria-label="增加"]')!,
      input: el.querySelector<HTMLInputElement>('input')!,
    };
  }

  it('enables both buttons between the limits', () => {
    const { minus, plus, el } = setup(1);
    expect(minus.disabled).toBe(false);
    expect(plus.disabled).toBe(false);
    expect(el.textContent).not.toContain('每人限購 2');
  });

  it('disables minus at the lower limit', () => {
    const { minus, plus } = setup(0);
    expect(minus.disabled).toBe(true);
    expect(plus.disabled).toBe(false);
  });

  it('disables plus at the upper limit and says why underneath', () => {
    const { minus, plus, el, input } = setup(2);
    expect(plus.disabled).toBe(true);
    expect(minus.disabled).toBe(false);
    const reason = el.querySelector('.reason');
    expect(reason?.textContent).toContain('每人限購 2');
    expect(input.getAttribute('aria-describedby')).toBe(reason?.id);
    expect(plus.getAttribute('aria-describedby')).toBe(reason?.id);
  });

  it('steps the value and reaches the limit', () => {
    const { fixture, host, plus, minus } = setup(1);
    plus.click();
    fixture.detectChanges();
    expect(host.qty()).toBe(2);
    expect(plus.disabled).toBe(true);

    minus.click();
    minus.click();
    fixture.detectChanges();
    expect(host.qty()).toBe(0);
    expect(minus.disabled).toBe(true);
  });

  it('accepts a typed number and clamps it to the limits', () => {
    const { fixture, host, input } = setup(1);
    input.value = '9';
    input.dispatchEvent(new Event('change'));
    fixture.detectChanges();
    expect(host.qty()).toBe(2);
    expect(input.value).toBe('2');

    input.value = 'abc';
    input.dispatchEvent(new Event('change'));
    fixture.detectChanges();
    expect(host.qty()).toBe(2);
    expect(input.value).toBe('2');
  });

  it('reads thousands separators and full-width digits when typed', () => {
    const { fixture, host, input } = setup(1);
    host.max.set(null);
    fixture.detectChanges();
    input.value = '1,000';
    input.dispatchEvent(new Event('change'));
    fixture.detectChanges();
    expect(host.qty()).toBe(1000);
    expect(input.value).toBe('1000');

    input.value = '２０';
    input.dispatchEvent(new Event('change'));
    fixture.detectChanges();
    expect(host.qty()).toBe(20);
  });

  it('puts the old value back for a typed fraction, exponent or sign', () => {
    const { fixture, host, input } = setup(1);
    host.max.set(null);
    fixture.detectChanges();
    for (const typed of ['1.5', '1e3', '-3', '12abc', '', '1,,000']) {
      input.value = typed;
      input.dispatchEvent(new Event('change'));
      fixture.detectChanges();
      expect(host.qty()).toBe(1);
      expect(input.value).toBe('1');
    }
  });

  it('clamps a typed number with separators to the maximum', () => {
    const { fixture, host, input } = setup(1);
    input.value = '1,000';
    input.dispatchEvent(new Event('change'));
    fixture.detectChanges();
    expect(host.qty()).toBe(2);
  });

  it('has no upper limit when max is null', () => {
    const { fixture, host, plus } = setup(2);
    host.max.set(null);
    fixture.detectChanges();
    expect(plus.disabled).toBe(false);
  });

  it('names its buttons after the item when given one', () => {
    @Component({
      imports: [UiStepper],
      template: `<ui-stepper [value]="1" itemName="黑 S" label="黑 S 數量" />`,
    })
    class NamedHostComponent {}
    const fixture = TestBed.createComponent(NamedHostComponent);
    fixture.detectChanges();
    const el = fixture.nativeElement as HTMLElement;
    expect(el.querySelector('button[aria-label="減少 黑 S"]')).not.toBeNull();
    expect(el.querySelector('button[aria-label="增加 黑 S"]')).not.toBeNull();
  });

  it('takes the width it is given only when asked to fill', () => {
    @Component({
      imports: [UiStepper],
      template: `<ui-stepper id="own" /><ui-stepper id="wide" fill />`,
    })
    class FillHostComponent {}
    const fixture = TestBed.createComponent(FillHostComponent);
    fixture.detectChanges();
    const el = fixture.nativeElement as HTMLElement;
    expect(el.querySelector('#own')?.classList.contains('fill')).toBe(false);
    expect(el.querySelector('#wide')?.classList.contains('fill')).toBe(true);
  });
});
