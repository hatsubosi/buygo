/**
 * Dates and times are always shown in Taipei time, whatever the browser's
 * time zone is (frontend.md「時間」); screens use these, never toLocale*.
 */
const TIME_ZONE = 'Asia/Taipei';

const partsFormat = new Intl.DateTimeFormat('en-US', {
  timeZone: TIME_ZONE,
  year: 'numeric',
  month: '2-digit',
  day: '2-digit',
  hour: '2-digit',
  minute: '2-digit',
  hourCycle: 'h23',
});

function parts(date: Date): Record<'year' | 'month' | 'day' | 'hour' | 'minute', string> {
  const out: Record<string, string> = {};
  for (const p of partsFormat.formatToParts(date)) out[p.type] = p.value;
  return out as Record<'year' | 'month' | 'day' | 'hour' | 'minute', string>;
}

/** 2026/10/02 */
export function formatTaipeiDate(date: Date): string {
  const p = parts(date);
  return `${p.year}/${p.month}/${p.day}`;
}

/** 10/02, or 2026/10/02 when the year is not `now`'s (Taipei) year. */
export function formatTaipeiShortDate(date: Date, now: Date): string {
  const p = parts(date);
  return p.year === parts(now).year ? `${p.month}/${p.day}` : `${p.year}/${p.month}/${p.day}`;
}

/** 2026/10/02 14:30 */
export function formatTaipeiDateTime(date: Date): string {
  const p = parts(date);
  return `${p.year}/${p.month}/${p.day} ${p.hour}:${p.minute}`;
}

const weekdayFormat = new Intl.DateTimeFormat('en-US', { timeZone: TIME_ZONE, weekday: 'short' });
const WEEKDAYS: Record<string, string> = {
  Sun: '日',
  Mon: '一',
  Tue: '二',
  Wed: '三',
  Thu: '四',
  Fri: '五',
  Sat: '六',
};

/** 11/30（一）23:59, with the year (2027/01/05（二）23:59) when it is not `now`'s (Taipei) year. */
export function formatTaipeiDeadline(date: Date, now: Date): string {
  const p = parts(date);
  const day = formatTaipeiShortDate(date, now);
  const weekday = WEEKDAYS[weekdayFormat.format(date)] ?? '';
  return `${day}（${weekday}）${p.hour}:${p.minute}`;
}
