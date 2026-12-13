import { create } from '@bufbuild/protobuf';
import { timestampDate, timestampFromDate, type Timestamp } from '@bufbuild/protobuf/wkt';
import {
  FormArray,
  FormControl,
  FormGroup,
  Validators,
  type AbstractControl,
  type ValidationErrors,
} from '@angular/forms';
import {
  type Event,
  type EventDiscount,
  EventDiscountSchema,
  type EventItem,
  type EventItemInput,
  EventItemInputSchema,
  type EventSettings,
  EventSettingsSchema,
} from '../../../../core/api/gen/buygo/v1/event_pb';
import { fromTaipeiInput, toTaipeiInput } from '../../../../shared/utils/taipei-time';
import { fieldError } from '../../group-buy/settings/settings-form';
import {
  contactsArray,
  contactsVisibility,
  fillContacts,
  storedVisibility,
  toOrganizerContacts,
} from '../../settings-blocks/organizer-contacts-form';

/** Backend limits (service/event_service.go), kept in the inputs' maxlength. */
export const EVENT_LIMITS = {
  title: 100,
  description: 5000,
  location: 200,
  notice: 5000,
  transfer: 1000,
  itemName: 100,
} as const;

/** money.MaxAmount: no price above 1,000,000,000. */
const MAX_AMOUNT = 1_000_000_000;
const WHOLE = /^\d+$/;

function text(max: number, required = false) {
  return new FormControl('', {
    nonNullable: true,
    validators: required
      ? [Validators.required, notBlank, Validators.maxLength(max)]
      : [Validators.maxLength(max)],
  });
}

function notBlank(c: AbstractControl): ValidationErrors | null {
  return typeof c.value === 'string' && c.value.length > 0 && c.value.trim() === ''
    ? { blank: true }
    : null;
}

/** A whole number from `min` up (empty passes: required speaks for that). */
function whole(min: number, max = MAX_AMOUNT, key = 'whole') {
  return (c: AbstractControl): ValidationErrors | null => {
    const v = String(c.value ?? '').trim();
    if (v === '') return null;
    return WHOLE.test(v) && Number(v) >= min && Number(v) <= max ? null : { [key]: min };
  };
}

function dateTime(c: AbstractControl): ValidationErrors | null {
  const v = String(c.value ?? '');
  return v === '' || fromTaipeiInput(v) ? null : { dateTime: true };
}

/** `end` not before `start` when both are filled; the error goes on the group. */
function inOrder(start: string, end: string) {
  return (g: AbstractControl): ValidationErrors | null => {
    const from = fromTaipeiInput(String(g.get(start)?.value ?? ''));
    const to = fromTaipeiInput(String(g.get(end)?.value ?? ''));
    return from && to && to < from ? { endBeforeStart: true } : null;
  };
}

/** EV-03: a cap may not drop below the seats already taken. */
function capCoversRegistered(g: AbstractControl): ValidationErrors | null {
  const max = String(g.get('max')?.value ?? '').trim();
  const registered = Number(g.get('registered')?.value ?? 0);
  return max !== '' && WHOLE.test(max) && Number(max) < registered
    ? { capBelowRegistered: registered }
    : null;
}

/** One discount per number of items. */
function distinctLevels(a: AbstractControl): ValidationErrors | null {
  const seen = new Set<string>();
  for (const g of (a as FormArray).controls) {
    const n = String(g.get('minItems')?.value ?? '').trim();
    if (n === '') continue;
    if (seen.has(n)) return { sameLevel: true };
    seen.add(n);
  }
  return null;
}

export function itemGroup(item?: EventItem) {
  const at = (t?: Timestamp) => (t ? toTaipeiInput(timestampDate(t)) : '');
  return new FormGroup(
    {
      id: new FormControl(item?.id ?? '', { nonNullable: true }),
      name: text(EVENT_LIMITS.itemName, true),
      price: new FormControl('', {
        nonNullable: true,
        validators: [Validators.required, whole(0)],
      }),
      allowMultiple: new FormControl(item?.allowMultiple ?? false, { nonNullable: true }),
      max: new FormControl('', { nonNullable: true, validators: [whole(0, 1_000_000)] }),
      min: new FormControl('', { nonNullable: true, validators: [whole(1, 1_000_000)] }),
      start: new FormControl(at(item?.startTime), { nonNullable: true, validators: [dateTime] }),
      end: new FormControl(at(item?.endTime), { nonNullable: true, validators: [dateTime] }),
      /** Seats taken (shown, never sent). */
      registered: new FormControl(item?.registeredQuantity ?? 0, { nonNullable: true }),
    },
    { validators: [inOrder('start', 'end'), capCoversRegistered] },
  );
}
export type ItemGroup = ReturnType<typeof itemGroup>;

function fillItem(g: ItemGroup, item?: EventItem): ItemGroup {
  if (!item) return g;
  g.patchValue({
    name: item.name,
    price: String(item.price),
    max: item.maxParticipants === undefined ? '' : String(item.maxParticipants),
    min: item.minParticipants === undefined ? '' : String(item.minParticipants),
  });
  return g;
}

export function discountGroup(d?: EventDiscount) {
  return new FormGroup({
    minItems: new FormControl(d ? String(d.minDistinctItems) : '2', {
      nonNullable: true,
      validators: [Validators.required, whole(2, 1000, 'level')],
    }),
    amount: new FormControl(d ? String(d.discountAmount) : '', {
      nonNullable: true,
      validators: [Validators.required, whole(1)],
    }),
  });
}
export type DiscountGroup = ReturnType<typeof discountGroup>;

/** The settings form: every field the canvas `EventSettings` edits. */
export function eventForm() {
  return new FormGroup(
    {
      title: text(EVENT_LIMITS.title, true),
      coverImageKey: new FormControl('', { nonNullable: true }),
      description: text(EVENT_LIMITS.description),
      location: text(EVENT_LIMITS.location),
      noticeText: text(EVENT_LIMITS.notice),
      startTime: new FormControl('', {
        nonNullable: true,
        validators: [Validators.required, dateTime],
      }),
      endTime: new FormControl('', {
        nonNullable: true,
        validators: [Validators.required, dateTime],
      }),
      deadline: new FormControl('', { nonNullable: true, validators: [dateTime] }),
      allowModification: new FormControl(true, { nonNullable: true }),
      // A new event takes cash only, like the table's default.
      cash: new FormControl(true, { nonNullable: true }),
      transfer: new FormControl(false, { nonNullable: true }),
      transferInstructions: text(EVENT_LIMITS.transfer),
      organizerContacts: contactsArray(),
      organizerVisibility: contactsVisibility(),
      items: new FormArray<ItemGroup>([]),
      discounts: new FormArray<DiscountGroup>([], { validators: [distinctLevels] }),
    },
    { validators: [inOrder('startTime', 'endTime')] },
  );
}
export type EventForm = ReturnType<typeof eventForm>;

/**
 * Fills the form from a stored event; with none, the new-event defaults
 * and one empty item row.
 */
export function fillEventForm(
  form: EventForm,
  ev?: Event,
  items: readonly EventItem[] = [],
  discounts: readonly EventDiscount[] = [],
): void {
  const at = (t?: Timestamp) => (t ? toTaipeiInput(timestampDate(t)) : '');
  const s = ev?.settings;
  form.controls.items.clear({ emitEvent: false });
  const rows = ev ? items : [undefined];
  for (const item of rows) form.controls.items.push(fillItem(itemGroup(item), item));
  fillContacts(form.controls.organizerContacts, s?.organizerContacts);
  form.controls.discounts.clear({ emitEvent: false });
  for (const d of discounts) form.controls.discounts.push(discountGroup(d));
  form.reset(
    s
      ? {
          title: s.title,
          coverImageKey: s.coverImageKey,
          description: s.description,
          location: s.location,
          noticeText: s.noticeText,
          startTime: at(s.startTime),
          endTime: at(s.endTime),
          deadline: at(s.registrationDeadline),
          allowModification: s.allowModification,
          cash: s.payment?.cashEnabled ?? false,
          transfer: s.payment?.transferEnabled ?? false,
          transferInstructions: s.payment?.transferInstructions ?? '',
          organizerContacts: form.controls.organizerContacts.getRawValue(),
          organizerVisibility: storedVisibility(s.organizerContacts),
          items: form.controls.items.getRawValue(),
          discounts: form.controls.discounts.getRawValue(),
        }
      : {
          items: form.controls.items.getRawValue(),
          discounts: [],
        },
  );
}

/** The level a new discount row starts at: one above the highest so far. */
export function nextLevel(form: EventForm): number {
  const levels = form.controls.discounts.controls.map((g) => Number(g.controls.minItems.value));
  return Math.max(1, ...levels.filter((n) => Number.isFinite(n))) + 1;
}

function stamp(v: string): Timestamp | undefined {
  const d = v ? fromTaipeiInput(v) : undefined;
  return d ? timestampFromDate(d) : undefined;
}

function optionalCount(v: string): number | undefined {
  return v.trim() === '' ? undefined : Number(v);
}

/** What CreateEvent and UpdateEvent take: the full settings, items and discounts. */
export function toEventInput(form: EventForm): {
  settings: EventSettings;
  items: EventItemInput[];
  discounts: EventDiscount[];
} {
  const v = form.getRawValue();
  return {
    settings: create(EventSettingsSchema, {
      title: v.title.trim(),
      description: v.description,
      coverImageKey: v.coverImageKey,
      startTime: stamp(v.startTime),
      endTime: stamp(v.endTime),
      location: v.location.trim(),
      registrationDeadline: stamp(v.deadline),
      allowModification: v.allowModification,
      noticeText: v.noticeText,
      payment: {
        cashEnabled: v.cash,
        transferEnabled: v.transfer,
        transferInstructions: v.transferInstructions,
      },
      organizerContacts: toOrganizerContacts(v.organizerContacts, v.organizerVisibility),
    }),
    items: v.items.map((it) =>
      create(EventItemInputSchema, {
        id: it.id,
        name: it.name.trim(),
        price: BigInt(it.price.trim()),
        allowMultiple: it.allowMultiple,
        maxParticipants: optionalCount(it.max),
        minParticipants: optionalCount(it.min),
        startTime: stamp(it.start),
        endTime: stamp(it.end),
      }),
    ),
    discounts: v.discounts.map((d) =>
      create(EventDiscountSchema, {
        minDistinctItems: Number(d.minItems),
        discountAmount: BigInt(d.amount.trim()),
      }),
    ),
  };
}

/** The line under a field when it is wrong; group-level errors are read apart. */
export function eventFieldError(c: AbstractControl, label: string): string {
  const e = c.errors;
  if (!e) return '';
  if (e['whole'] !== undefined) {
    return e['whole'] === 0 ? '請填 0 以上的整數' : `請填 ${e['whole']} 以上的整數`;
  }
  if (e['level'] !== undefined) return '請填 2 以上的整數';
  if (e['dateTime']) return '請填完整的日期與時間';
  return fieldError(c, label);
}
