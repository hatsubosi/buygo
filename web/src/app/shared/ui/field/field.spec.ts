import { Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { UiField, UiInput } from './field';

@Component({
  imports: [UiField, UiInput],
  template: `
    <ui-field [label]="label()" [hint]="hint()" [error]="error()" [optional]="optional()">
      <input uiInput />
    </ui-field>
  `,
})
class Host {
  readonly label = signal('手機');
  readonly hint = signal('09 開頭的 10 碼');
  readonly error = signal('');
  readonly optional = signal(false);
}

describe('UiField', () => {
  function setup() {
    const fixture = TestBed.createComponent(Host);
    fixture.detectChanges();
    const el = fixture.nativeElement as HTMLElement;
    return { fixture, host: fixture.componentInstance, el, input: el.querySelector('input')! };
  }

  it('wraps the control in its label and links the hint', () => {
    const { el, input } = setup();
    expect(input.closest('label')?.textContent).toContain('手機');
    const hint = el.querySelector('.ui-field__hint')!;
    expect(hint.textContent).toContain('09 開頭的 10 碼');
    expect(input.getAttribute('aria-describedby')).toBe(hint.id);
    expect(input.hasAttribute('aria-invalid')).toBe(false);
  });

  it('replaces the hint with the error and marks the control invalid', () => {
    const { fixture, host, el, input } = setup();
    host.error.set('手機號碼格式不對');
    fixture.detectChanges();
    expect(el.querySelector('.ui-field__hint')).toBeNull();
    const error = el.querySelector('.ui-field__error')!;
    expect(error.textContent).toContain('手機號碼格式不對');
    expect(input.getAttribute('aria-invalid')).toBe('true');
    expect(input.getAttribute('aria-describedby')).toBe(error.id);
  });

  it('draws a read-only control as it draws a disabled one', () => {
    setup();
    const css = [...document.querySelectorAll('style')].map((s) => s.textContent).join('\n');
    const rule = (selector: string) =>
      css.match(new RegExp(`${selector}\\s*\\{([^}]*)\\}`))?.[1].replace(/\s+/g, '');
    const disabled = rule('\\.ui-input:disabled');
    expect(disabled).toContain('var(--surface-sunken)');
    expect(rule('\\.ui-input\\[readonly\\]')).toBe(disabled);
  });

  it('lets a row keep the label on one line with --ui-field-name-wrap', () => {
    const { el } = setup();
    const name = el.querySelector<HTMLElement>('.ui-field__name')!;
    expect(getComputedStyle(name).whiteSpace).toBe('normal');
    el.querySelector('ui-field')!.parentElement!.style.setProperty(
      '--ui-field-name-wrap',
      'nowrap',
    );
    expect(getComputedStyle(name).whiteSpace).toBe('nowrap');
  });

  it('adds （選填） to optional labels and nothing to required ones', () => {
    const { fixture, host, el } = setup();
    expect(el.querySelector('.ui-field__name')?.textContent).not.toContain('選填');
    expect(el.textContent).not.toContain('*');
    host.optional.set(true);
    fixture.detectChanges();
    expect(el.querySelector('.ui-field__name')?.textContent).toBe('手機（選填）');
    host.label.set('匯率（只算獲利用）');
    fixture.detectChanges();
    expect(el.querySelector('.ui-field__name')?.textContent).toBe('匯率（只算獲利用，選填）');
  });
});
