import { signal } from '@angular/core';

/**
 * Every date and time on screen goes through here (frontend.md「時間」);
 * screens never format dates themselves, and never use toLocale*.
 *
 * Ordinary times (deadlines, payments, announcements) are shown in the
 * device's time zone; the start and end of an event and its items are shown
 * in the event's zone and pass it as `zone`. A time that has hours and minutes
 * gets 「（GMT+9）」 after it when its zone's offset at that instant differs from
 * the default zone's or the device's.
 */

/** The default zone until GetMe has answered. */
export const FALLBACK_TIME_ZONE = 'Asia/Taipei';

const defaultZone = signal(FALLBACK_TIME_ZONE);

/** The deployment's default time zone (BUYGO_DEFAULT_TIME_ZONE); a signal, so views redraw when it arrives. */
export const defaultTimeZone = defaultZone.asReadonly();

/** Sets the default zone from GetMe; a name this browser does not know is ignored. */
export function setDefaultTimeZone(name: string): void {
  if (name && partsFormatOf(name)) defaultZone.set(name);
}

let deviceZoneOverride: string | undefined;

/** Tests only: pretend the device is in `zone`; undefined goes back to the real one. */
export function overrideDeviceTimeZone(zone: string | undefined): void {
  deviceZoneOverride = zone;
}

/** The device's IANA zone; the default zone when the browser does not say. */
export function deviceTimeZone(): string {
  const name = deviceZoneOverride ?? Intl.DateTimeFormat().resolvedOptions().timeZone;
  return name && partsFormatOf(name) ? name : defaultZone();
}

// One formatter per zone; null remembers a name the browser rejects.
const formats = new Map<string, Intl.DateTimeFormat | null>();
const weekdayFormats = new Map<string, Intl.DateTimeFormat>();

function makeFormat(zone: string): Intl.DateTimeFormat {
  return new Intl.DateTimeFormat('en-US', {
    timeZone: zone,
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    hourCycle: 'h23',
  });
}

function partsFormatOf(zone: string): Intl.DateTimeFormat | null {
  let format = formats.get(zone);
  if (format === undefined) {
    try {
      format = makeFormat(zone);
    } catch {
      format = null;
    }
    formats.set(zone, format);
  }
  return format;
}

/** The zone to use: the given one, the device's when none, the default when the name is unknown. */
function resolve(zone: string | undefined): string {
  if (zone === undefined) return deviceTimeZone();
  return partsFormatOf(zone) ? zone : defaultZone();
}

type Parts = Record<'year' | 'month' | 'day' | 'hour' | 'minute', string>;

function parts(date: Date, zone: string): Parts {
  const out: Record<string, string> = {};
  for (const p of (partsFormatOf(zone) ?? makeFormat('UTC')).formatToParts(date))
    out[p.type] = p.value;
  return out as Parts;
}

/** Minutes east of UTC that `zone` is at, at the minute `date` falls in. */
function offsetMinutes(date: Date, zone: string): number {
  const p = parts(date, zone);
  const wall = Date.UTC(+p.year, +p.month - 1, +p.day, +p.hour, +p.minute);
  return Math.round((wall - Math.floor(date.getTime() / 60000) * 60000) / 60000);
}

/** 「（GMT+9）」 or 「（GMT+5:30）」; 「（GMT）」 at offset 0. */
function offsetText(minutes: number): string {
  if (minutes === 0) return '（GMT）';
  const abs = Math.abs(minutes);
  const mm = abs % 60 ? `:${String(abs % 60).padStart(2, '0')}` : '';
  return `（GMT${minutes < 0 ? '-' : '+'}${Math.floor(abs / 60)}${mm}）`;
}

/**
 * 「（GMT+9）」 when `zone` (the device's when omitted) is not at the same
 * offset as the default zone or the device at that instant; otherwise ''.
 */
export function zoneSuffix(date: Date, zone?: string): string {
  const shown = resolve(zone);
  const offset = offsetMinutes(date, shown);
  const differs =
    offset !== offsetMinutes(date, defaultZone()) ||
    offset !== offsetMinutes(date, deviceTimeZone());
  return differs ? offsetText(offset) : '';
}

/** 2026/10/02 */
export function formatDate(date: Date, zone?: string): string {
  const p = parts(date, resolve(zone));
  return `${p.year}/${p.month}/${p.day}`;
}

/** 10/02, or 2026/10/02 when the year is not `now`'s (both in the zone shown). */
export function formatShortDate(date: Date, now: Date, zone?: string): string {
  const shown = resolve(zone);
  const p = parts(date, shown);
  return p.year === parts(now, shown).year
    ? `${p.month}/${p.day}`
    : `${p.year}/${p.month}/${p.day}`;
}

/** 14:30, plus the suffix unless `suffix` is false. */
export function formatTime(date: Date, zone?: string, suffix = true): string {
  const shown = resolve(zone);
  const p = parts(date, shown);
  return `${p.hour}:${p.minute}${suffix ? zoneSuffix(date, shown) : ''}`;
}

/** 2026/10/02 14:30, plus the suffix unless `suffix` is false. */
export function formatDateTime(date: Date, zone?: string, suffix = true): string {
  const shown = resolve(zone);
  const p = parts(date, shown);
  return `${p.year}/${p.month}/${p.day} ${p.hour}:${p.minute}${suffix ? zoneSuffix(date, shown) : ''}`;
}

const WEEKDAYS: Record<string, string> = {
  Sun: '日',
  Mon: '一',
  Tue: '二',
  Wed: '三',
  Thu: '四',
  Fri: '五',
  Sat: '六',
};

function weekdayOf(date: Date, zone: string): string {
  let format = weekdayFormats.get(zone);
  if (!format) {
    format = new Intl.DateTimeFormat('en-US', { timeZone: zone, weekday: 'short' });
    weekdayFormats.set(zone, format);
  }
  return WEEKDAYS[format.format(date)] ?? '';
}

/**
 * 11/30（一）23:59, with the year (2027/01/05（二）23:59) when it is not
 * `now`'s, plus the suffix unless `suffix` is false.
 */
export function formatDeadline(date: Date, now: Date, zone?: string, suffix = true): string {
  const shown = resolve(zone);
  const p = parts(date, shown);
  const day = formatShortDate(date, now, shown);
  return `${day}（${weekdayOf(date, shown)}）${p.hour}:${p.minute}${suffix ? zoneSuffix(date, shown) : ''}`;
}

/** Whether two instants fall on the same calendar day in the zone shown. */
export function isSameDay(a: Date, b: Date, zone?: string): boolean {
  const shown = resolve(zone);
  return formatDate(a, shown) === formatDate(b, shown);
}

/** The hour of day (0 to 23) in the zone shown. */
export function hourOf(date: Date, zone?: string): number {
  return +parts(date, resolve(zone)).hour;
}

/** 2026-11-30T23:59: the value of an `<input type="datetime-local">` showing `date` in the zone. */
export function toInput(date: Date, zone?: string): string {
  const p = parts(date, resolve(zone));
  return `${p.year}-${p.month}-${p.day}T${p.hour}:${p.minute}`;
}

/**
 * The instant a datetime-local value names as wall-clock time in the zone;
 * undefined when it is not a real date and time there: a day that does not
 * exist (02-30) or a time the clocks skip (the hour daylight saving jumps
 * over). A time the clocks pass twice means the earlier one. When `stored` is
 * the instant the form was filled from and the value still reads the same,
 * `stored` itself comes back, so saving an untouched field changes nothing.
 */
export function fromInput(value: string, zone?: string, stored?: Date): Date | undefined {
  if (!/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$/.test(value)) return undefined;
  const shown = resolve(zone);
  if (stored && toInput(stored, shown) === value) return stored;
  const wall = new Date(`${value}:00Z`).getTime();
  if (Number.isNaN(wall)) return undefined;
  // Which offsets the zone is at around then (a day either side tells both
  // sides of a clock change); try each and keep the ones that read back as
  // the same text.
  const offsets = new Set([
    offsetMinutes(new Date(wall - 86_400_000), shown),
    offsetMinutes(new Date(wall + 86_400_000), shown),
  ]);
  const found = [...offsets]
    .map((o) => new Date(wall - o * 60_000))
    .filter((d) => toInput(d, shown) === value)
    .sort((a, b) => a.getTime() - b.getTime());
  return found[0];
}

const nameFormats = new Map<string, Intl.DateTimeFormat>();

/**
 * 「日本時間」 for Asia/Tokyo: the browser's Chinese name of the zone with
 * 「標準時間」 shortened to 「時間」. When it has no name (it gives 「GMT+00:00」),
 * the IANA name.
 */
export function zoneName(zone: string): string {
  const shown = resolve(zone);
  let format = nameFormats.get(shown);
  if (!format) {
    format = new Intl.DateTimeFormat('zh-TW', { timeZone: shown, timeZoneName: 'longGeneric' });
    nameFormats.set(shown, format);
  }
  const name = format.formatToParts(new Date()).find((p) => p.type === 'timeZoneName')?.value ?? '';
  return !name || name.includes('GMT') ? shown : name.replace('標準時間', '時間');
}

/** An option of a zone list: 「日本時間（Asia/Tokyo）」. */
export function zoneOptionLabel(zone: string): string {
  const name = zoneName(zone);
  return name === zone ? zone : `${name}（${zone}）`;
}

/**
 * How an input says which zone it is in: 「台北時間」 for the default zone,
 * 「日本時間（Asia/Tokyo）」 for any other.
 */
export function zoneLabel(zone: string): string {
  const shown = resolve(zone);
  const name = zoneName(shown);
  return shown === defaultZone() || name === shown ? name : `${name}（${shown}）`;
}

/** The note beside an input in the device's zone that always names it: 「台北時間」 on the default. */
export function deviceZoneLabel(): string {
  return zoneLabel(deviceTimeZone());
}

/**
 * The note beside an input that takes a time in the device's zone: its name
 * (「日本時間（Asia/Tokyo）」) when the device is not in the default zone, else ''.
 */
export function otherZoneHint(): string {
  return deviceTimeZone() === defaultZone() ? '' : zoneLabel(deviceTimeZone());
}

/** `text` for an input in the device's zone, with the zone first (「日本時間（Asia/Tokyo）。…」) when it is not the default. */
export function withZoneHint(text: string): string {
  const zone = otherZoneHint();
  return zone ? `${zone}。${text}` : text;
}

/** `text` for an input whose zone is always written: 「台北時間。…」. */
export function withDeviceZone(text: string): string {
  return `${deviceZoneLabel()}。${text}`;
}
