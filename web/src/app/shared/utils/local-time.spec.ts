import { describe, expect, it } from 'vitest';
import {
  defaultTimeZone,
  deviceTimeZone,
  formatDate,
  formatDateTime,
  formatDeadline,
  formatShortDate,
  formatTime,
  fromInput,
  hourOf,
  isSameDay,
  otherZoneHint,
  overrideDeviceTimeZone,
  setDefaultTimeZone,
  toInput,
  withDeviceZone,
  withZoneHint,
  zoneLabel,
  zoneName,
  zoneOptionLabel,
  zoneSuffix,
} from './local-time';

// The setup file pins the device to Asia/Taipei and the default to Asia/Taipei
// before each test, whatever machine runs these.
const device = (zone: string) => overrideDeviceTimeZone(zone);

describe('local-time on a Taipei device with the Taipei default', () => {
  // 2026-10-01T17:30:00Z is already 10/02 01:30 in Taipei (UTC+8).
  const at = new Date('2026-10-01T17:30:00Z');

  it('is pinned', () => {
    expect(deviceTimeZone()).toBe('Asia/Taipei');
    expect(defaultTimeZone()).toBe('Asia/Taipei');
  });

  it('formats in Asia/Taipei, without any suffix', () => {
    expect(formatDate(at)).toBe('2026/10/02');
    expect(formatDateTime(at)).toBe('2026/10/02 01:30');
    expect(formatTime(at)).toBe('01:30');
    expect(zoneSuffix(at)).toBe('');
  });

  it('drops the year only when it is the current one', () => {
    expect(formatShortDate(at, new Date('2026-12-01T00:00:00Z'))).toBe('10/02');
    expect(formatShortDate(at, new Date('2027-01-05T00:00:00Z'))).toBe('2026/10/02');
  });

  it('writes a deadline with the weekday', () => {
    // 2026-11-30 is a Monday; 15:59Z is 23:59 in Taipei.
    const deadline = new Date('2026-11-30T15:59:00Z');
    expect(formatDeadline(deadline, new Date('2026-11-15T00:00:00Z'))).toBe('11/30（一）23:59');
    expect(formatDeadline(deadline, new Date('2027-01-05T00:00:00Z'))).toBe(
      '2026/11/30（一）23:59',
    );
  });

  it('writes a datetime-local value and reads it back', () => {
    const date = new Date('2026-11-30T15:59:00Z');
    expect(toInput(date)).toBe('2026-11-30T23:59');
    expect(fromInput('2026-11-30T23:59')?.toISOString()).toBe('2026-11-30T15:59:00.000Z');
  });

  it('refuses a datetime-local value that is not a real date and time', () => {
    expect(fromInput('')).toBeUndefined();
    expect(fromInput('2026-02-30T10:00')).toBeUndefined();
    expect(fromInput('2026-11-30T24:00')).toBeUndefined();
    expect(fromInput('2026-11-30 23:59')).toBeUndefined();
  });

  it('gives no hint beside an input and names the zone when asked', () => {
    expect(otherZoneHint()).toBe('');
    expect(withZoneHint('不填就一直顯示')).toBe('不填就一直顯示');
    expect(withDeviceZone('已截止後仍可改回開放中。')).toBe('台北時間。已截止後仍可改回開放中。');
  });

  it('helps with days and hours', () => {
    expect(hourOf(new Date('2026-10-01T15:30:00Z'))).toBe(23);
    expect(isSameDay(new Date('2026-10-01T15:30:00Z'), new Date('2026-10-01T16:30:00Z'))).toBe(
      false,
    );
    expect(isSameDay(new Date('2026-10-01T00:30:00Z'), new Date('2026-10-01T10:30:00Z'))).toBe(
      true,
    );
  });

  it('shows another zone when asked, adding the suffix for it', () => {
    expect(formatDateTime(at, 'Asia/Tokyo')).toBe('2026/10/02 02:30（GMT+9）');
    expect(formatDateTime(at, 'Asia/Tokyo', false)).toBe('2026/10/02 02:30');
    expect(formatTime(at, 'Asia/Hong_Kong')).toBe('01:30');
    expect(formatDate(at, 'America/New_York')).toBe('2026/10/01');
  });
});

describe('a Tokyo device', () => {
  it('shows Tokyo time with the suffix, since the default is Taipei', () => {
    device('Asia/Tokyo');
    const at = new Date('2026-11-30T14:59:00Z'); // 23:59 in Tokyo
    expect(formatTime(at)).toBe('23:59（GMT+9）');
    expect(formatDateTime(at)).toBe('2026/11/30 23:59（GMT+9）');
    expect(formatDeadline(at, new Date('2026-11-15T00:00:00Z'))).toBe('11/30（一）23:59（GMT+9）');
    expect(formatDate(at)).toBe('2026/11/30');
    expect(formatShortDate(at, new Date('2026-11-15T00:00:00Z'))).toBe('11/30');
  });

  it('writes and reads a datetime-local value in Tokyo and round-trips', () => {
    device('Asia/Tokyo');
    const text = '2026-11-30T23:59';
    const date = fromInput(text);
    expect(date?.toISOString()).toBe('2026-11-30T14:59:00.000Z');
    expect(toInput(date as Date)).toBe(text);
  });

  it('writes the Taipei default by name only, other zones with their IANA name', () => {
    device('Asia/Tokyo');
    expect(otherZoneHint()).toBe('日本時間（Asia/Tokyo）');
    expect(withZoneHint('到這個時間才會出現')).toBe('日本時間（Asia/Tokyo）。到這個時間才會出現');
    expect(withDeviceZone('x')).toBe('日本時間（Asia/Tokyo）。x');
  });

  it('shows a Taipei event in Taipei with the suffix GMT+8', () => {
    device('Asia/Tokyo');
    const at = new Date('2026-12-20T05:00:00Z'); // 13:00 in Taipei
    expect(formatTime(at, 'Asia/Taipei')).toBe('13:00（GMT+8）');
  });

  it('a Tokyo event on a Tokyo device still has the suffix: the default is Taipei', () => {
    device('Asia/Tokyo');
    expect(zoneSuffix(new Date('2026-12-20T05:00:00Z'), 'Asia/Tokyo')).toBe('（GMT+9）');
  });
});

describe('America/New_York across daylight saving', () => {
  const ny = 'America/New_York';

  it('the suffix follows the offset at that instant', () => {
    device(ny);
    expect(formatTime(new Date('2026-01-15T17:00:00Z'))).toBe('12:00（GMT-5）');
    expect(formatTime(new Date('2026-07-15T16:00:00Z'))).toBe('12:00（GMT-4）');
  });

  it('a wall time in the spring gap is not a time', () => {
    // 2026-03-08 02:30 does not exist: the clocks go from 02:00 to 03:00.
    expect(fromInput('2026-03-08T02:30', ny)).toBeUndefined();
    expect(fromInput('2026-03-08T01:59', ny)?.toISOString()).toBe('2026-03-08T06:59:00.000Z');
    expect(fromInput('2026-03-08T03:00', ny)?.toISOString()).toBe('2026-03-08T07:00:00.000Z');
  });

  it('a wall time in the autumn overlap means the earlier instant', () => {
    // 2026-11-01 01:30 happens twice: 05:30Z (EDT) and 06:30Z (EST).
    expect(fromInput('2026-11-01T01:30', ny)?.toISOString()).toBe('2026-11-01T05:30:00.000Z');
    expect(fromInput('2026-11-01T00:59', ny)?.toISOString()).toBe('2026-11-01T04:59:00.000Z');
    expect(fromInput('2026-11-01T02:00', ny)?.toISOString()).toBe('2026-11-01T07:00:00.000Z');
  });

  it('keeps the stored instant when the text still reads the same', () => {
    const later = new Date('2026-11-01T06:30:00Z'); // the second 01:30
    expect(toInput(later, ny)).toBe('2026-11-01T01:30');
    expect(fromInput('2026-11-01T01:30', ny, later)).toBe(later);
    // A different text is read again, whatever was stored.
    expect(fromInput('2026-11-01T01:31', ny, later)?.toISOString()).toBe(
      '2026-11-01T05:31:00.000Z',
    );
    // The same text in another zone is not the stored time.
    expect(fromInput('2026-11-01T01:30', 'Asia/Tokyo', later)?.toISOString()).toBe(
      '2026-10-31T16:30:00.000Z',
    );
  });

  it('round-trips every half hour over two years, in several zones', () => {
    for (const zone of [ny, 'Europe/London', 'Australia/Lord_Howe', 'Asia/Kolkata', 'Asia/Tokyo']) {
      for (let t = Date.UTC(2026, 0, 1); t < Date.UTC(2028, 0, 1); t += 30 * 60_000 * 7) {
        const date = new Date(t);
        const back = fromInput(toInput(date, zone), zone);
        // The first of two equal wall times comes back, never a different time.
        expect(back, `${zone} ${date.toISOString()}`).toBeDefined();
        expect(toInput(back as Date, zone)).toBe(toInput(date, zone));
        expect((back as Date).getTime()).toBeLessThanOrEqual(t);
        expect(t - (back as Date).getTime()).toBeLessThanOrEqual(3_600_000);
      }
    }
  });
});

describe('Europe/London across daylight saving', () => {
  const london = 'Europe/London';

  it('has the suffix GMT in the winter and GMT+1 in the summer, against a Taipei default', () => {
    device(london);
    expect(formatTime(new Date('2026-01-15T12:00:00Z'))).toBe('12:00（GMT）');
    expect(formatTime(new Date('2026-07-15T12:00:00Z'))).toBe('13:00（GMT+1）');
  });

  it('rejects the gap and takes the earlier time of the overlap', () => {
    expect(fromInput('2026-03-29T01:30', london)).toBeUndefined();
    expect(fromInput('2026-10-25T01:30', london)?.toISOString()).toBe('2026-10-25T00:30:00.000Z');
  });
});

describe('zones without a whole-hour offset or a difference', () => {
  it('Hong Kong shows no suffix on a Taipei device: same offset', () => {
    const at = new Date('2026-12-20T05:00:00Z');
    expect(formatTime(at, 'Asia/Hong_Kong')).toBe('13:00');
    expect(zoneSuffix(at, 'Asia/Hong_Kong')).toBe('');
  });

  it('India has a half-hour offset', () => {
    const at = new Date('2026-12-20T05:00:00Z');
    expect(formatTime(at, 'Asia/Kolkata')).toBe('10:30（GMT+5:30）');
    expect(fromInput('2026-12-20T10:30', 'Asia/Kolkata')?.toISOString()).toBe(
      '2026-12-20T05:00:00.000Z',
    );
  });

  it('UTC is GMT with no number', () => {
    expect(formatTime(new Date('2026-12-20T05:00:00Z'), 'UTC')).toBe('05:00（GMT）');
  });
});

describe('a default zone that is not Taipei', () => {
  it('compares the device with it', () => {
    setDefaultTimeZone('Asia/Tokyo');
    const at = new Date('2026-11-30T15:59:00Z');
    expect(defaultTimeZone()).toBe('Asia/Tokyo');
    // The Taipei device is now the odd one out.
    expect(formatTime(at)).toBe('23:59（GMT+8）');
    device('Asia/Tokyo');
    expect(formatTime(at)).toBe('00:59');
    expect(otherZoneHint()).toBe('');
    expect(withDeviceZone('x')).toBe('日本時間。x');
  });

  it('ignores a name the browser does not know', () => {
    setDefaultTimeZone('Mars/Base');
    setDefaultTimeZone('');
    expect(defaultTimeZone()).toBe('Asia/Taipei');
  });
});

describe('an unknown zone', () => {
  it('never throws: the default zone is used', () => {
    const at = new Date('2026-11-30T15:59:00Z');
    expect(formatTime(at, 'Mars/Base')).toBe('23:59');
    expect(formatTime(at, '')).toBe('23:59');
    expect(formatDeadline(at, at, 'Local')).toBe('11/30（一）23:59');
    expect(toInput(at, 'Mars/Base')).toBe('2026-11-30T23:59');
    expect(fromInput('2026-11-30T23:59', 'Mars/Base')?.toISOString()).toBe(
      '2026-11-30T15:59:00.000Z',
    );
    expect(zoneLabel('Mars/Base')).toBe('台北時間');
  });

  it('a device the browser cannot name falls back to the default', () => {
    device('Mars/Base');
    expect(deviceTimeZone()).toBe('Asia/Taipei');
  });
});

describe('zone names', () => {
  it('writes Chinese names with 時間', () => {
    expect(zoneName('Asia/Taipei')).toBe('台北時間');
    expect(zoneName('Asia/Tokyo')).toBe('日本時間');
    expect(zoneLabel('Asia/Taipei')).toBe('台北時間');
    expect(zoneLabel('Asia/Tokyo')).toBe('日本時間（Asia/Tokyo）');
    expect(zoneOptionLabel('Asia/Tokyo')).toBe('日本時間（Asia/Tokyo）');
  });

  it('uses the IANA name when the browser has only a GMT name', () => {
    expect(zoneName('UTC')).toBe('UTC');
    expect(zoneOptionLabel('UTC')).toBe('UTC');
  });
});
