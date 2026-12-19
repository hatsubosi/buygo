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
import { parseAmount } from '../../../../shared/utils/amount';
import { defaultTimeZone, fromInput, toInput } from '../../../../shared/utils/local-time';
import { fieldError } from '../../group-buy/settings/settings-form';
import {
  contactsArray,
  contactsVisibility,
  fillContacts,
  storedVisibility,
  toOrganizerContacts,
} from '../../settings-blocks/organizer-contacts-form';
import { itemVisibility, storedItemVisibility } from '../../settings-blocks/visibility-block';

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

/** What was typed in a count or an amount, read like every amount field: null when not whole. */
function typedWhole(v: unknown): number | null {
  const n = parseAmount(String(v ?? ''));
  return n === null || n > BigInt(Number.MAX_SAFE_INTEGER) ? null : Number(n);
}

/** A whole number from `min` up (empty passes: required speaks for that). */
function whole(min: number, max = MAX_AMOUNT, key = 'whole') {
  return (c: AbstractControl): ValidationErrors | null => {
    if (String(c.value ?? '').trim() === '') return null;
    const n = typedWhole(c.value);
    return n !== null && n >= min && n <= max ? null : { [key]: min };
  };
}

/** The zone the form's event takes place in; the default's until the form has one. */
function eventZone(c: AbstractControl): string {
  return String(c.root.get('timeZone')?.value ?? '') || defaultTimeZone();
}

/** A time in the event's zone (the event's and its items' start and end). */
function dateTime(c: AbstractControl): ValidationErrors | null {
  const v = String(c.value ?? '');
  return v === '' || fromInput(v, eventZone(c)) ? null : { dateTime: true };
}

/** A time in the device's zone (the registration deadline). */
function deviceDateTime(c: AbstractControl): ValidationErrors | null {
  const v = String(c.value ?? '');
  return v === '' || fromInput(v) ? null : { dateTime: true };
}

/** `end` not before `start` when both are filled; the error goes on the group. */
function inOrder(start: string, end: string) {
  return (g: AbstractControl): ValidationErrors | null => {
    const zone = eventZone(g);
    const from = fromInput(String(g.get(start)?.value ?? ''), zone);
    const to = fromInput(String(g.get(end)?.value ?? ''), zone);
    return from && to && to < from ? { endBeforeStart: true } : null;
  };
}

/**
 * The event's zone changed: the typed times stay as they are, so each one
 * names another instant (or none, in a zone where the clocks skip it), and
 * the checks run again.
 */
export function revalidateTimes(form: EventForm): void {
  form.controls.startTime.updateValueAndValidity();
  form.controls.endTime.updateValueAndValidity();
  for (const g of form.controls.items.controls) {
    g.controls.start.updateValueAndValidity();
    g.controls.end.updateValueAndValidity();
  }
}

/** EV-03: a cap may not drop below the seats already taken. */
function capCoversRegistered(g: AbstractControl): ValidationErrors | null {
  const max = typedWhole(g.get('max')?.value);
  const registered = Number(g.get('registered')?.value ?? 0);
  return max !== null && max < registered ? { capBelowRegistered: registered } : null;
}

/** One discount per number of items. */
function distinctLevels(a: AbstractControl): ValidationErrors | null {
  const seen = new Set<string>();
  for (const g of (a as FormArray).controls) {
    const typed = String(g.get('minItems')?.value ?? '').trim();
    if (typed === '') continue;
    // 2 and １，０ read alike: compare what was read, not the text, when it can be read.
    const n = String(typedWhole(typed) ?? typed);
    if (seen.has(n)) return { sameLevel: true };
    seen.add(n);
  }
  return null;
}

export function itemGroup(item?: EventItem, zone?: string) {
  const at = (t?: Timestamp) => (t ? toInput(timestampDate(t), zone) : '');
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

/** The settings form: every field the event settings page edits. */
export function eventForm() {
  return new FormGroup(
    {
      title: text(EVENT_LIMITS.title, true),
      coverImageKey: new FormControl('', { nonNullable: true }),
      description: text(EVENT_LIMITS.description),
      location: text(EVENT_LIMITS.location),
      noticeText: text(EVENT_LIMITS.notice),
      // Before the times: a reset sets them in this order, and they are read in this zone.
      /** IANA name of the zone the start and end times are in (EV-06). */
      timeZone: new FormControl(defaultTimeZone(), {
        nonNullable: true,
        validators: [Validators.required],
      }),
      startTime: new FormControl('', {
        nonNullable: true,
        validators: [Validators.required, dateTime],
      }),
      endTime: new FormControl('', {
        nonNullable: true,
        validators: [Validators.required, dateTime],
      }),
      deadline: new FormControl('', { nonNullable: true, validators: [deviceDateTime] }),
      allowModification: new FormControl(true, { nonNullable: true }),
      // A new event takes cash only, like the table's default.
      cash: new FormControl(true, { nonNullable: true }),
      transfer: new FormControl(false, { nonNullable: true }),
      transferInstructions: text(EVENT_LIMITS.transfer),
      organizerContacts: contactsArray(),
      organizerVisibility: contactsVisibility(),
      visibility: itemVisibility(),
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
  const s = ev?.settings;
  const zone = s?.timeZone || defaultTimeZone();
  // The event's times are in its zone, the registration deadline in the device's.
  const at = (t?: Timestamp) => (t ? toInput(timestampDate(t), zone) : '');
  form.controls.items.clear({ emitEvent: false });
  const rows = ev ? items : [undefined];
  for (const item of rows) form.controls.items.push(fillItem(itemGroup(item, zone), item));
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
          deadline: s.registrationDeadline ? toInput(timestampDate(s.registrationDeadline)) : '',
          timeZone: zone,
          allowModification: s.allowModification,
          cash: s.payment?.cashEnabled ?? false,
          transfer: s.payment?.transferEnabled ?? false,
          transferInstructions: s.payment?.transferInstructions ?? '',
          organizerContacts: form.controls.organizerContacts.getRawValue(),
          organizerVisibility: storedVisibility(s.organizerContacts),
          visibility: storedItemVisibility(s.visibility),
          items: form.controls.items.getRawValue(),
          discounts: form.controls.discounts.getRawValue(),
        }
      : {
          timeZone: zone,
          items: form.controls.items.getRawValue(),
          discounts: [],
        },
  );
}

/** The level a new discount row starts at: one above the highest so far. */
export function nextLevel(form: EventForm): number {
  const levels = form.controls.discounts.controls.map(
    (g) => typedWhole(g.controls.minItems.value) ?? NaN,
  );
  return Math.max(1, ...levels.filter((n) => Number.isFinite(n))) + 1;
}

/** A typed time as a timestamp; `stored` is what the server had, kept while the text still reads the same. */
function stamp(v: string, zone?: string, stored?: Timestamp): Timestamp | undefined {
  const d = v ? fromInput(v, zone, stored ? timestampDate(stored) : undefined) : undefined;
  return d ? timestampFromDate(d) : undefined;
}

/** The form is valid before it is read (the page checks), so a field that cannot be read is a bug. */
function readOrThrow<T>(value: T | null): T {
  if (value === null) throw new Error('toEventInput: a number field cannot be read');
  return value;
}

function optionalCount(v: string): number | undefined {
  return v.trim() === '' ? undefined : readOrThrow(typedWhole(v));
}

/** The event as the server has it, for the times the form must not re-read from text. */
export interface StoredEvent {
  settings?: EventSettings;
  items?: readonly EventItem[];
}

/** What CreateEvent and UpdateEvent take: the full settings, items and discounts. */
export function toEventInput(
  form: EventForm,
  stored: StoredEvent = {},
): {
  settings: EventSettings;
  items: EventItemInput[];
  discounts: EventDiscount[];
} {
  const v = form.getRawValue();
  const old = stored.settings;
  const oldItem = (id: string) => (id ? stored.items?.find((i) => i.id === id) : undefined);
  return {
    settings: create(EventSettingsSchema, {
      title: v.title.trim(),
      description: v.description,
      coverImageKey: v.coverImageKey,
      startTime: stamp(v.startTime, v.timeZone, old?.startTime),
      endTime: stamp(v.endTime, v.timeZone, old?.endTime),
      timeZone: v.timeZone,
      location: v.location.trim(),
      registrationDeadline: stamp(v.deadline, undefined, old?.registrationDeadline),
      allowModification: v.allowModification,
      noticeText: v.noticeText,
      payment: {
        cashEnabled: v.cash,
        transferEnabled: v.transfer,
        transferInstructions: v.transferInstructions,
      },
      organizerContacts: toOrganizerContacts(v.organizerContacts, v.organizerVisibility),
      visibility: v.visibility,
    }),
    items: v.items.map((it) =>
      create(EventItemInputSchema, {
        id: it.id,
        name: it.name.trim(),
        price: readOrThrow(parseAmount(it.price)),
        allowMultiple: it.allowMultiple,
        maxParticipants: optionalCount(it.max),
        minParticipants: optionalCount(it.min),
        startTime: stamp(it.start, v.timeZone, oldItem(it.id)?.startTime),
        endTime: stamp(it.end, v.timeZone, oldItem(it.id)?.endTime),
      }),
    ),
    discounts: v.discounts.map((d) =>
      create(EventDiscountSchema, {
        minDistinctItems: readOrThrow(typedWhole(d.minItems)),
        discountAmount: readOrThrow(parseAmount(d.amount)),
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
