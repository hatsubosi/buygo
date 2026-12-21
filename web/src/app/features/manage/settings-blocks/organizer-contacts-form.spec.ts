import { create } from '@bufbuild/protobuf';
import { describe, expect, it } from 'vitest';
import {
  ContactPlatform,
  OrganizerContactVisibility,
  OrganizerContactsSchema,
} from '../../../core/api/gen/buygo/v1/common_pb';
import {
  CONTACT_LIMITS,
  contactError,
  contactGroup,
  contactsArray,
  contactsVisibility,
  fillContacts,
  storedVisibility,
  toOrganizerContacts,
} from './organizer-contacts-form';

const STORED = create(OrganizerContactsSchema, {
  visibility: OrganizerContactVisibility.EVERYONE,
  contacts: [
    { label: '小安', platform: ContactPlatform.LINE, handle: 'an_buygo' },
    { label: '客服', platform: ContactPlatform.DISCORD, handle: 'help#1' },
  ],
});

describe('organizer contacts form', () => {
  it('fills the rows from the stored contacts, replacing the old ones', () => {
    const rows = contactsArray();
    rows.push(contactGroup('舊的', ContactPlatform.OTHER, 'x'));
    fillContacts(rows, STORED);
    expect(rows.getRawValue()).toEqual([
      { label: '小安', platform: ContactPlatform.LINE, handle: 'an_buygo' },
      { label: '客服', platform: ContactPlatform.DISCORD, handle: 'help#1' },
    ]);
    fillContacts(rows, undefined);
    expect(rows.length).toBe(0);
  });

  it('reads the stored visibility, and an unset one as participants', () => {
    expect(storedVisibility(STORED)).toBe(OrganizerContactVisibility.EVERYONE);
    expect(storedVisibility(undefined)).toBe(OrganizerContactVisibility.PARTICIPANTS);
    expect(contactsVisibility().value).toBe(OrganizerContactVisibility.PARTICIPANTS);
  });

  it('sends trimmed rows, and nothing at all when there are none', () => {
    const rows = [{ label: ' 小安 ', platform: ContactPlatform.LINE, handle: ' an ' }];
    const sent = toOrganizerContacts(rows, OrganizerContactVisibility.EVERYONE);
    expect(sent?.visibility).toBe(OrganizerContactVisibility.EVERYONE);
    expect(sent?.contacts.map((c) => [c.label, c.platform, c.handle])).toEqual([
      ['小安', ContactPlatform.LINE, 'an'],
    ]);
    expect(toOrganizerContacts([], OrganizerContactVisibility.EVERYONE)).toBeUndefined();
  });

  it('needs a name, a platform and an account, within the limits', () => {
    const g = contactGroup();
    const { label, platform, handle } = g.controls;
    expect(g.valid).toBe(false);
    label.setValue('  ');
    expect(label.errors).toEqual({ blank: true });
    label.setValue('字'.repeat(CONTACT_LIMITS.label + 1));
    expect(label.errors?.['maxlength']).toBeTruthy();
    label.setValue('字'.repeat(CONTACT_LIMITS.label));
    platform.setValue(ContactPlatform.PLURK);
    handle.setValue('字'.repeat(CONTACT_LIMITS.handle + 1));
    expect(handle.errors?.['maxlength']).toBeTruthy();
    handle.setValue('字'.repeat(CONTACT_LIMITS.handle));
    expect(g.valid).toBe(true);
  });

  it('words each error, and only once the field was touched', () => {
    const g = contactGroup('', ContactPlatform.UNSPECIFIED, '');
    expect(contactError(g.controls.label, '稱呼')).toBe('');
    g.markAllAsTouched();
    expect(contactError(g.controls.label, '稱呼')).toBe('請填寫稱呼');
    expect(contactError(g.controls.platform, '平台')).toBe('請選擇平台');
    expect(contactError(g.controls.handle, '帳號')).toBe('請填寫帳號');
    g.controls.label.setValue('字'.repeat(51));
    expect(contactError(g.controls.label, '稱呼')).toBe('稱呼最多 50 字');
    g.controls.label.setValue('小安');
    expect(contactError(g.controls.label, '稱呼')).toBe('');
  });
});
