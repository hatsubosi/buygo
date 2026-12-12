import { timestampDate, timestampFromDate, type Timestamp } from '@bufbuild/protobuf/wkt';
import type { Announcement } from '../../../core/api/gen/buygo/v1/user_pb';
import {
  formatTaipeiShortDate,
  fromTaipeiInput,
  toTaipeiInput,
} from '../../../shared/utils/taipei-time';

/** The same limits as the backend, counted in Unicode code points. */
export const TITLE_MAX = 100;
export const BODY_MAX = 5000;

/** How often the list re-reads the clock for the status words. */
export const ANNOUNCEMENT_TICK_MS = 60_000;

/** The three status words (GLOSSARY 公告); they are the keys of STATUS_TONES.announcement. */
export type AnnouncementStatus = '顯示中' | '還沒開始' | '已結束';

/** Characters as the backend counts them: code points, so an emoji is one. */
export function codePoints(s: string): number {
  return [...s].length;
}

/**
 * Status from the times and `now`, with the backend's boundaries: shown from
 * `starts_at` on (inclusive) until `ends_at` (exclusive).
 */
export function announcementStatus(
  a: Pick<Announcement, 'startsAt' | 'endsAt'>,
  now: Date,
): AnnouncementStatus {
  if (a.endsAt && timestampDate(a.endsAt).getTime() <= now.getTime()) return '已結束';
  if (a.startsAt && timestampDate(a.startsAt).getTime() > now.getTime()) return '還沒開始';
  return '顯示中';
}

/** 「11/14 起 · 到 12/15」 or 「11/10 起 · 沒有結束時間」, in Taipei time. */
export function announcementPeriod(
  a: Pick<Announcement, 'startsAt' | 'endsAt'>,
  now: Date,
): string {
  const start = a.startsAt ? `${formatTaipeiShortDate(timestampDate(a.startsAt), now)} 起` : '';
  const end = a.endsAt
    ? `到 ${formatTaipeiShortDate(timestampDate(a.endsAt), now)}`
    : '沒有結束時間';
  return `${start} · ${end}`;
}

/** What the form holds; the two times are datetime-local texts read as Taipei time. */
export interface AnnouncementValue {
  title: string;
  body: string;
  pinned: boolean;
  startsAt: string;
  endsAt: string;
}

export type AnnouncementField = 'title' | 'body' | 'startsAt' | 'endsAt';

/** The fields in the order they sit on the form (the first wrong one gets the focus). */
export const FIELD_ORDER: readonly AnnouncementField[] = ['title', 'body', 'startsAt', 'endsAt'];

/** What CreateAnnouncement and UpdateAnnouncement take (an update replaces every field). */
export interface AnnouncementPayload {
  title: string;
  body: string;
  pinned: boolean;
  startsAt: Timestamp;
  /** Unset means it never ends. */
  endsAt?: Timestamp;
}

/** A new announcement: starts at the current minute, so it shows at once. */
export function blankValue(now: Date): AnnouncementValue {
  return { title: '', body: '', pinned: false, startsAt: toTaipeiInput(now), endsAt: '' };
}

/** The form's value for an announcement being edited. */
export function valueOf(a: Announcement): AnnouncementValue {
  return {
    title: a.title,
    body: a.body,
    pinned: a.pinned,
    startsAt: a.startsAt ? toTaipeiInput(timestampDate(a.startsAt)) : '',
    endsAt: a.endsAt ? toTaipeiInput(timestampDate(a.endsAt)) : '',
  };
}

/**
 * A time field as a timestamp. A field still showing the minute of the
 * original is not read again: the original, with its seconds, goes back.
 */
function resolve(text: string, original: Timestamp | undefined): Timestamp | undefined {
  if (original && text === toTaipeiInput(timestampDate(original))) return original;
  const date = fromTaipeiInput(text);
  return date ? timestampFromDate(date) : undefined;
}

/** The message of each wrong field; none for a good value. */
export function announcementErrors(
  v: AnnouncementValue,
  original: Announcement | null = null,
): Partial<Record<AnnouncementField, string>> {
  const errors: Partial<Record<AnnouncementField, string>> = {};
  const title = v.title.trim();
  if (title === '') errors.title = '請填寫標題';
  else if (codePoints(title) > TITLE_MAX) errors.title = `標題最多 ${TITLE_MAX} 字`;
  if (codePoints(v.body) > BODY_MAX) errors.body = '內文最多 5,000 字';
  const start = resolve(v.startsAt, original?.startsAt);
  if (!start) errors.startsAt = '請選擇開始顯示的時間';
  if (v.endsAt !== '') {
    const end = resolve(v.endsAt, original?.endsAt);
    if (!end) errors.endsAt = '請選擇結束顯示的時間';
    else if (start && timestampDate(end).getTime() <= timestampDate(start).getTime()) {
      errors.endsAt = '結束時間要晚於開始時間';
    }
  }
  return errors;
}

/** The request body for a value with no errors; `original` is the announcement being edited. */
export function announcementPayload(
  v: AnnouncementValue,
  original: Announcement | null,
): AnnouncementPayload {
  const startsAt = resolve(v.startsAt, original?.startsAt);
  if (!startsAt) throw new Error('announcementPayload: the start time is not valid');
  return {
    title: v.title.trim(),
    body: v.body,
    pinned: v.pinned,
    startsAt,
    endsAt: v.endsAt === '' ? undefined : resolve(v.endsAt, original?.endsAt),
  };
}
