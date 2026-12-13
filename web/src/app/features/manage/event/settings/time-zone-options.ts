import { defaultTimeZone, zoneOptionLabel } from '../../../../shared/utils/local-time';

export interface ZoneOption {
  value: string;
  label: string;
}

export interface ZoneOptions {
  /** 常用: the default zone first, then the usual places; no zone twice. */
  common: ZoneOption[];
  /** 全部: every zone the browser knows, by name. */
  all: ZoneOption[];
}

const COMMON = [
  'Asia/Taipei',
  'Asia/Tokyo',
  'Asia/Seoul',
  'Asia/Hong_Kong',
  'Asia/Singapore',
  'Asia/Bangkok',
  'America/Los_Angeles',
  'America/New_York',
  'Europe/London',
  'Europe/Paris',
];

let known: string[] | undefined;

/**
 * The zones to pick from. `stored` (the event's own zone) is added to 常用
 * when the browser's list does not have it, so an event never shows a blank
 * choice.
 */
export function zoneOptions(stored = ''): ZoneOptions {
  known ??= Intl.supportedValuesOf('timeZone').sort();
  const common = [...new Set([defaultTimeZone(), ...COMMON])];
  if (stored && !common.includes(stored) && !known.includes(stored)) common.push(stored);
  const option = (value: string): ZoneOption => ({ value, label: zoneOptionLabel(value) });
  return { common: common.map(option), all: known.map(option) };
}
