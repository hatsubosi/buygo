import { TestBed } from '@angular/core/testing';
import { create } from '@bufbuild/protobuf';
import { describe, expect, it } from 'vitest';
import {
  ContactPlatform,
  OrganizerContactVisibility,
  OrganizerContactsSchema,
} from '../../core/api/gen/buygo/v1/common_pb';
import { isPublic, OrganizerContactsComponent } from './organizer-contacts';

const contacts = (visibility: OrganizerContactVisibility, handles: string[] = ['an_buygo']) =>
  create(OrganizerContactsSchema, {
    visibility,
    contacts: handles.map((handle) => ({
      label: '小安',
      platform: ContactPlatform.PLURK,
      handle,
    })),
  });

function render(value: ReturnType<typeof contacts> | undefined) {
  const fixture = TestBed.createComponent(OrganizerContactsComponent);
  fixture.componentRef.setInput('contacts', value);
  fixture.detectChanges();
  return fixture.nativeElement as HTMLElement;
}

describe('OrganizerContactsComponent', () => {
  it('lists each contact as its label, then the platform and account, as plain text', () => {
    const el = render(contacts(OrganizerContactVisibility.PARTICIPANTS, ['<b>an</b>', 'second']));
    expect(el.querySelector('h2')?.textContent).toBe('主辦人聯絡方式');
    const lines = [...el.querySelectorAll('li')].map((li) =>
      li.textContent?.replace(/\s+/g, ' ').trim(),
    );
    expect(lines).toEqual(['小安 Plurk · <b>an</b>', '小安 Plurk · second']);
    expect(el.querySelector('li b')).toBeNull();
  });

  it('is named by its heading', () => {
    const section = render(contacts(OrganizerContactVisibility.EVERYONE)).querySelector('section');
    const heading = section?.getAttribute('aria-labelledby') ?? '';
    expect(section?.querySelector(`#${heading}`)?.textContent).toBe('主辦人聯絡方式');
  });

  it('renders nothing for none, and for an unset field', () => {
    expect(render(undefined).querySelector('section')).toBeNull();
    expect(render(contacts(OrganizerContactVisibility.EVERYONE, [])).textContent?.trim()).toBe('');
  });

  it('knows which ones are public', () => {
    expect(isPublic(contacts(OrganizerContactVisibility.EVERYONE))).toBe(true);
    expect(isPublic(contacts(OrganizerContactVisibility.PARTICIPANTS))).toBe(false);
    expect(isPublic(contacts(OrganizerContactVisibility.EVERYONE, []))).toBe(false);
    expect(isPublic(undefined)).toBe(false);
  });
});
