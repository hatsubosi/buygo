import { ChangeDetectionStrategy, Component, signal } from '@angular/core';
import { TestBed } from '@angular/core/testing';
import { FormControl, FormGroup } from '@angular/forms';
import { describe, expect, it } from 'vitest';

import { UiContactFields, type UiContactField } from './contact-fields';

@Component({
  imports: [UiContactFields],
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <ui-contact-fields
      [group]="form"
      [platforms]="platforms"
      [errorOf]="errorOf"
      [hint]="hint()"
      [withNote]="withNote()"
      (left)="left.push($event)"
    />
  `,
})
class Host {
  readonly form = new FormGroup({
    platform: new FormControl(0, { nonNullable: true }),
    handle: new FormControl('', { nonNullable: true }),
    note: new FormControl('', { nonNullable: true }),
  });
  readonly platforms = [
    { value: 1, label: 'LINE' },
    { value: 2, label: 'Discord' },
  ];
  readonly errors = signal<Partial<Record<UiContactField, string>>>({});
  readonly errorOf = (field: UiContactField) => this.errors()[field] ?? '';
  readonly hint = signal('這些資料只有你、主辦人與管理員看得到。');
  readonly withNote = signal(true);
  readonly left: UiContactField[] = [];
}

function setup() {
  const fixture = TestBed.createComponent(Host);
  fixture.detectChanges();
  const el = fixture.nativeElement as HTMLElement;
  const field = <T extends HTMLElement>(name: UiContactField) =>
    el.querySelector<T>(`[data-field="${name}"]`);
  return { fixture, host: fixture.componentInstance, el, field };
}

describe('UiContactFields', () => {
  it('offers the platforms after 請選擇 and labels the three fields', () => {
    const { el, field } = setup();
    const options = [...(field<HTMLSelectElement>('platform')?.options ?? [])];
    expect(options.map((o) => o.textContent?.trim())).toEqual(['請選擇', 'LINE', 'Discord']);
    const labels = [...el.querySelectorAll('label')].map((l) => l.textContent?.trim());
    // The label wraps its control, so its text starts with the name of the field.
    expect(labels[0]).toMatch(/^聯絡方式/);
    expect(labels[1]).toMatch(/^ID/);
    expect(labels[2]).toContain('備註');
    expect(labels[2]).toContain('選填');
    expect(el.querySelector('.hint')?.textContent).toBe('這些資料只有你、主辦人與管理員看得到。');
  });

  it('writes what is typed and chosen to the form of the page', () => {
    const { fixture, host, field } = setup();
    const platform = field<HTMLSelectElement>('platform');
    const handle = field<HTMLInputElement>('handle');
    if (!platform || !handle) throw new Error('fields missing');
    platform.selectedIndex = 2;
    platform.dispatchEvent(new Event('change'));
    handle.value = 'an_buygo';
    handle.dispatchEvent(new Event('input'));
    fixture.detectChanges();
    expect(host.form.getRawValue()).toEqual({ platform: 2, handle: 'an_buygo', note: '' });
  });

  it('shows the error the page gives for a field, and says which field was left', () => {
    const { fixture, host, el, field } = setup();
    expect(el.textContent).not.toContain('請選擇聯絡方式');
    host.errors.set({ platform: '請選擇聯絡方式' });
    fixture.detectChanges();
    expect(el.textContent).toContain('請選擇聯絡方式');
    field('handle')?.dispatchEvent(new Event('blur'));
    field('note')?.dispatchEvent(new Event('blur'));
    expect(host.left).toEqual(['handle', 'note']);
  });

  it('leaves the note and the hint out when the page does not want them', () => {
    const { fixture, host, el, field } = setup();
    host.withNote.set(false);
    host.hint.set('');
    fixture.detectChanges();
    expect(field('note')).toBeNull();
    expect(el.querySelector('.hint')).toBeNull();
  });
});
