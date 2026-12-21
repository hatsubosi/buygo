import { create } from '@bufbuild/protobuf';
import {
  FormArray,
  FormControl,
  FormGroup,
  Validators,
  type AbstractControl,
  type ValidationErrors,
} from '@angular/forms';
import {
  ContactPlatform,
  OrganizerContactSchema,
  OrganizerContactVisibility,
  type OrganizerContacts,
  OrganizerContactsSchema,
} from '../../../core/api/gen/buygo/v1/common_pb';
import { platformLabel } from '../../groupbuy/checkout';

/** Backend limits (GB-23, EV-05; domain/organizer), kept in the inputs' maxlength. */
export const CONTACT_LIMITS = { max: 5, label: 50, handle: 100 } as const;

function notBlank(c: AbstractControl): ValidationErrors | null {
  return typeof c.value === 'string' && c.value.length > 0 && c.value.trim() === ''
    ? { blank: true }
    : null;
}

function chosen(c: AbstractControl): ValidationErrors | null {
  return c.value === ContactPlatform.UNSPECIFIED ? { required: true } : null;
}

/** One 稱呼 / 平台 / 帳號 row. */
export function contactGroup(label = '', platform = ContactPlatform.UNSPECIFIED, handle = '') {
  return new FormGroup({
    label: new FormControl(label, {
      nonNullable: true,
      validators: [Validators.required, notBlank, Validators.maxLength(CONTACT_LIMITS.label)],
    }),
    platform: new FormControl<ContactPlatform>(platform, {
      nonNullable: true,
      validators: [chosen],
    }),
    handle: new FormControl(handle, {
      nonNullable: true,
      validators: [Validators.required, notBlank, Validators.maxLength(CONTACT_LIMITS.handle)],
    }),
  });
}
export type ContactGroup = ReturnType<typeof contactGroup>;

export function contactsArray() {
  return new FormArray<ContactGroup>([]);
}

/** Who sees them; a new set is for the people with an order or registration. */
export function contactsVisibility() {
  return new FormControl<OrganizerContactVisibility>(OrganizerContactVisibility.PARTICIPANTS, {
    nonNullable: true,
  });
}

/** Replaces the rows with the stored contacts (none: no rows). */
export function fillContacts(
  rows: FormArray<ContactGroup>,
  stored: OrganizerContacts | undefined,
): void {
  rows.clear({ emitEvent: false });
  for (const c of stored?.contacts ?? []) rows.push(contactGroup(c.label, c.platform, c.handle));
}

/** The stored visibility; an unset one is the default. */
export function storedVisibility(
  stored: OrganizerContacts | undefined,
): OrganizerContactVisibility {
  return stored?.visibility === OrganizerContactVisibility.EVERYONE
    ? OrganizerContactVisibility.EVERYONE
    : OrganizerContactVisibility.PARTICIPANTS;
}

/** What the settings carry: nothing at all when there are no rows (that clears them). */
export function toOrganizerContacts(
  rows: readonly { label: string; platform: ContactPlatform; handle: string }[],
  visibility: OrganizerContactVisibility,
): OrganizerContacts | undefined {
  if (rows.length === 0) return undefined;
  return create(OrganizerContactsSchema, {
    visibility,
    contacts: rows.map((r) =>
      create(OrganizerContactSchema, {
        label: r.label.trim(),
        platform: r.platform,
        handle: r.handle.trim(),
      }),
    ),
  });
}

/** The line under a contact field when it is wrong. */
export function contactError(c: AbstractControl, label: string): string {
  if (!c.touched) return '';
  const e = c.errors;
  if (!e) return '';
  if (e['required'] || e['blank']) return label === '平台' ? '請選擇平台' : `請填寫${label}`;
  if (e['maxlength']) return `${label}最多 ${e['maxlength'].requiredLength} 字`;
  return `${label}不正確`;
}

/**
 * 「2 個：小安（LINE）、客服（LINE）。所有人看得到」: the rows in one line, for
 * the folded row of a settings page. `participants` is the page's word for the
 * default audience (已下單的人, 已報名的人).
 */
export function contactsSummary(
  rows: { label: string; platform: ContactPlatform }[],
  visibility: OrganizerContactVisibility,
  participants: string,
): string {
  if (rows.length === 0) return '還沒有。成員只會看到主辦人的名字';
  const names = rows.map((r) => {
    const platform = platformLabel(r.platform);
    return `${r.label.trim() || '沒填稱呼'}${platform ? `（${platform}）` : ''}`;
  });
  const who = visibility === OrganizerContactVisibility.EVERYONE ? '所有人' : participants;
  return `${rows.length} 個：${names.join('、')}。${who}看得到`;
}
